package main

import (
	"maps"
	"strconv"

	"hatamoto.dev/sdk"
)

// The checkout reminder: one mail per cart, only to a buyer who ticked the box,
// after the hold of the cart's newest order ran out (CONTRACT.md sections 24
// and 25). queueReminders makes the rows, sendReminders claims and mails them.

const (
	reminderBatch = 100 // rows queued per run

	// reminderQualifies holds for the order o that may carry a reminder, at the
	// time $1 with the delay $2 in minutes: expired, ticked, past the delay and
	// not older than the restore window, the newest order of its cart, the cart
	// still has lines, the address has not paid since and has not unsubscribed.
	// An anonymised order has no checkout_email left. A re-held order is
	// pending again and a paid one is not expired, so neither qualifies.
	reminderQualifies = `o.status = 'expired' AND o.remind_consent_at IS NOT NULL AND o.checkout_email <> '' AND o.cart_id <> ''
  AND o.hold_until + $2::int * interval '1 minute' <= $1::timestamptz
  AND o.hold_until > $1::timestamptz - interval '7 days'
  AND NOT EXISTS (SELECT 1 FROM orders n WHERE n.cart_id = o.cart_id AND n.id > o.id)
  AND EXISTS (SELECT 1 FROM cart_lines l WHERE l.cart_id = o.cart_id)
  AND NOT EXISTS (SELECT 1 FROM orders p WHERE p.paid_at IS NOT NULL AND p.paid_at >= o.created_at AND lower(p.email) = lower(o.checkout_email))
  AND NOT EXISTS (SELECT 1 FROM reminders u WHERE u.unsubscribed_at IS NOT NULL AND lower(u.email) = lower(o.checkout_email))`

	// sqlQueueReminders adds the row of every order that qualifies. One row per
	// cart, ever: a cart that was reminded (or unsubscribed) is not queued again.
	// $1 now, $2 the delay in minutes, $3 the batch size.
	sqlQueueReminders = `INSERT INTO reminders (cart_id, email, consent_at)
SELECT o.cart_id, o.checkout_email, o.remind_consent_at FROM orders o
WHERE ` + reminderQualifies + `
ORDER BY o.hold_until, o.id LIMIT $3::int
ON CONFLICT (cart_id) DO NOTHING`

	// sqlDropStaleReminders deletes the unsent rows whose order no longer
	// qualifies (re-held, paid, a newer order, the address unsubscribed, past the
	// window). $1 now, $2 the delay in minutes.
	sqlDropStaleReminders = `DELETE FROM reminders r WHERE r.sent_at IS NULL AND r.unsubscribed_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.cart_id = r.cart_id AND ` + reminderQualifies + `)`

	// sqlClaimReminder marks one due row sent and stores the hash of its token
	// before anything is mailed, so a reminder is never sent twice; two crons
	// never take the same row. It answers the row with the items of its order,
	// or null. $1 now, $2 the delay in minutes, $3 the token hash.
	sqlClaimReminder = `WITH c AS (SELECT r.id, o.id AS order_id FROM reminders r
    JOIN orders o ON o.cart_id = r.cart_id AND ` + reminderQualifies + `
  WHERE r.sent_at IS NULL AND r.unsubscribed_at IS NULL
  ORDER BY r.consent_at, r.id LIMIT 1 FOR UPDATE OF r SKIP LOCKED),
u AS (UPDATE reminders r SET token_hash = $3, sent_at = $1::timestamptz FROM c WHERE r.id = c.id RETURNING r.id, r.email, c.order_id)
SELECT coalesce((SELECT jsonb_build_object('id', u.id, 'order_id', u.order_id, 'email', u.email,
  'items', coalesce((SELECT jsonb_agg(jsonb_build_object('name', l.name, 'variant_label', l.variant_label, 'qty', l.qty) ORDER BY l.pos)
    FROM order_lines l WHERE l.order_id = u.order_id), '[]'::jsonb)) FROM u), 'null'::jsonb)`

	// sqlUnclaimReminder undoes a claim whose mail the host did not take.
	// $1 reminder id.
	sqlUnclaimReminder = `UPDATE reminders SET token_hash = NULL, sent_at = NULL WHERE id = $1`

	// sqlRestoreCart answers the cart id of a reminder link, or null: the token
	// was sent within the last 7 days, the cart still exists and no checkout
	// started from it since the send. A read only: opening the link again sets
	// the same cookie again, so a link scanner that opened it first uses nothing
	// up. $1 token hash, $2 now.
	sqlRestoreCart = `SELECT coalesce((SELECT to_jsonb(r.cart_id) FROM reminders r JOIN carts c ON c.id = r.cart_id
  WHERE r.token_hash = $1 AND r.sent_at > $2::timestamptz - interval '7 days'
    AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.cart_id = r.cart_id AND o.created_at > r.sent_at)), 'null'::jsonb)`
)

