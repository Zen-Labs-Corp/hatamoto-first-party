package main

import (
	"encoding/json"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// maxWebhookBody is the most a webhook body may be. Stripe events pass 4 KiB.
const maxWebhookBody = 256 << 10

// Caps on what an event may write into the order: the buyer typed them at
// Stripe, the plugin stores a bounded copy.
const (
	maxContactText = 200
	maxEmailText   = 254
)

const (
	sqlEventSeen = `SELECT to_jsonb(EXISTS (SELECT 1 FROM stripe_events WHERE id = $1))`
	// sqlQueueDoublePaid queues the owner mail about a second payment, once per
	// order and payment intent. $1 kind, $2 order id, $3 dedupe, $4 now.
	sqlQueueDoublePaid = `INSERT INTO mail_queue (kind, order_id, dedupe, next_at, created_at) VALUES ($1, $2, $3, $4::timestamptz, $4::timestamptz)
  ON CONFLICT (dedupe) DO NOTHING`

	sqlEventRecord = `INSERT INTO stripe_events (id, type, order_id, outcome, received_at) VALUES ($1, $2, $3, $4, $5::timestamptz)
ON CONFLICT (id) DO NOTHING`
	// sqlZoneRegions reads the regions of a zone whether or not it is still active.
	sqlZoneRegions = `SELECT COALESCE((SELECT regions FROM zones WHERE id = $1), '[]'::jsonb)`
	// sqlContactOnly stores what the buyer gave Stripe on an order that is not
	// paid yet. $1 order id, $2 now, $3 email, $4 name, $5 phone, $6 ship name,
	// $7 line1, $8 line2, $9 city, $10 state, $11 postal code, $12 country.
	sqlContactOnly = `UPDATE orders SET email = $3, name = $4, phone = $5, ship_name = $6, ship_line1 = $7, ship_line2 = $8,
  ship_city = $9, ship_state = $10, ship_postal_code = $11, ship_country = $12, updated_at = $2::timestamptz
WHERE id = $1 AND status IN ('pending', 'expired')`
)

var (
	stripeEventRe = regexp.MustCompile(`^evt_[A-Za-z0-9]{1,250}$`)
)

// stripeAddress is a Stripe address.
type stripeAddress struct {
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	City       string `json:"city"`
	State      string `json:"state"`
	PostalCode string `json:"postal_code"`
	Country    string `json:"country"`
}

// stripeShipping is a shipping_details object.
type stripeShipping struct {
	Name    string        `json:"name"`
	Address stripeAddress `json:"address"`
}

// stripeEvent is the part of a Stripe event the plugin reads. It is decoded
// only after the signature is verified, and leniently: unknown keys are fine.
// Amounts and lines are never read from it, except amount_total, which is
// stored as what was paid.
type stripeEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object struct {
			ID              string            `json:"id"`
			ClientReference string            `json:"client_reference_id"`
			Metadata        map[string]string `json:"metadata"`
			PaymentStatus   string            `json:"payment_status"`
			AmountTotal     int64             `json:"amount_total"`
			Currency        string            `json:"currency"`
			PaymentIntent   string            `json:"payment_intent"`
			CustomerEmail   string            `json:"customer_email"`
			CustomerDetails struct {
				Email string `json:"email"`
				Name  string `json:"name"`
				Phone string `json:"phone"`
			} `json:"customer_details"`
			CollectedInformation struct {
				ShippingDetails *stripeShipping `json:"shipping_details"`
			} `json:"collected_information"`
			ShippingDetails *stripeShipping `json:"shipping_details"`
		} `json:"object"`
	} `json:"data"`
}

// shipping is the shipping details in whichever of the two shapes the
// account's API version uses (D13).
func (e stripeEvent) shipping() stripeShipping {
	o := e.Data.Object
	switch {
	case o.CollectedInformation.ShippingDetails != nil:
		return *o.CollectedInformation.ShippingDetails
	case o.ShippingDetails != nil:
		return *o.ShippingDetails
	}
	return stripeShipping{}
}

// jsonReply is a JSON answer that is never cached and sets no cookie.
func jsonReply(code int, v any) sdk.HTTPResponse {
	b, _ := json.Marshal(v)
	return sdk.HTTPResponse{Status: code, Body: string(b),
		Headers: map[string]string{"Content-Type": "application/json", "Cache-Control": "no-store"}}
}

// webhookReply is the answer of the webhook route: a status word only, never a
// header, a secret or anything Stripe sent.
func webhookReply(code int, status string) sdk.HTTPResponse {
	return jsonReply(code, map[string]string{"status": status})
}

