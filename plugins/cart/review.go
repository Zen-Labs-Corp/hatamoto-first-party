package main

import (
	"encoding/json"
	"strconv"
)

// The review request: one mail per order, only to a buyer who ticked the box
// and only with review_requests = opt_in (CONTRACT.md sections 24, 25 and 29).
// queueReviews makes the rows, sendReviews claims and mails them. Like the
// checkout reminder it is mailed by the mail cron within max_recovery_mails_hour.

const (
	reviewBatch = 50 // rows queued per run

	// sqlQueueReviews adds the row of each shipped or collected order that gave
	// the review consent. $1 now, $2 review_after_days, $3 withdrawal_grace_days.
	// The mail is due review_after_days after shipped_at plus the grace days, or
	// after collected_at. Orders that have a row are skipped, so every run
	// reaches the next batch. $4 the batch size.
	sqlQueueReviews = `INSERT INTO review_requests (order_id, due_at, created_at)
SELECT id, COALESCE(collected_at, shipped_at + make_interval(days => $3::int)) + make_interval(days => $2::int), $1::timestamptz
FROM orders
WHERE review_consent_at IS NOT NULL AND anonymised_at IS NULL AND status IN ('shipped', 'collected')
  AND COALESCE(collected_at, shipped_at) IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM review_requests r WHERE r.order_id = orders.id)
ORDER BY id LIMIT $4::int
ON CONFLICT (order_id) DO NOTHING`

	// sqlClaimReview marks one due row sent and stores the hash of its
	// unsubscribe token before anything is mailed, so a request is never sent
	// twice; two crons never take the same row. It answers the order's address
	// and its distinct products, or null. $1 now, $2 the token hash.
	sqlClaimReview = `WITH c AS (SELECT r.order_id FROM review_requests r JOIN orders o ON o.id = r.order_id
  WHERE r.sent_at IS NULL AND r.unsubscribed_at IS NULL AND r.due_at <= $1::timestamptz
    AND o.status IN ('shipped', 'collected') AND o.anonymised_at IS NULL AND o.review_consent_at IS NOT NULL
  ORDER BY r.due_at, r.order_id LIMIT 1 FOR UPDATE OF r SKIP LOCKED),
u AS (UPDATE review_requests r SET sent_at = $1::timestamptz, token_hash = $2 FROM c WHERE r.order_id = c.order_id RETURNING r.order_id)
SELECT coalesce((SELECT jsonb_build_object('order_id', u.order_id, 'email', COALESCE(NULLIF(o.email, ''), o.checkout_email),
  'products', coalesce((SELECT jsonb_agg(jsonb_build_object('product_id', p.product_id, 'name', p.name) ORDER BY p.pos)
    FROM (SELECT DISTINCT ON (product_id) product_id, name, pos FROM order_lines WHERE order_id = u.order_id ORDER BY product_id, pos) p), '[]'::jsonb))
  FROM u JOIN orders o ON o.id = u.order_id), 'null'::jsonb)`

	// sqlUnclaimReview undoes a claim whose mail the host did not take, and the
	// tokens minted for it. $1 order id.
	sqlUnclaimReview = `WITH t AS (DELETE FROM review_tokens WHERE order_id = $1)
UPDATE review_requests SET token_hash = NULL, sent_at = NULL WHERE order_id = $1`

	// sqlReviewTokens stores one token hash per product, valid until $3. $1
	// order id, $2 a JSON array of {product_id, token_hash}.
	sqlReviewTokens = `INSERT INTO review_tokens (order_id, product_id, token_hash, expires_at)
SELECT $1::bigint, x->>'product_id', x->>'token_hash', $3::timestamptz FROM jsonb_array_elements($2::jsonb) x
ON CONFLICT DO NOTHING`

	// sqlQueueReviewEvent queues cart.review_requested for a sent review mail;
	// the key makes a repeat a no-op. $1 order id, $2 now.
	sqlQueueReviewEvent = `INSERT INTO event_queue (name, order_id, ref_id, key, created_at)
SELECT '` + evReviewRequested + `', $1::bigint, 1, '` + evReviewRequested + `-' || $1::bigint || '-1', $2::timestamptz
WHERE EXISTS (SELECT 1 FROM review_tokens WHERE order_id = $1::bigint)
ON CONFLICT (key) DO NOTHING`
)

