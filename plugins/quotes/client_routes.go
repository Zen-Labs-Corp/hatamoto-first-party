package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// The public routes: the customer's accept, decline, ask, checkout and print, and the
// Stripe webhook. The token in the form is the only access control of the
// customer routes (CONTRACT.md section 6); Stripe's signature guards the
// webhook. Every customer
// answer is a 303 to the same-site quote page; a refusal writes nothing.

const (
	maxTypedNameRunes = 200
	maxDetailRunes    = 500
	maxAskRunes       = 2000
	// reuseSessionLeft is the least time an open Checkout session must have left to be reused.
	reuseSessionLeft = 5 * time.Minute
	checkoutBudget   = 6 * time.Second
)

// servePublic answers the public customer routes. False means the request is
// not one of them. These run before the guest guard of serve, which stays in
// place for every admin route.
func servePublic(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	if r.Method == http.MethodGet && r.Pattern == "/q/print" {
		return serveClientPrint(r), true
	}
	if r.Pattern == "/optout" && (r.Method == http.MethodGet || r.Method == http.MethodPost) {
		return serveOptOut(r), true
	}
	if r.Method == http.MethodGet && r.Pattern == "/cal/{file}" {
		return serveCalFeed(r), true
	}
	if r.Method != http.MethodPost {
		return sdk.HTTPResponse{}, false
	}
	switch r.Pattern {
	case "/q/accept":
		return serveQuoteAccept(r), true
	case "/q/decline":
		return serveQuoteDecline(r), true
	case "/q/ask":
		return serveQuoteAsk(r), true
	case "/q/checkout":
		return serveQuoteCheckout(r), true
	case "/stripe/webhook":
		return serveStripeWebhook(r), true
	case coveragePath:
		return serveCoverage(r), true
	}
	return sdk.HTTPResponse{}, false
}

// clientCall is what every customer route starts from.
type clientCall struct {
	form  url.Values
	token string
	cq    *clientQuote
	s     settings
}

// openClientCall reads the form, the quote and the settings. A non-nil answer
// ends the request: 400 for a bad form, 503 when the host fails, and a redirect
// to the bare quote page for an unknown link.
func openClientCall(r sdk.HTTPRequest) (*clientCall, *sdk.HTTPResponse) {
	form, ok := formBody(r)
	if !ok {
		resp := plain(http.StatusBadRequest, "bad request")
		return nil, &resp
	}
	token := form.Get("t")
	cq, err := loadClient(token)
	if err != nil {
		logf("warn", "quotes: customer quote unreadable")
		resp := unavailable()
		return nil, &resp
	}
	if cq == nil {
		resp := backToQuote("", "")
		return nil, &resp
	}
	s, err := loadSettings()
	if err != nil {
		logf("warn", "quotes: settings unreadable")
		resp := unavailable()
		return nil, &resp
	}
	return &clientCall{form: form, token: token, cq: cq, s: s}, nil
}

// refusal is the page state a customer is sent to instead of a write: "" when
// the posted version is the latest one, the request is quoted, the acceptance
// is still a draft and the quote has not expired.
func (c *clientCall) refusal() string {
	switch {
	case c.cq.RequestStatus != "quoted" || (c.cq.Acceptance != nil && c.cq.Acceptance.State != "draft"):
		return "closed"
	case c.postedVersion() != c.cq.Latest.Version:
		return "superseded"
	case pastValidUntil(c.cq.Latest.ValidUntil, now(), siteZone()):
		return "expired"
	}
	return ""
}

// postedVersion is the version the customer's form was made from, 0 when missing.
func (c *clientCall) postedVersion() int {
	v, err := strconv.Atoi(c.form.Get("v"))
	if err != nil {
		return 0
	}
	return v
}

