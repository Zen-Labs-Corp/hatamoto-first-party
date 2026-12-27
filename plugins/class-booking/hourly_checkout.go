package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// The Checkout of a room hold. A hold is one pending purchase without a product
// and one held room booking (hourly_hold.go). The amount is the one stored on
// the purchase by the hold, which worked it out from the room's rules: the form
// carries only the signed token. Like the other Checkouts it never answers with
// Stripe's address (core refuses an off-site Location): the answer is a 303 to
// the details step, which prints the stored link.

// peekRoomHold reports that a /checkout post names a room hold, before any rule
// was applied (only the presence of the field is read).
func peekRoomHold(r sdk.HTTPRequest) bool {
	if r.BodyB64 != "" || len(r.Body) > maxBodyBytes {
		return false
	}
	v, err := url.ParseQuery(r.Body)
	return err == nil && v.Get("room_hold") != ""
}

// roomHoldLoadSQL is the pending room hold $1 as the Checkout needs it (amount
// is the card part, member_rate whether the plan priced it), null
// unless the purchase is pending, has no product and its one booking is a held
// room booking whose hold has not lapsed. $2 terms version.
const roomHoldLoadSQL = `WITH p AS (SELECT pu.id, pu.customer_id, pu.amount_cents, pu.currency, pu.checkout_url, pu.checkout_expires_at
     FROM cb_purchases pu WHERE pu.id = $1::bigint AND pu.status = 'pending' AND pu.product_id IS NULL),
 bk AS (SELECT b.id, b.room_id, b.starts_at, b.ends_at, b.allowance_used FROM cb_bookings b
         WHERE b.purchase_id = $1::bigint AND b.room_id IS NOT NULL AND b.status = 'held' AND b.hold_expires_at > now()),
 tot AS (SELECT count(*) AS n FROM cb_bookings WHERE purchase_id = $1::bigint)
SELECT (SELECT jsonb_build_object('customer_id', c.id, 'email', c.email,
    'stripe_customer', CASE WHEN c.stripe_customer_mode = (SELECT mode FROM cb_stripe_state) THEN c.stripe_customer_id END,
    'amount_cents', p.amount_cents, 'currency', p.currency, 'room', rm.name,
    'starts_at', bk.starts_at, 'ends_at', bk.ends_at,
    'member_rate', bk.allowance_used > 0 OR EXISTS (SELECT 1 FROM cb_memberships ms JOIN cb_discounts d ON d.product_id = ms.product_id AND d.applies_to = 'room'
        WHERE ms.customer_id = c.id AND ms.status = 'active' AND (ms.current_period_end IS NULL OR ms.current_period_end > now())),
    'minutes', extract(epoch FROM bk.ends_at - bk.starts_at) / 60,
    'checkout_url', CASE WHEN p.checkout_expires_at > now() THEN p.checkout_url END,
    'terms_ok', EXISTS (SELECT 1 FROM cb_terms_acceptances t WHERE t.customer_id = c.id AND t.version = $2::int))
  FROM p JOIN cb_customers c ON c.id = p.customer_id AND c.anonymised_at IS NULL JOIN bk ON true JOIN cb_rooms rm ON rm.id = bk.room_id
 WHERE (SELECT count(*) FROM bk) = 1 AND (SELECT n FROM tot) = 1)`

// roomDeskSQL leaves the held room booking of purchase $1 to the desk in one
// statement: it becomes booked (source desk, the price stays on the booking),
// the purchase expires and the booked mail is queued. $2 customer, $3 whether
// the desk is allowed, $4 terms version. The purchase is locked first: a Stripe
// grant of the same hold updates that row, so one of the two waits for the
// other and then finds the purchase no longer pending.
//
// A customer may have at most roomDeskCap upcoming booked room bookings left
// to the desk and not yet paid; one more is refused with limit.
//
// Reasons: ok, closed, terms, no_payment, limit.
const roomDeskCap = "5"

