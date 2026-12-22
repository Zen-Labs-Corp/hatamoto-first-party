package main

import (
	"bytes"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// Cancelling a time is the owner's call. The request marks the time cancelled
// and queues one slot_cancelled mail per guest address in the same statement;
// the refunds follow in the mail cron. A time with a cancelled status takes no
// new holds, as the hold guard needs status = 'open'.

func init() {
	composers["slot_cancelled"] = composeSlotCancelled
}

type cancelTimeBody struct {
	Reason string `json:"reason"`
}

// cancelTimeRes is what the cancel statement reports.
type cancelTimeRes struct {
	Done   bool    `json:"done"`
	Mails  int     `json:"mails"`
	Status *string `json:"status"`
	Left   int     `json:"left"`
}

// serveCancelTime answers POST /admin/times/{id}/cancel. A second submit
// answers 200 with already: true and changes nothing.
func serveCancelTime(r sdk.HTTPRequest, rawID string) sdk.HTTPResponse {
	if r.User == nil || r.User.Role != "owner" {
		return forbidden()
	}
	id, ok := parseID(rawID)
	if !ok {
		return failReply(http.StatusBadRequest, "bad id")
	}
	var b cancelTimeBody
	if msg := decodeBody(r, &b); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	reason, ok := cleanText(b.Reason, 500)
	if !ok {
		return failReply(http.StatusUnprocessableEntity, "give a reason for the guests")
	}
	var res cancelTimeRes
	err := dbJSON(`WITH s AS (UPDATE slots SET status = 'cancelled', cancel_reason = $2 WHERE id = $1 AND status <> 'cancelled' AND ends_at > now() RETURNING id, entity_id),
 m AS (INSERT INTO email_sends (kind, ref_id, event_id, order_id, email_hash, code)
    SELECT DISTINCT ON (lower(o.email)) 'slot_cancelled', s.id, s.entity_id, o.id, `+hashSQL+`, `+codeSQL+`
    FROM s JOIN orders o ON o.slot_id = s.id
    WHERE o.status IN ('paid', 'confirmed') AND o.anonymised_at IS NULL AND o.email <> ''
    ORDER BY lower(o.email), o.id ON CONFLICT DO NOTHING RETURNING id)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM s), 'mails', (SELECT count(*) FROM m),
    'status', (SELECT status FROM slots WHERE id = $1),
    'left', (SELECT count(*) FROM orders WHERE slot_id = $1 AND status IN ('pending', 'paid', 'confirmed')))`, &res, id, reason)
	if err != nil {
		return unavailable()
	}
	switch {
	case res.Done:
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": "cancelled", "mails": res.Mails, "left": res.Left})
	case res.Status == nil:
		return failReply(http.StatusNotFound, "not found")
	case *res.Status == "cancelled":
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "already": true, "left": res.Left})
	}
	return failReply(http.StatusConflict, "this time is over")
}

var slotCancelledTmpl = template.Must(template.New("slotCancelled").Parse(`<p>{{.Greeting}}</p>
{{range .Lines}}<p>{{.}}</p>
{{end}}{{range .Links}}<p>{{.Text}}: <a href="{{.Href}}">{{.Href}}</a></p>
{{end}}{{if .Signature}}<p>{{.Signature}}</p>{{end}}
`))

// composeSlotCancelled builds the mail to a guest of a cancelled time. It is
// transactional: no unsubscribe link and no amount, as an earlier partial
// refund would make one wrong. The queued row is deleted when the time is not
// cancelled (any more).
func composeSlotCancelled(s sendRow) (outMail, bool, error) {
	o, err := readOrderMail(s.OrderID)
	if err != nil || o == nil || o.Anonymised || o.Email == "" {
		return outMail{}, false, err
	}
	f, err := readSlotFacts(s.RefID)
	if err != nil {
		return outMail{}, false, err
	}
	if f == nil || f.Status != "cancelled" {
		return outMail{}, false, dbExec(`DELETE FROM email_sends WHERE id = $1 AND status = 'queued'`, s.ID)
	}
	entry, found, err := readSlotEntry(s.EventID)
	if err != nil {
		return outMail{}, false, err
	}
	set := loadSettings()
	name := plainText(entry.Name, false)
	when, zoneLine := slotWhen(*f, slotZone(*f, entry))
	d := autoData{Greeting: greeting(o.Name), Signature: set.SenderName}
	d.Lines = append(d.Lines, name+" on "+when+" is cancelled.", "Reason: "+plainText(f.Reason, false), zoneLine)
	if o.Total > 0 {
		d.Lines = append(d.Lines, "Any payment for this booking is refunded in full to the card or account you paid with.")
	}
	if link := entryLink(entry, set.SiteURL); found && link != "" {
		d.Links = append(d.Links, pageLink{link, "Pick another time"})
	}
	var buf bytes.Buffer
	if err := slotCancelledTmpl.Execute(&buf, d); err != nil {
		return outMail{}, false, err
	}
	var text strings.Builder
	text.WriteString(d.Greeting + "\n\n")
	for _, l := range d.Lines {
		text.WriteString(l + "\n")
	}
	for _, l := range d.Links {
		text.WriteString("\n" + l.Text + ": " + l.Href + "\n")
	}
	if d.Signature != "" {
		text.WriteString("\n" + d.Signature + "\n")
	}
	return outMail{To: o.Email, Subject: "Cancelled: " + name + ", " + when, Text: text.String(), HTML: buf.String()}, true, nil
}

// entryLink is the address of the entry's page: its URL when absolute, else
// the URL on the site's origin; empty when there is no origin.
func entryLink(e slotEntry, siteURL string) string {
	if httpURL(e.URL) {
		return e.URL
	}
	if origin := originOf("", siteURL); origin != "" && strings.HasPrefix(e.URL, "/") {
		return origin + e.URL
	}
	return ""
}