func serveQuoteAccept(r sdk.HTTPRequest) sdk.HTTPResponse {
	c, done := openClientCall(r)
	if done != nil {
		return *done
	}
	op := c.form.Get("op")
	if op == "accept" && c.cq.Acceptance != nil && c.cq.Acceptance.State == "pending" && c.cq.RequestStatus == "quoted" {
		// A repeated post of an accepted quote only goes on to payment.
		return startCheckout(c)
	}
	if state := c.refusal(); state != "" {
		return backToQuote(c.token, state)
	}
	v := c.cq.Latest
	switch op {
	case "accept":
		return acceptQuote(c)
	case "review":
		return saveClientTicks(c, v, "accept")
	default:
		return saveClientTicks(c, v, "")
	}
}

// saveClientTicks stores the ticks the customer posted, cleaned against the
// version's optional lines, and goes back to the page in state.
func saveClientTicks(c *clientCall, v *quoteVersion, state string) sdk.HTTPResponse {
	ok, err := saveTicks(c.cq.ID, v.Version, cleanTicks(v, c.form["tick"]), now())
	if err != nil {
		logf("warn", "quotes: ticks not saved")
		return unavailable()
	}
	if !ok {
		return backToQuote(c.token, "closed")
	}
	return backToQuote(c.token, state)
}

// acceptQuote records the acceptance. Totals come from the frozen version and
// the stored ticks; no posted amount, total or tick is read.
func acceptQuote(c *clientCall) sdk.HTTPResponse {
	v := c.cq.Latest
	name := capRunes(strings.TrimSpace(oneLine(c.form.Get("name"))), maxTypedNameRunes+1)
	if name == "" || len([]rune(name)) > maxTypedNameRunes || c.form.Get("terms") != "on" {
		return backToQuote(c.token, "accept")
	}
	ticks := effectiveTicks(v, c.cq.Acceptance)
	t, err := clientTotals(v, ticks)
	if err != nil {
		logf("warn", "quotes: totals not computed")
		return unavailable()
	}
	in := acceptIn{QuoteID: c.cq.ID, Version: v.Version, VersionHash: v.Hash, State: "accepted", Ticked: ticks,
		TypedName: name, NoticeText: v.Notice, TotalMinor: t.TotalMinor, DepositMinor: t.DepositMinor,
		Currency: v.Currency, At: now()}
	if t.DepositMinor > 0 {
		in.State = "pending"
	}
	if c.s.EarlyStartRequest {
		in.EarlyStart = c.form.Get("early_start") == "on"
		in.EarlyStartText = c.s.EarlyStartText
	}
	ok, err := recordAcceptance(in)
	if err != nil {
		logf("warn", "quotes: acceptance not saved")
		return unavailable()
	}
	if !ok {
		return backToQuote(c.token, "closed")
	}
	notifyOwner(c.s, ownerNote{Kind: "accepted", Ref: c.cq.Ref, Customer: c.cq.CustomerName, Email: c.cq.CustomerEmail,
		Version: v.Version, Name: name, EarlyStart: in.EarlyStart,
		Total: formatMoney(t.TotalMinor, v.Currency), Deposit: formatMoney(t.DepositMinor, v.Currency)})
	if t.DepositMinor == 0 {
		return backToQuote(c.token, "")
	}
	fresh, err := loadClient(c.token)
	if err != nil || fresh == nil {
		return backToQuote(c.token, "nopay")
	}
	c.cq = fresh
	return startCheckout(c)
}

func serveQuoteCheckout(r sdk.HTTPRequest) sdk.HTTPResponse {
	c, done := openClientCall(r)
	if done != nil {
		return *done
	}
	return startCheckout(c)
}

// dateTakenSQL is true when the quote names a date and a row of dates holds
// that date, or the same date of a resource the quote's resource covers. It
// is asked only when the request has no live hold of its own.
const dateTakenSQL = `SELECT COALESCE((SELECT EXISTS (SELECT 1 FROM dates d WHERE d.date = q.date_on AND d.resource IN (
    SELECT q.date_resource UNION SELECT jsonb_array_elements_text(rc.covers) FROM resources_cache rc WHERE rc.slug = q.date_resource))
  FROM quotes q WHERE q.id = $1::bigint AND q.date_on IS NOT NULL AND q.date_resource IS NOT NULL), false)`