const roomDeskSQL = `WITH pl AS MATERIALIZED (SELECT id FROM cb_purchases WHERE id = $1::bigint AND customer_id = $2::bigint AND status = 'pending' AND product_id IS NULL FOR UPDATE),
 bk AS (SELECT b.id FROM cb_bookings b WHERE b.purchase_id = $1::bigint AND b.customer_id = $2::bigint AND b.room_id IS NOT NULL
         AND b.status = 'held' AND b.hold_expires_at > now() AND EXISTS (SELECT 1 FROM pl)),
 why AS (SELECT CASE
    WHEN NOT EXISTS (SELECT 1 FROM pl) OR NOT EXISTS (SELECT 1 FROM bk) THEN 'closed'
    WHEN NOT EXISTS (SELECT 1 FROM cb_terms_acceptances t WHERE t.customer_id = $2::bigint AND t.version = $4::int) THEN 'terms'
    WHEN NOT $3::boolean THEN 'no_payment'
    WHEN (SELECT count(*) FROM cb_bookings d WHERE d.customer_id = $2::bigint AND d.room_id IS NOT NULL AND d.status = 'booked'
           AND d.source = 'desk' AND d.purchase_id IS NULL AND d.starts_at > now()) >= ` + roomDeskCap + ` THEN 'limit'
    ELSE 'ok' END AS reason),
 up AS (UPDATE cb_bookings b SET status = 'booked', source = 'desk', purchase_id = NULL, hold_expires_at = NULL, updated_at = now()
         FROM bk WHERE b.id = bk.id AND b.status = 'held' AND (SELECT reason FROM why) = 'ok' RETURNING b.id),
 pe AS (UPDATE cb_purchases SET status = 'expired', checkout_url = NULL WHERE id = $1::bigint AND status = 'pending' AND EXISTS (SELECT 1 FROM up) RETURNING id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'booked', up.id FROM up ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM up) THEN 'ok' WHEN (SELECT reason FROM why) = 'ok' THEN 'closed' ELSE (SELECT reason FROM why) END)`

// roomHeld is what roomHoldLoadSQL answers.
type roomHeld struct {
	CustomerID     int64     `json:"customer_id"`
	Email          string    `json:"email"`
	StripeCustomer string    `json:"stripe_customer"`
	AmountCents    int64     `json:"amount_cents"`
	Currency       string    `json:"currency"`
	Room           string    `json:"room"`
	StartsAt       time.Time `json:"starts_at"`
	EndsAt         time.Time `json:"ends_at"`
	CheckoutURL    string    `json:"checkout_url"`
	TermsOK        bool      `json:"terms_ok"`
	MemberRate     bool      `json:"member_rate"`
	Minutes        int       `json:"minutes"`
}

// serveRoomCheckout answers POST /checkout for a room hold: terms, then one
// Stripe Checkout with one line, or the desk (use=desk, when the site allows
// it). The customer must own the hold and send the csrf value; a room hold
// always belongs to a signed-in customer. The token is never logged.
func serveRoomCheckout(r sdk.HTTPRequest) sdk.HTTPResponse {
	return privateNoStore(roomCheckout(r))
}