const (
	sweepBatch    = 20
	sweepMaxTries = 8               // failed provider refunds before the owner is asked to step in
	minRefundTime = 3 * time.Second // a provider call starts only with this much time left
)

// sweepOrder is an order of a cancelled time that still needs its money or
// its places given back.
type sweepOrder struct {
	ID       int64  `json:"id"`
	SlotID   int64  `json:"slot_id"`
	Status   string `json:"status"`
	Provider string `json:"provider"`
	PayCode  string `json:"pay_code"`
	Ref      string `json:"payment_ref"`
	Total    int64  `json:"total_cents"`
	Refunded int64  `json:"refunded_cents"`
	Currency string `json:"currency"`
}

// sweepFailures counts the failed provider refunds of an order: one
// payment_events row each (provider "sweep"), so no migration is needed.
const sweepFailures = `(SELECT count(*) FROM payment_events e WHERE e.provider = 'sweep' AND e.order_id = o.id)`

// slotCancelStep settles the orders of cancelled times that ended less than
// 30 days ago: pending holds are released, free orders cancelled (a free
// booking is a paid order with a zero total) and paid
// Stripe or PayPal orders refunded in full. Refunding goes through the claim,
// the same idempotency key as the owner's refund and a guarded statement, so
// a second run, or an owner's refund of the same amount, never pays twice. A
// provider failure keeps the claim and goes to the back of the queue: the
// order is tried again after refundClaimTTL doubled per failure, and after
// sweepMaxTries failures it is flagged refund_failed and left for the owner. A paid order with no provider reference is left for the
// owner. Errors end the step; the next run goes on.
func slotCancelStep(budget time.Duration) {
	deadline := now().Add(budget)
	var rows []sweepOrder
	err := dbJSON(`SELECT coalesce(jsonb_agg(to_jsonb(x) - 'n' ORDER BY x.n), '[]'::jsonb) FROM (
  SELECT row_number() OVER (ORDER BY o.refund_claimed_at NULLS FIRST, o.id) AS n, o.id, o.slot_id, o.status, coalesce(o.provider, '') AS provider, coalesce(o.pay_code, '') AS pay_code,
    coalesce(o.payment_ref, '') AS payment_ref, o.total_cents, o.refunded_cents, coalesce(o.currency, '') AS currency
  FROM orders o JOIN slots s ON s.id = o.slot_id
  WHERE s.status = 'cancelled' AND s.ends_at > now() - interval '30 days'
    AND (o.status IN ('pending', 'confirmed') OR (o.status = 'paid' AND o.total_cents = 0)
      OR (o.status = 'paid' AND o.total_cents > 0 AND o.provider IN ('stripe', 'paypal') AND coalesce(o.payment_ref, '') <> ''
      AND o.refunded_cents < o.total_cents AND `+sweepFailures+` < $2
      AND (o.refund_claimed_at IS NULL OR o.refund_claimed_at < now() - interval '`+refundClaimTTL+`' * power(2, `+sweepFailures+`))))
  ORDER BY n LIMIT $1) x`, &rows, sweepBatch, sweepMaxTries)
	if err != nil || len(rows) == 0 {
		return
	}
	set := loadSettings()
	for _, o := range rows {
		if !now().Before(deadline) {
			return
		}
		var err error
		switch o.Status {
		case "pending":
			_, err = releaseHold(o.ID, "cancelled")
		case "confirmed":
			_, err = cancelPaidOrder(o.ID, o.SlotID)
		case "paid":
			if o.Total == 0 { // a free booking: no money to return
				_, err = cancelPaidOrder(o.ID, o.SlotID)
				break
			}
			if deadline.Sub(now()) < minRefundTime {
				return
			}
			err = refundForCancelledTime(set, o, deadline)
		}
		if err != nil {
			return
		}
	}
}

// refundForCancelledTime refunds what is left of a paid order in full and
// books it, with the guest's slot_cancelled mail, in one statement. A
// provider failure is not an error of the step: the claim stays.
func refundForCancelledTime(set settings, o sweepOrder, deadline time.Time) error {
	claimed, err := claimRefund(o.ID, o.Refunded)
	if err != nil || !claimed {
		return err
	}
	amount := o.Total - o.Refunded
	key := idemKey(o.PayCode, "refund-"+strconv.FormatInt(o.Refunded, 10)+"-"+strconv.FormatInt(amount, 10))
	dl := newDeadline(min(8*time.Second, deadline.Sub(now())))
	if o.Provider == "stripe" {
		_, err = stripeRefund(set, o.Ref, amount, key, dl)
	} else {
		_, err = paypalRefund(set, o.Ref, amount, o.Currency, key, dl)
	}
	if err != nil {
		return noteRefundFailure(o.ID)
	}
	_, err = refundRows(o.ID, amount, o.Refunded, true, "[]", o.SlotID)
	return err
}

// noteRefundFailure records one failed provider refund of an order. The
// claim stays, which sends the order to the back of the sweep. At the
// sweepMaxTries-th failure the order is flagged refund_failed: the sweep stops
// and the owner refunds it from Orders.
func noteRefundFailure(id int64) error {
	return dbExec(`WITH f AS (INSERT INTO payment_events (provider, event_id, order_id, outcome)
  VALUES ('sweep', $1::bigint::text || '-' || gen_random_uuid()::text, $1::bigint, 'refund_failed') RETURNING order_id)
UPDATE orders o SET problem = 'refund_failed' WHERE o.id = $1::bigint AND (SELECT count(*) FROM f) = 1
  AND (SELECT count(*) FROM payment_events e WHERE e.provider = 'sweep' AND e.order_id = o.id) + 1 >= $2`, id, sweepMaxTries)
}