// claimedReminder is what sqlClaimReminder answers.
type claimedReminder struct {
	ID      int64          `json:"id"`
	OrderID int64          `json:"order_id"`
	Email   string         `json:"email"`
	Items   []reminderItem `json:"items"`
}

// reminderItem is one line of the abandoned order.
type reminderItem struct {
	Name         string `json:"name"`
	VariantLabel string `json:"variant_label"`
	Qty          int    `json:"qty"`
}

// queueReminders adds the rows that are due and drops the stale unsent ones.
func queueReminders(f flow) error {
	mins := f.RemindAfterMinutes
	if err := dbExec(sqlDropStaleReminders, stamp(now()), mins); err != nil {
		return err
	}
	return dbExec(sqlQueueReminders, stamp(now()), mins, reminderBatch)
}

// reminderDoc is the reminder mail: what was in the cart, the link back to it
// and the unsubscribe link. It makes no host call.
func reminderDoc(f flow, items []reminderItem, restoreURL, unsubURL string) mailDoc {
	d := mailDoc{Subject: "You left something in your cart at " + shopLabel(f)}
	d.Lead = []string{"You started a checkout at " + shopLabel(f) + " and did not finish it. This is the one reminder you asked for."}
	for _, it := range items {
		name := plainText(it.Name, false)
		if v := plainText(it.VariantLabel, false); v != "" {
			name += " (" + v + ")"
		}
		d.Rows = append(d.Rows, [2]string{name, "× " + strconv.Itoa(it.Qty)})
	}
	d.After = []string{"Your cart is kept for a while. Prices and stock are checked again when you check out."}
	d.Links = [][2]string{{"Back to your cart", restoreURL}, {"Stop reminders", unsubURL}}
	return d
}

// reminderLinks are the restore and unsubscribe links of a token.
func reminderLinks(origin, token string) (restore, unsub string) {
	return origin + "/cart?t=" + token, origin + pathUnsubscribe + "?t=" + token
}

// sendReminders mails the reminders that are due until the budget or the time
// is spent. A claim the host does not take (limited, unavailable) is undone and
// the run stops; any other failure leaves the row marked, so a reminder is
// never sent twice.
func sendReminders(f flow, b *recoveryBudget, over func() bool) {
	origin := ""
	for b.Mails > 0 && !over() {
		token, err := newToken()
		if err != nil {
			return
		}
		var c *claimedReminder
		if err := dbJSON(sqlClaimReminder, &c, stamp(now()), f.RemindAfterMinutes, tokenHash(token)); err != nil {
			logLine("cart reminder claim failed: " + hostCode(err))
			return
		}
		if c == nil {
			return
		}
		if origin == "" {
			origin = siteOrigin()
		}
		if origin == "" {
			_ = dbExec(sqlUnclaimReminder, c.ID) // no site address yet: no working link
			return
		}
		if !validEmail(c.Email) {
			continue
		}
		restore, unsub := reminderLinks(origin, token)
		d := reminderDoc(f, c.Items, restore, unsub)
		d.To = c.Email
		t, err := loadMailText(mailCheckoutReminder)
		if err == nil {
			d = t.apply(d, mailVars{Shop: shopLabel(f)})
			var m outMail
			var ok bool
			if m, ok, err = d.out(); err == nil && ok {
				m.Headers = unsubscribeHeaders(origin, token)
				err = sendMail(m)
			}
		}
		switch {
		case err == nil:
			b.Mails--
			_ = dbExec(sqlMailEvent, c.OrderID, stamp(now()), mailCheckoutReminder)
		case stopsRecovery(err):
			_ = dbExec(sqlUnclaimReminder, c.ID)
			return
		default:
			logLine("cart reminder failed: " + hostCode(err))
		}
	}
}

// restoreCart handles /cart?t=<token> of the reminder mail: a token that
// matches puts the reminder's cart in the cart cookie, and the page renders it
// as usual (prices are read live, stock is held again at checkout). Anything
// else, an error included, leaves the page as it was.
func restoreCart(p sdk.PageContext) sdk.PageContext {
	token := p.Query[qT]
	if !validToken(token) {
		return p
	}
	var id *string
	if err := dbJSON(sqlRestoreCart, &id, tokenHash(token), stamp(now())); err != nil || id == nil || !validCartID(*id) {
		return p
	}
	p.Cookies = maps.Clone(p.Cookies)
	if p.Cookies == nil {
		p.Cookies = map[string]string{}
	}
	p.Cookies[cookieCart] = *id
	p.SetCookies = append(append([]sdk.SetCookie(nil), p.SetCookies...), cartCookie(*id))
	return p
}