func roomCheckout(r sdk.HTTPRequest) sdk.HTTPResponse {
	v, status := parseForm(r, siteOrigin())
	if status != 0 {
		return plain(status, http.StatusText(status))
	}
	s, refuse := publicSettings("roomcheckout")
	if refuse != nil {
		return *refuse
	}
	key, err := signingKey()
	if err != nil {
		logStep("roomcheckout key", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	tok := v.Get("room_hold")
	pid, ok := verifyID(key, "rhold", tok)
	if !ok {
		return see303(pathRooms, nil)
	}
	sess, cookies, err := currentCustomer(r.Cookies[sessionCookieName], lazyVisitor(), s)
	if err != nil {
		logStep("roomcheckout session", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if sess == nil {
		return signinRedirect(s, "/account")
	}
	if !ctEq(v.Get("csrf"), sess.CSRF) {
		return plain(http.StatusForbidden, "Forbidden")
	}
	var hold *roomHeld
	if err := dbJSON(roomHoldLoadSQL, &hold, pid, s.TermsVersion); err != nil {
		logStep("roomcheckout hold", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	back := func(step, e string) sdk.HTTPResponse {
		return seePath(holdPath(step, tok, e), cookies...)
	}
	if hold == nil {
		return back("details", "again") // lapsed, paid or released: the page says so
	}
	if sess.CustomerID != hold.CustomerID {
		return plain(http.StatusForbidden, "Forbidden")
	}

	if v.Get("terms") != "" {
		if err := dbJSON(termsSQL, &struct{}{}, hold.CustomerID, s.TermsVersion, ""); err != nil {
			logStep("roomcheckout terms", err)
			return plain(http.StatusServiceUnavailable, "try again later")
		}
	} else if !hold.TermsOK {
		return back("details", "terms")
	}
	if hold.AmountCents == 0 {
		return confirmCovered(pid, hold.CustomerID, s, back, "roomcheckout")
	}
	if use := v.Get("use"); use != "" {
		return roomPayOtherwise(use, pid, hold, s, back)
	}
	if hold.CheckoutURL != "" {
		return back("details", "") // the page prints the stored link
	}

	cfg, err := loadStripeConfig()
	if err != nil {
		logStep("roomcheckout stripe", err)
		return back("details", "pay")
	}
	if !cfg.ready() {
		return back("details", "pay")
	}
	ensureStripeMode(cfg)
	dl := newDeadline(checkoutBudget)
	origin := siteOrigin()
	release := func() sdk.HTTPResponse {
		if err := dbJSON(releasePurchaseSQL, &struct{}{}, pid); err != nil {
			logStep("roomcheckout release", err)
		}
		return see303("/meeting-rooms", url.Values{"e": {"busy"}}, cookies...)
	}
	if origin == "" {
		return release()
	}
	if _, err := roomStripeSession(cfg, pid, hold, tok, origin, s, dl); err != nil {
		logStep("roomcheckout stripe", err)
		return release()
	}
	return back("details", "")
}

// roomStripeSession extends the hold, opens one Stripe Checkout with one line
// for the held room booking of purchase pid and stores its link; it answers the
// link. tok is the signed hold token the return pages carry. An error means no
// link exists and the caller releases the hold.
func roomStripeSession(cfg stripeConfig, pid int64, hold *roomHeld, tok, origin string, s settings, dl deadline) (string, error) {
	if err := dbExec(extendHoldSQL, pid, s.HoldMinutes); err != nil {
		return "", err
	}
	spid := strconv.FormatInt(pid, 10)
	expires := now().Add(checkoutLife)
	form := url.Values{
		"mode":                {"payment"},
		"client_reference_id": {spid},
		"success_url":         {origin + holdPath("booked", tok, "")},
		"cancel_url":          {origin + holdPath("details", tok, "")},
		"expires_at":          {strconv.FormatInt(expires.Unix(), 10)},
	}
	local := hold.StartsAt.In(s.Loc)
	form.Set("line_items[0][price_data][currency]", strings.ToLower(hold.Currency))
	form.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(hold.AmountCents, 10))
	form.Set("line_items[0][price_data][product_data][name]", roomLineName(hold, local, s.Loc))
	form.Set("line_items[0][quantity]", "1")
	meta := map[string]string{"cb_purchase": spid, "cb_hold": spid, "cb_customer": strconv.FormatInt(hold.CustomerID, 10), "cb_site": markerOf(origin)}
	for k, val := range meta {
		form.Set("metadata["+k+"]", val)
		form.Set("payment_intent_data[metadata]["+k+"]", val)
	}
	if hold.StripeCustomer != "" {
		form.Set("customer", hold.StripeCustomer)
	} else {
		form.Set("customer_creation", "always")
		form.Set("customer_email", hold.Email)
	}
	checkoutOptions(form, s, hold.StripeCustomer != "")
	var out struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := stripeCall(cfg, "POST", "/v1/checkout/sessions", form, idemKey("cbrh", spid, attemptHash(form)), dl, &out); err != nil {
		return "", err
	}
	if !stripeIDRe.MatchString(out.ID) || !checkoutURLOK(out.URL) {
		return "", errProviderBadAnswer
	}
	if err := dbExec(storeCheckoutSQL, pid, out.ID, out.URL, expires.UTC().Format(time.RFC3339)); err != nil {
		// Nobody saw the link, so nobody pays this session; the hold lapses by itself.
		logStep("roomcheckout store", err)
	}
	return out.URL, nil
}

// roomPayOtherwise leaves a room hold to the desk (use=desk, when the site
// allows it). The open Checkout of the hold, if any, is expired after the hold
// was converted.
func roomPayOtherwise(use string, pid int64, hold *roomHeld, s settings, back func(step, e string) sdk.HTTPResponse) sdk.HTTPResponse {
	if use != "desk" {
		return back("details", "")
	}
	var checkoutID *string
	if err := dbJSON(openCheckoutIDSQL, &checkoutID, pid); err != nil {
		logStep("roomcheckout open", err)
	}
	var res struct {
		Reason string `json:"reason"`
	}
	if err := dbJSON(roomDeskSQL, &res, pid, hold.CustomerID, s.PayAtDesk, s.TermsVersion); err != nil {
		logStep("roomcheckout convert", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	switch res.Reason {
	case "ok":
		if checkoutID != nil {
			expireHoldCheckout(*checkoutID)
		}
		return back("booked", "")
	case "terms":
		return back("details", "terms")
	case "closed":
		return back("details", "again")
	case "limit":
		return back("details", "limit")
	}
	return back("details", "pay")
}