// startCheckout sends the customer to the deposit session of a pending
// acceptance: the open one when it has time left, a new one otherwise. The
// amount is the deposit computed from the stored version and ticks.
func startCheckout(c *clientCall) sdk.HTTPResponse {
	cq, v, a := c.cq, c.cq.Latest, c.cq.Acceptance
	switch {
	case cq.RequestStatus != "quoted":
		return backToQuote(c.token, "closed")
	case a == nil || a.State == "draft":
		return backToQuote(c.token, "accept")
	case a.State != "pending":
		return backToQuote(c.token, "closed")
	case pastValidUntil(v.ValidUntil, now(), siteZone()):
		return backToQuote(c.token, "expired")
	}
	if err := attachHold(cq, c.s); err != nil {
		logf("warn", "quotes: date hold unreadable")
		return backToQuote(c.token, "nopay")
	}
	hold := cq.Hold
	if hold != nil && hold.State != "held" {
		hold = nil
	}
	if hold != nil && hold.Version != v.Version {
		// A send that could not move the hold leaves it on an older version, which
		// the webhook would not book: re-point it once, or refuse before taking money.
		n, err := dbExecN(followHoldSQL, cq.ID, v.Version, now().UTC().Format(time.RFC3339Nano))
		if err != nil || n == 0 {
			logf("warn", "quotes: hold not moved to version %d", v.Version)
			return backToQuote(c.token, "holdshort")
		}
		hold.Version = v.Version
	}
	if hold == nil && datesOn(c.s) {
		var taken bool
		if err := dbJSON(dateTakenSQL, &taken, cq.ID); err != nil {
			logf("warn", "quotes: quote date unreadable")
			return backToQuote(c.token, "nopay")
		}
		if taken {
			return backToQuote(c.token, "datetaken")
		}
	}
	if p := cq.Payment; p != nil && p.Status == "pending" && p.CheckoutURL != "" && sessionFitsHold(p, hold) {
		if exp, err := time.Parse(time.RFC3339Nano, p.ExpiresAt); err == nil && exp.After(now().Add(reuseSessionLeft)) {
			return backToQuote(c.token, "pay")
		}
	}
	origin := ""
	if c.s.stripeReady() {
		origin = siteOrigin()
	}
	t, err := clientTotals(v, a.Ticked)
	if origin == "" || err != nil || t.DepositMinor <= 0 {
		return backToQuote(c.token, "nopay")
	}
	// The webhook may never have arrived (a wrong signing secret): do not open a
	// second session for a deposit whose last session the customer completed.
	dl := newDeadline(checkoutBudget)
	if p := cq.Payment; p != nil {
		done, err := stripeSessionDone(c.s.StripeKey, p.SessionID, p.Status, dl)
		if err != nil {
			logf("warn", "quotes: last checkout session not readable")
			return backToQuote(c.token, "nopay")
		}
		if done {
			return backToQuote(c.token, "paid")
		}
	}
	attempt, err := paymentAttempts(a.ID)
	if err != nil {
		logf("warn", "quotes: payment attempts unreadable")
		return backToQuote(c.token, "nopay")
	}
	at := now()
	expires := at.Add(stripeSessionLife)
	var dateID int64
	var holdVersion int
	if hold != nil {
		var ok bool
		if expires, ok = checkoutExpiry(hold, at); !ok {
			return backToQuote(c.token, "holdshort")
		}
		dateID, holdVersion = hold.ID, v.Version
	}
	in := checkoutIn{QuoteID: cq.ID, AcceptanceID: a.ID, Version: v.Version, Attempt: attempt, Ref: cq.Ref,
		Email: cq.CustomerEmail, Currency: v.Currency, Amount: t.DepositMinor,
		SuccessURL: origin + quoteHref(c.token, "paid", 0), CancelURL: origin + quoteHref(c.token, "cancel", 0),
		ExpiresAt: expires, DateID: dateID, HoldVersion: holdVersion}
	id, pageURL, err := stripeCreateSession(c.s.StripeKey, in, newDeadline(checkoutBudget)) // its own budget: a slow read must not starve it
	if err != nil {
		logf("warn", "quotes: checkout session not created")
		return backToQuote(c.token, "nopay")
	}
	ok, err := recordPayment(paymentIn{AcceptanceID: a.ID, Attempt: attempt, SessionID: id, CheckoutURL: pageURL,
		AmountMinor: t.DepositMinor, Currency: v.Currency, ExpiresAt: in.ExpiresAt, At: at, DateID: dateID})
	if err != nil || !ok {
		logf("warn", "quotes: checkout session not stored")
		return backToQuote(c.token, "nopay")
	}
	return backToQuote(c.token, "pay")
}

