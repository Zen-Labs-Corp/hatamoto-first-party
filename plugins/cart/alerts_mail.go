package main

// The three recovery mails of the stock alerts: the confirm mail of the double
// opt-in and the back in stock mail (the reminder is in reminder.go). Each
// claims its row before it mails (see recovery.go).

const (
	// sqlClaimConfirm marks the newest pending alert as confirm-mailed and stores
	// the hash of its token before anything is sent. A row older than a day waits
	// no longer (maintain deletes it unsent). $1 now, $2 token hash.
	sqlClaimConfirm = `WITH c AS (SELECT id FROM stock_alerts
  WHERE confirm_sent_at IS NULL AND consent_at IS NULL AND unsubscribed_at IS NULL AND created_at > $1::timestamptz - interval '1 day'
  ORDER BY created_at DESC, id DESC LIMIT 1 FOR UPDATE SKIP LOCKED),
u AS (UPDATE stock_alerts a SET confirm_sent_at = $1::timestamptz, token_hash = $2 FROM c WHERE a.id = c.id
  RETURNING a.id, a.product_id, a.variant_key, a.email)
SELECT coalesce((SELECT to_jsonb(u) FROM u), 'null'::jsonb)`

	// sqlUnclaimConfirm undoes a claim the host did not take. $1 alert id.
	sqlUnclaimConfirm = `UPDATE stock_alerts SET confirm_sent_at = NULL, token_hash = NULL WHERE id = $1 AND consent_at IS NULL`

	// sqlClaimBack marks the oldest confirmed alert whose variant can be bought
	// again as sent and stores the hash of its new token before anything is
	// mailed. It scans the stock rows, so every way stock rises counts: a
	// count, a restock, an import and a hold that runs out. $1 now, $2 token hash.
	sqlClaimBack = `WITH c AS (SELECT a.id FROM stock_alerts a
  JOIN stock s ON s.product_id = a.product_id AND s.variant_key = a.variant_key
  WHERE a.consent_at IS NOT NULL AND a.sent_at IS NULL AND a.unsubscribed_at IS NULL AND (NOT s.tracked OR s.on_hand - s.reserved > 0)
  ORDER BY a.consent_at, a.id LIMIT 1 FOR UPDATE OF a SKIP LOCKED),
u AS (UPDATE stock_alerts a SET sent_at = $1::timestamptz, token_hash = $2 FROM c WHERE a.id = c.id
  RETURNING a.id, a.product_id, a.variant_key, a.email)
SELECT coalesce((SELECT to_jsonb(u) FROM u), 'null'::jsonb)`

	// sqlUnclaimBack undoes a claim the host did not take. $1 alert id.
	sqlUnclaimBack = `UPDATE stock_alerts SET sent_at = NULL, token_hash = NULL WHERE id = $1`

	// sqlDeleteAlert drops an alert whose product is gone. $1 alert id.
	sqlDeleteAlert = `DELETE FROM stock_alerts WHERE id = $1`
)

// claimedAlert is what the claim statements answer.
type claimedAlert struct {
	ID         int64  `json:"id"`
	ProductID  string `json:"product_id"`
	VariantKey string `json:"variant_key"`
	Email      string `json:"email"`
}

// confirmDoc is the confirm mail: what the address asked for and the link that
// confirms it. It has no unsubscribe link: nothing more is sent without the
// confirmation. It makes no host call.
func confirmDoc(f flow, item, confirmURL string) mailDoc {
	d := mailDoc{Subject: "Please confirm your back in stock email"}
	d.Lead = []string{"Someone asked " + shopLabel(f) + " to email this address once when " + item + " is back in stock."}
	d.After = []string{"If that was you, open the link and confirm. If not, ignore this email: nothing more will be sent."}
	d.Links = [][2]string{{"Confirm", confirmURL}}
	return d
}

// alertItem names what an alert is for: the product, and its variant when it has one.
func alertItem(pr product, key string) string {
	name := plainText(pr.Name, false)
	if v, bad := resolveVariant(pr, key); bad == "" && key != "" {
		if l := plainText(v.Label, false); l != "" {
			name += " (" + l + ")"
		}
	}
	return name
}