// claimedReview is what sqlClaimReview answers.
type claimedReview struct {
	OrderID  int64  `json:"order_id"`
	Email    string `json:"email"`
	Products []struct {
		ProductID string `json:"product_id"`
		Name      string `json:"name"`
	} `json:"products"`
}

// reviewLink is one product of the review request mail and its link.
type reviewLink struct{ Name, URL string }

// queueReviews adds the review requests that are not queued yet.
func queueReviews(f flow) error {
	return dbExec(sqlQueueReviews, stamp(now()), f.ReviewAfterDays, f.GraceDays, reviewBatch)
}

// reviewDoc is the review request mail: one link per product and the
// unsubscribe link. It makes no host call.
func reviewDoc(f flow, links []reviewLink, unsubURL string) mailDoc {
	d := mailDoc{Subject: "How was your order from " + shopLabel(f) + "?"}
	d.Lead = []string{"Thank you for your order from " + shopLabel(f) + ". This is the one email you asked for: please tell us what you think."}
	for _, l := range links {
		d.Links = append(d.Links, [2]string{"Review " + plainText(l.Name, false), l.URL})
	}
	d.Links = append(d.Links, [2]string{"Stop these emails", unsubURL})
	return d
}

// sendReviews mails the review requests that are due until the budget or the
// time is spent. It follows the rules of sendReminders: a claim the host does
// not take is undone and the run stops, any other failure leaves the row
// marked so a request is never sent twice. Each link carries its own random
// token; only its sha-256 is stored. A sent mail queues cart.review_requested
// with those hashes; the maintain cron publishes it.
func sendReviews(f flow, b *recoveryBudget, over func() bool) {
	if f.ReviewRequests != "opt_in" {
		return
	}
	origin := ""
	for b.Mails > 0 && !over() {
		unsub, err := newToken()
		if err != nil {
			return
		}
		var c *claimedReview
		if err := dbJSON(sqlClaimReview, &c, stamp(now()), tokenHash(unsub)); err != nil {
			logLine("cart review claim failed: " + hostCode(err))
			return
		}
		if c == nil {
			return
		}
		if origin == "" {
			origin = siteOrigin()
		}
		if origin == "" {
			_ = dbExec(sqlUnclaimReview, c.OrderID) // no site address yet: no working link
			return
		}
		if !validEmail(c.Email) {
			continue
		}
		var links []reviewLink
		var hashes []map[string]string
		unavailable := false
		for _, p := range c.Products {
			pr, code := getProduct(p.ProductID, f.Currency)
			if code == "gone" {
				continue
			}
			if code != "" {
				unavailable = true
				break
			}
			token, err := newToken()
			if err != nil {
				unavailable = true
				break
			}
			hashes = append(hashes, map[string]string{"product_id": p.ProductID, "token_hash": tokenHash(token)})
			links = append(links, reviewLink{Name: pr.Name, URL: origin + pr.Path + "?rate=" + token})
		}
		if unavailable {
			_ = dbExec(sqlUnclaimReview, c.OrderID)
			return
		}
		if len(links) == 0 {
			continue // every product is gone: nothing to ask about
		}
		doc, err := json.Marshal(hashes)
		if err == nil {
			err = dbExec(sqlReviewTokens, c.OrderID, string(doc), stamp(now().AddDate(0, 0, reviewTokenDays)))
		}
		if err == nil {
			d := reviewDoc(f, links, origin+pathUnsubscribe+"?t="+unsub)
			d.To = c.Email
			var t mailText
			if t, err = loadMailText(mailReviewRequest); err == nil {
				d = t.apply(d, mailVars{Shop: shopLabel(f)})
				var m outMail
				var ok bool
				if m, ok, err = d.out(); err == nil && ok {
					m.Headers = unsubscribeHeaders(origin, unsub)
					err = sendMail(m)
				}
			}
		}
		switch {
		case err == nil:
			b.Mails--
			_ = dbExec(sqlMailEvent, c.OrderID, stamp(now()), mailReviewRequest)
			// Queued only now: a claim undone before the send deletes its tokens.
			if err := dbExec(sqlQueueReviewEvent, c.OrderID, stamp(now())); err != nil {
				logLine("cart review event failed: " + hostCode(err) + " (order " + strconv.FormatInt(c.OrderID, 10) + ")")
			}
		case stopsRecovery(err):
			_ = dbExec(sqlUnclaimReview, c.OrderID)
			return
		default:
			logLine("cart review request failed: " + hostCode(err) + " (order " + strconv.FormatInt(c.OrderID, 10) + ")")
		}
	}
}