// webhookBody checks the request shape: JSON content type, no base64 body, not
// empty, at most maxWebhookBody. false is a 400.
func webhookBody(r sdk.HTTPRequest) bool {
	if r.BodyB64 != "" || len(r.Body) == 0 || len(r.Body) > maxWebhookBody {
		return false
	}
	mt, _, err := mime.ParseMediaType(headerValue(r.Headers, "content-type"))
	return err == nil && mt == "application/json"
}

// eventSeen reports whether a Stripe event was handled before.
func eventSeen(id string) (bool, error) {
	var seen bool
	err := dbJSON(sqlEventSeen, &seen, id)
	return seen, err
}

// recordEvent remembers a handled event, so a replay does nothing.
func recordEvent(id, typ string, orderID int64, outcome string) error {
	return dbExec(sqlEventRecord, id, typ, orderID, outcome, stamp(now()))
}

// webhookRoute is POST /stripe/webhook, answered before the form rules (it is
// not a form and Stripe sends no Sec-Fetch-Site). A failure on our side is a
// 503 so Stripe sends the event again; it never sets a cookie.
func webhookRoute(r sdk.HTTPRequest) (resp sdk.HTTPResponse) {
	defer func() {
		if recover() != nil {
			resp = webhookReply(http.StatusServiceUnavailable, "unavailable")
		}
	}()
	return serveStripeWebhook(r)
}

// serveStripeWebhook checks the signature over the raw body before anything is
// decoded or stored, and without both Stripe keys nothing is accepted or
// written. Bad input is a 400, trouble on our side a 503, the rest a 200. The
// event is recorded after its effect, which is itself guarded, so a crash in
// between repeats the effect at most as a no-op.
func serveStripeWebhook(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !webhookBody(r) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	f, err := readFlow()
	if err != nil {
		return webhookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if !f.ready() {
		return webhookReply(http.StatusBadRequest, "not configured")
	}
	if !verifyStripeSignature(f.HookSecret, headerValue(r.Headers, hdrStripeSig), r.Body, now()) {
		return webhookReply(http.StatusBadRequest, "bad signature")
	}
	var ev stripeEvent
	if json.Unmarshal([]byte(r.Body), &ev) != nil || !stripeEventRe.MatchString(ev.ID) {
		return webhookReply(http.StatusBadRequest, "bad request")
	}
	switch ev.Type {
	case "checkout.session.completed", "checkout.session.async_payment_succeeded",
		"checkout.session.async_payment_failed", "checkout.session.expired":
	default:
		return webhookReply(http.StatusOK, "ignored")
	}
	unavailable := func() sdk.HTTPResponse { return webhookReply(http.StatusServiceUnavailable, "unavailable") }
	seen, err := eventSeen(ev.ID)
	if err != nil {
		return unavailable()
	}
	if seen {
		return webhookReply(http.StatusOK, "duplicate")
	}
	o, err := orderOfEvent(ev)
	if err != nil {
		return unavailable()
	}
	if o == nil { // not an order of ours: the account may serve other checkouts
		return webhookReply(http.StatusOK, "ignored")
	}
	outcome, err := applyEvent(f, ev, o)
	if err != nil {
		return unavailable()
	}
	if recordEvent(ev.ID, ev.Type, o.ID, outcome) != nil {
		return unavailable()
	}
	return webhookReply(http.StatusOK, outcome)
}

// orderOfEvent finds the order an event is about: client_reference_id and
// metadata[order_ref] must both be the order's random token (a sequential id
// would also match another site's or system's order on the same Stripe
// account). nil when they are not, or no order has that token.
func orderOfEvent(ev stripeEvent) (*orderView, error) {
	obj := ev.Data.Object
	ref := obj.ClientReference
	if !validToken(ref) || obj.Metadata["order_ref"] != ref {
		return nil, nil
	}
	return loadOrderByToken(ref)
}

// applyEvent does what an event asks and names the outcome.
func applyEvent(f flow, ev stripeEvent, o *orderView) (string, error) {
	obj := ev.Data.Object
	switch {
	case ev.Type == "checkout.session.expired" || ev.Type == "checkout.session.async_payment_failed":
		released, err := releaseHold(o.ID, obj.ID)
		if err != nil || !released {
			return "ignored", err
		}
		return "expired", nil
	case obj.PaymentStatus == "paid" || obj.PaymentStatus == "no_payment_required":
		// no_payment_required is a total of 0 (a full promotion code): nothing to wait for.
		// Any session that carries the order's token is the order's own, the
		// current one or one the pay step replaced: the money is taken either way.
		return bookPayment(f, ev, o)
	case ev.Type == "checkout.session.completed":
		// A delayed method: the buyer is done at Stripe, the money is not here.
		if err := dbExec(sqlContactOnly, contactArgs(ev, o.ID)...); err != nil {
			return "", err
		}
		return "contact", nil
	}
	return "ignored", nil
}

// contactArgs is $1..$12 of sqlContactOnly.
func contactArgs(ev stripeEvent, id int64) []any {
	p := paymentOf(ev, id)
	return []any{id, stamp(now()), p.Email, p.Name, p.Phone, p.ShipName, p.Line1, p.Line2, p.City, p.State, p.Postal, p.ShipCtry}
}

// paymentOf is what an event says about who paid and where to send it.
func paymentOf(ev stripeEvent, id int64) paidIn {
	obj := ev.Data.Object
	ship := ev.shipping()
	email := obj.CustomerDetails.Email
	if email == "" {
		email = obj.CustomerEmail
	}
	c := func(s string) string { return capRunes(strings.TrimSpace(s), maxContactText) }
	return paidIn{
		OrderID: id, Intent: c(obj.PaymentIntent), Amount: obj.AmountTotal,
		Email: capRunes(strings.TrimSpace(email), maxEmailText), Name: c(obj.CustomerDetails.Name), Phone: c(obj.CustomerDetails.Phone),
		ShipName: c(ship.Name), Line1: c(ship.Address.Line1), Line2: c(ship.Address.Line2), City: c(ship.Address.City),
		State: c(ship.Address.State), Postal: c(ship.Address.PostalCode), ShipCtry: c(ship.Address.Country),
	}
}

// bookPayment turns a paid session into a sale. The currency must be the
// order's (D20). The address is judged only for a delivery order whose zone
// has regions; the answer only flags the order, it never refuses the payment.
func bookPayment(f flow, ev stripeEvent, o *orderView) (string, error) {
	if !strings.EqualFold(ev.Data.Object.Currency, o.Currency) {
		_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "cart webhook currency_mismatch"}, nil)
		return "ignored", nil
	}
	p := paymentOf(ev, o.ID)
	p.OwnerMail = f.OwnerEmail != ""
	if o.Method == "delivery" && o.ZoneID > 0 {
		var raw json.RawMessage
		if err := dbJSON(sqlZoneRegions, &raw, o.ZoneID); err != nil {
			return "", err
		}
		p.AddressCheck = cartmath.AddressCheck(cartmath.ParseRegions(raw), p.State, p.Postal)
	}
	outcome, err := sellOrder(p)
	if err == errShort {
		changed, err := markPaidShort(p)
		if err != nil {
			return "", err
		}
		if !changed {
			// A concurrent payment took the order to paid_short first: this one is a second payment.
			return flagSecondPayment(p, o)
		}
		return "paid_short", nil
	}
	if err != nil {
		return "", err
	}
	switch outcome {
	case outcomeSold:
		closeOtherSession(f, ev, o)
		return "paid", nil
	case outcomeLateSold:
		closeOtherSession(f, ev, o)
		return "late_paid", nil
	}
	return flagSecondPayment(p, o)
}