// sendConfirms mails the pending confirms, newest first, within the hour's
// confirm budget. It follows the rules of sendReminders.
func sendConfirms(f flow, b *recoveryBudget, over func() bool) {
	origin := ""
	for b.Mails > 0 && b.Confirms > 0 && !over() {
		token, err := newToken()
		if err != nil {
			return
		}
		var a *claimedAlert
		if err := dbJSON(sqlClaimConfirm, &a, stamp(now()), tokenHash(token)); err != nil {
			logLine("cart alert claim failed: " + hostCode(err))
			return
		}
		if a == nil {
			return
		}
		if origin == "" {
			origin = siteOrigin()
		}
		if origin == "" {
			_ = dbExec(sqlUnclaimConfirm, a.ID)
			return
		}
		pr, code := getProduct(a.ProductID, f.Currency)
		switch code {
		case "":
		case "gone":
			_ = dbExec(sqlDeleteAlert, a.ID)
			continue
		default:
			_ = dbExec(sqlUnclaimConfirm, a.ID)
			return
		}
		if !validEmail(a.Email) {
			continue
		}
		d := confirmDoc(f, alertItem(pr, a.VariantKey), origin+pathAlert+"?t="+token)
		d.To = a.Email
		t, err := loadMailText(mailStockAlertConfirm)
		if err == nil {
			d = t.apply(d, mailVars{Shop: shopLabel(f)})
			var m outMail
			var ok bool
			if m, ok, err = d.out(); err == nil && ok {
				err = sendMail(m)
			}
		}
		switch {
		case err == nil:
			b.Mails--
			b.Confirms--
		case stopsRecovery(err):
			_ = dbExec(sqlUnclaimConfirm, a.ID)
			return
		default:
			logLine("cart alert confirm mail failed: " + hostCode(err))
		}
	}
}

// backDoc is the back in stock mail: the item, the link to its page and the
// unsubscribe link. It makes no host call.
func backDoc(f flow, item, productURL, unsubURL string) mailDoc {
	d := mailDoc{Subject: item + " is back in stock"}
	d.Lead = []string{item + " is back in stock at " + shopLabel(f) + ". This is the one email you asked for."}
	d.After = []string{"Stock is limited and may sell out again."}
	d.Links = [][2]string{{"See it in the shop", productURL}, {"Stop these emails", unsubURL}}
	return d
}

// sendBack mails the confirmed alerts whose variant has stock again, oldest
// confirmation first, within the hour's budget. It follows the rules of
// sendReminders; an alert of a product that is gone or no longer published is
// deleted, unsent.
func sendBack(f flow, b *recoveryBudget, over func() bool) {
	origin := ""
	for b.Mails > 0 && !over() {
		token, err := newToken()
		if err != nil {
			return
		}
		var a *claimedAlert
		if err := dbJSON(sqlClaimBack, &a, stamp(now()), tokenHash(token)); err != nil {
			logLine("cart alert claim failed: " + hostCode(err))
			return
		}
		if a == nil {
			return
		}
		if origin == "" {
			origin = siteOrigin()
		}
		if origin == "" {
			_ = dbExec(sqlUnclaimBack, a.ID)
			return
		}
		pr, code := getProduct(a.ProductID, f.Currency)
		switch code {
		case "":
		case "gone":
			_ = dbExec(sqlDeleteAlert, a.ID)
			continue
		default:
			_ = dbExec(sqlUnclaimBack, a.ID)
			return
		}
		if !validEmail(a.Email) {
			continue
		}
		d := backDoc(f, alertItem(pr, a.VariantKey), origin+pr.Path, origin+pathUnsubscribe+"?t="+token)
		d.To = a.Email
		t, err := loadMailText(mailStockAlertBack)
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
		case stopsRecovery(err):
			_ = dbExec(sqlUnclaimBack, a.ID)
			return
		default:
			logLine("cart back in stock mail failed: " + hostCode(err))
		}
	}
}
