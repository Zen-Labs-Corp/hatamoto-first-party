package main

import (
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const thanksGiftSQL = `SELECT jsonb_build_object('status', g.status, 'first_name', g.first_name, 'email', COALESCE(d.email, ''),
 'amount_minor', g.amount_minor, 'currency', g.currency, 'label', g.designation_label,
 'kind', g.designation_kind, 'ref', g.designation_ref)
FROM gifts g LEFT JOIN donors d ON d.id = g.donor_id WHERE g.stripe_session_id = $1::text`

// pageThanks shows the thank-you page for a Checkout session. It never writes:
// the webhook is the authority on what was paid. A pending gift is checked on
// Stripe, within the render budget, only to decide what to show.
func pageThanks(p sdk.PageContext, s settings) sdk.PageContext {
	notFound := func() sdk.PageContext {
		return notice(p, s, "Gift not found", "Please use the link in your receipt email.", "", "")
	}
	id := p.Query["session_id"]
	if !idRe.MatchString(id) {
		return notFound()
	}
	var g struct {
		Status      string `json:"status"`
		FirstName   string `json:"first_name"`
		Email       string `json:"email"`
		AmountMinor int64  `json:"amount_minor"`
		Currency    string `json:"currency"`
		Label       string `json:"label"`
		Kind        string `json:"kind"`
		Ref         string `json:"ref"`
	}
	if err := dbJSON(thanksGiftSQL, &g, id); err != nil {
		return notFound()
	}
	thanks := func() sdk.PageContext {
		c := map[string]any{"view": "thanks", "first_name": g.FirstName,
			"amount_text": formatAmount(g.AmountMinor, g.Currency), "designation_label": g.Label,
			"email": g.Email, "trust": trustContent(s)}
		// The total is read fresh, not from the stats cache. A failure leaves it out.
		if st, ok := queryStats(s, designation{g.Kind, g.Ref, g.Label}, nil); ok && st.RaisedMinor > 0 {
			c["designation_total"] = formatAmount(st.RaisedMinor, st.Currency)
		}
		return placeBlock(p, c)
	}
	processing := func() sdk.PageContext {
		return placeBlock(p, map[string]any{"view": "processing", "trust": trustContent(s)})
	}
	switch g.Status {
	case "paid":
		return thanks()
	case "pending":
	case "failed":
		return notice(p, s, "Payment failed", "The payment did not go through. No gift was taken.", pathDonate, "Try again")
	case "expired":
		return notice(p, s, "This payment link has ended", "Please start again.", pathDonate, "Make a gift")
	default: // refunded
		return notice(p, s, "This gift was refunded", "The gift was returned to you.", "", "")
	}
	var sess stripeSession
	err := stripeCall(s, "GET", "/v1/checkout/sessions/"+id, nil, "", newDeadline(3*time.Second), &sess)
	switch {
	case err != nil:
		return processing() // fail soft
	case sess.PaymentStatus == "paid" && sess.AmountTotal == g.AmountMinor && strings.EqualFold(sess.Currency, g.Currency):
		return thanks()
	case sess.Status == "complete" && sess.PaymentStatus != "paid":
		return processing()
	}
	return notice(p, s, "Payment not finished", "Your payment was not completed.", pathDonate, "Back to the gift form")
}