// closeOtherSession expires the order's current session when the paid one is
// an earlier session, so the buyer cannot pay the order twice. Best effort:
// the session may be paid, expired or gone already.
func closeOtherSession(f flow, ev stripeEvent, o *orderView) {
	if o.SessionID == "" || o.SessionID == ev.Data.Object.ID {
		return
	}
	_ = stripeExpireSessionBy(f, o.SessionID, newDeadline(sessionBudget))
}

// flagSecondPayment handles a paid session for an order that is already paid
// with another payment intent: the order is not booked again and the owner is
// told which payment to refund (never refunded automatically). A repeat of
// the same payment, or an order in another state, changes nothing.
func flagSecondPayment(p paidIn, o *orderView) (string, error) {
	fresh, err := loadOrder(o.ID)
	if err != nil {
		return "", err
	}
	if fresh == nil || (fresh.Status != "paid" && fresh.Status != "paid_short") || p.Intent == "" || fresh.PaymentIntent == p.Intent {
		return "ignored", nil
	}
	logLine("cart webhook second_payment order " + strconv.FormatInt(o.ID, 10))
	if p.OwnerMail {
		at := stamp(now())
		if err := dbExec(sqlQueueDoublePaid, mailOwnerDoublePaid, o.ID, mailOwnerDoublePaid+":"+strconv.FormatInt(o.ID, 10)+":"+p.Intent, at); err != nil {
			return "", err
		}
	}
	return "second_payment", nil
}
