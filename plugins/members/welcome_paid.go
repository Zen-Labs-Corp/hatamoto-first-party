package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"hatamoto.dev/sdk"
)

const (
	returnWait   = 3500 * time.Millisecond // render.page may hold an instance this long
	returnWindow = 24 * time.Hour          // a Checkout session older than this signs nobody in

	mailedNote = "Your payment went through. Check your email for a link to sign in and start your plan."
	paidNote   = "Your payment went through. Sign in with your email to continue."
)

var checkoutSessionRe = regexp.MustCompile(`^cs_(test|live)_[A-Za-z0-9]{1,250}$`)

const (
	sqlClaimReturn   = `INSERT INTO stripe_events (event_id, type) VALUES ($1, 'checkout.return') ON CONFLICT (event_id) DO NOTHING`
	sqlReleaseReturn = `DELETE FROM stripe_events WHERE event_id = $1 AND type = 'checkout.return'`
)

// returnOutcome is what the return from Checkout did for the welcome page.
// Session and Cookie are set when the payer was signed in just now; Cookie is
// nil when they already were. Note is set when the return could not be
// confirmed because Stripe or the database did not answer.
type returnOutcome struct {
	Session  *session
	Cookie   *sdk.SetCookie
	TierName string
	Note     string
	Course   *courseReturn // set when the session was a course order
}

// completeCheckoutReturn handles /welcome?session_id=...: the payer comes back
// from Stripe, usually before the webhook. The session is read from Stripe
// with the plugin's key, never trusted from the URL, and must be finished,
// a subscription of this plugin and no older than a day. The return is
// claimed once (the claim is a stripe_events row), then applied with the same
// function the webhook uses, and the payer is signed in. A second use of the
// same session id signs nobody in. Every failure leaves the page as it was.
//
// current is the session the browser already holds, if any: it is kept when it
// is the payer's own.
func completeCheckoutReturn(sessionID string, at time.Time, current *session) returnOutcome {
	var none returnOutcome
	if !checkoutSessionRe.MatchString(sessionID) {
		return none
	}
	s, err := loadSettings()
	if err != nil || !s.stripeReady() {
		return none
	}
	var raw json.RawMessage
	if err := stripeCall(s, "GET", "/v1/checkout/sessions/"+sessionID, nil, "", newDeadline(returnWait), &raw); err != nil {
		logWarn("return: stripe " + err.Error())
		if errors.Is(err, errProviderRefused) { // not a session of this account
			return none
		}
		return returnOutcome{Note: paidNote}
	}
	var head struct {
		Status        string `json:"status"`
		PaymentStatus string `json:"payment_status"`
		Created       int64  `json:"created"`
	}
	if json.Unmarshal(raw, &head) != nil {
		return none
	}
	age := at.Sub(time.Unix(head.Created, 0))
	paid := head.PaymentStatus == "paid" || head.PaymentStatus == "no_payment_required"
	if head.Status != "complete" || !paid || age > returnWindow || age < -5*time.Minute {
		return none
	}
	if cs, orderID, ok := courseOrderOf(raw); ok {
		return courseCheckoutReturn(sessionID, cs, orderID, at, current)
	}
	ev := stripeEvent{Type: "checkout.session.completed", Created: head.Created}
	ev.Data.Object = raw
	patch, handled, err := mapEvent(ev)
	if err != nil || !handled {
		return none
	}
	if patch.Tier != "" {
		if ok, err := tierAllowed(patch.Tier); err != nil || !ok {
			return none
		}
	}

	claim := "ret_" + hashHex(sessionID)
	n, err := dbExecN(sqlClaimReturn, claim)
	if err != nil {
		logWarn("return: claim " + hostCode(err))
		return returnOutcome{Note: paidNote}
	}
	if n != 1 { // used before
		return none
	}
	release := func() {
		if err := dbExec(sqlReleaseReturn, claim); err != nil {
			logWarn("return: release " + hostCode(err))
		}
	}
	memberID, signIn, err := applyCheckoutCompleted(patch)
	if err != nil {
		logWarn("return: apply " + hostCode(err))
		release() // the payer may reload, and the webhook still applies the plan
		if errors.Is(err, errNoEmail) {
			return none
		}
		return returnOutcome{Note: paidNote}
	}

	out := returnOutcome{}
	if t, err := tierBySlug(patch.Tier); err == nil && t != nil {
		out.TierName = oneLine(t.Name)
	}
	if !signIn { // an existing member's address: the claim link in their mail is the way in
		return returnOutcome{TierName: out.TierName, Note: mailedNote}
	}
	if current != nil && current.MemberID == memberID {
		out.Session = current
		return out
	}
	rawCookie, csrf, err := createSession(memberID)
	if err != nil {
		logWarn("return: session " + hostCode(err))
		return returnOutcome{TierName: out.TierName, Note: paidNote}
	}
	out.Session = &session{MemberID: memberID, Email: patch.Email, Status: "active", CSRF: csrf}
	out.Cookie = &sdk.SetCookie{Name: sessionCookie, Value: rawCookie, MaxAge: sessionMaxAge, Path: "/"}
	return out
}

// hashHex is a short fixed-length name for a Stripe id.
func hashHex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:32]
}

// paidWelcome adds the paid lines to the welcome content: the plan line for a
// payer who is signed in, or the note when the return could not be confirmed.
func paidWelcome(c map[string]any, ret returnOutcome) map[string]any {
	if ret.Course != nil {
		return courseWelcome(c, ret)
	}
	if ret.Session != nil && ret.TierName != "" {
		c["paid_line"] = ret.TierName + " starts today."
	} else if ret.Session != nil {
		c["paid_line"] = "Your plan starts today."
	}
	if ret.Note != "" {
		c["paid_note"] = ret.Note
	}
	return c
}

// invoiceNote is the welcome line after an invoice join: the invoice is on its
// way, and the membership runs to the period end. It is empty unless the
// member's plan is an invoice plan with an end date. The billing email is not
// stored, so it is not echoed.
func invoiceNote(sess *session) string {
	p, err := planOf(sess.MemberID)
	if err != nil {
		logWarn("welcome: plan " + hostCode(err))
		return ""
	}
	if p.Collection != "invoice" || p.PeriodEnd == nil {
		return ""
	}
	return "Your invoice is on its way to your billing email. Membership runs to " + p.PeriodEnd.UTC().Format(cardDate) + "."
}