// Stripe takes a session expiry from 30 minutes to 24 hours ahead.
const (
	minSessionLife = 30 * time.Minute
	maxSessionLife = 24 * time.Hour
	// sessionMargin keeps the expiry clear of the 30 minute floor while the
	// request travels to Stripe.
	sessionMargin = 2 * time.Minute
)

// checkoutExpiry is when a session for a held date ends: the end of the hold
// or 24 hours from now, whichever is first. It reports false when that is
// less than 30 minutes away: the customer must ask for the hold to be
// extended first.
func checkoutExpiry(h *holdView, at time.Time) (time.Time, bool) {
	exp, err := time.Parse(time.RFC3339Nano, h.ExpiresAt)
	if err != nil {
		return time.Time{}, false
	}
	if limit := at.Add(maxSessionLife); exp.After(limit) {
		exp = limit
	}
	if exp.Before(at.Add(minSessionLife + sessionMargin)) {
		return time.Time{}, false
	}
	return exp, true
}

// sessionFitsHold reports whether an open session may be reused: with no hold
// any session, with a hold only one made for that hold.
func sessionFitsHold(p *paymentRow, h *holdView) bool {
	return h == nil || (p.DateID != nil && *p.DateID == h.ID)
}

func serveQuoteDecline(r sdk.HTTPRequest) sdk.HTTPResponse {
	c, done := openClientCall(r)
	if done != nil {
		return *done
	}
	reason, ok := declineText(c.form.Get("reason"), capRunes(oneLine(c.form.Get("detail")), maxDetailRunes))
	if !ok {
		return backToQuote(c.token, "decline")
	}
	moved, err := recordDecline(c.cq.ID, reason, now())
	if err != nil {
		logf("warn", "quotes: decline not saved")
		return unavailable()
	}
	if !moved {
		return backToQuote(c.token, "closed")
	}
	notifyOwner(c.s, ownerNote{Kind: "declined", Ref: c.cq.Ref, Customer: c.cq.CustomerName, Email: c.cq.CustomerEmail, Reason: reason})
	return backToQuote(c.token, "declined")
}

func serveQuoteAsk(r sdk.HTTPRequest) sdk.HTTPResponse {
	c, done := openClientCall(r)
	if done != nil {
		return *done
	}
	text := strings.TrimSpace(c.form.Get("text"))
	if text == "" || len([]rune(text)) > maxAskRunes {
		return backToQuote(c.token, "ask")
	}
	at := now()
	ok, err := recordAsk(c.cq.ID, askReason(text), at)
	if err != nil {
		logf("warn", "quotes: question not saved")
		return unavailable()
	}
	if !ok {
		return backToQuote(c.token, "closed")
	}
	if askMailDue(c.cq.ID, at) {
		notifyOwner(c.s, ownerNote{Kind: "asked", Ref: c.cq.Ref, Customer: c.cq.CustomerName, Email: c.cq.CustomerEmail, Text: text})
	} else {
		logf("info", "quotes: question stored, owner mail skipped (limit)")
	}
	return backToQuote(c.token, "asked")
}
