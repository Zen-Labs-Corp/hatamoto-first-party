package main

import (
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

// Back in stock alerts (CONTRACT.md sections 24 and 25): a double opt-in. POST
// /alert stores one pending row, the mail cron sends the confirm mail, and only
// POST /alert/confirm sets consent_at.

const (
	maxAlertChoices = 100 // sold out variants listed in one buy box form

	// sqlAlertSignup stores one pending row. It stores nothing for a repeat
	// (one row per address, product and variant), for an address that has
	// unsubscribed from an alert, for an address that already has an unconfirmed
	// alert, or while maxAlertPending rows wait for their confirm mail. $1 product
	// id, $2 variant key, $3 email, $4 email hash, $5 now, $6 the pending limit.
	sqlAlertSignup = `INSERT INTO stock_alerts (product_id, variant_key, email, email_hash, created_at)
SELECT $1::text, $2::text, $3::text, $4::text, $5::timestamptz
WHERE (SELECT count(*) FROM stock_alerts WHERE confirm_sent_at IS NULL) < $6::int
  AND NOT EXISTS (SELECT 1 FROM stock_alerts u WHERE u.email_hash = $4::text AND u.unsubscribed_at IS NOT NULL)
  AND NOT EXISTS (SELECT 1 FROM stock_alerts p WHERE p.email_hash = $4::text AND p.consent_at IS NULL)
ON CONFLICT (email_hash, product_id, variant_key) DO NOTHING`

	// sqlAlertFull answers true while maxAlertPending rows wait for their confirm
	// mail. $1 the pending limit.
	sqlAlertFull = `SELECT to_jsonb((SELECT count(*) FROM stock_alerts WHERE confirm_sent_at IS NULL) >= $1::int)`
)

// soldOut reports a variant a buyer cannot add now: counted stock at zero and
// no back-order. A variant that sells without a limit is never sold out.
func soldOut(pr product, stock map[string]int, s settings, key string) bool {
	avail, tracked, _ := availableFor(pr, stock, key, s.NewStock)
	return tracked && avail <= 0
}

// alertContent is the "email me when it is back" form of the buy box: the sold
// out variants of the product, none when everything can be bought. One variant
// is a hidden field, several are a select labelled with the option label.
func alertContent(pr product, stock map[string]int, s settings) map[string]any {
	if len(pr.Variants) == 0 {
		if !soldOut(pr, stock, s, "") {
			return nil
		}
		return map[string]any{"variant": ""}
	}
	var out []map[string]any
	for _, v := range pr.Variants {
		if len(out) < maxAlertChoices && soldOut(pr, stock, s, v.Key) {
			out = append(out, map[string]any{"key": v.Key, "label": v.Label})
		}
	}
	switch len(out) {
	case 0:
		return nil
	case 1:
		return map[string]any{"variant": out[0]["key"]}
	}
	return map[string]any{"choices": out}
}

// alertSignup answers POST /alert. It stores a pending row only for a sold out
// variant, and gives the same 303 to the product page in every case, so the
// answer does not tell whether an address is already known. Only a malformed
// address is told so.
func alertSignup(form url.Values) sdk.HTTPResponse {
	s, err := readSettings()
	if err != nil {
		return refuse(pathShop, "error", 0)
	}
	pr, code := getProduct(form.Get(fieldEntry), s.Currency)
	if code != "" {
		return refuse(pathShop, "alertok", 0)
	}
	back := pr.Path
	email := strings.TrimSpace(form.Get(fieldEmail))
	if !validEmail(email) {
		return refuse(back, "email", 0)
	}
	key := form.Get(fieldVariant)
	if _, bad := resolveVariant(pr, key); bad != "" {
		return refuse(back, "alertok", 0)
	}
	stock, err := readStock(pr.ID)
	if err != nil {
		return refuse(back, "error", 0)
	}
	if soldOut(pr, stock, s, key) {
		var full bool
		if err := dbJSON(sqlAlertFull, &full, maxAlertPending); err != nil || full {
			return refuse(back, "error", 0)
		}
		if err := dbExec(sqlAlertSignup, pr.ID, key, email, emailHash(email), stamp(now()), maxAlertPending); err != nil {
			return refuse(back, "error", 0)
		}
	}
	return refuse(back, "alertok", 0)
}

// sqlConfirmAlert sets consent_at of the row that holds the token, once: the
// confirm mail went out, the row is not unsubscribed or sent, and it is not
// older than 7 days. It answers the product id, or null. $1 token hash, $2 now.
const sqlConfirmAlert = `WITH u AS (UPDATE stock_alerts SET consent_at = COALESCE(consent_at, $2::timestamptz)
  WHERE token_hash = $1 AND confirm_sent_at IS NOT NULL AND unsubscribed_at IS NULL AND sent_at IS NULL
    AND created_at > $2::timestamptz - interval '7 days'
  RETURNING product_id)
SELECT coalesce((SELECT to_jsonb(product_id) FROM u LIMIT 1), 'null'::jsonb)`

// alertConfirm answers POST /alert/confirm (field t, from the /alert page). A
// confirmed alert goes to its product page with the thanks; any other token goes
// to the shop with the neutral answer. A GET never confirms.
func alertConfirm(form url.Values) sdk.HTTPResponse {
	token := form.Get(qT)
	if !validToken(token) {
		return refuse(pathShop, "alertok", 0)
	}
	var product *string
	if err := dbJSON(sqlConfirmAlert, &product, tokenHash(token), stamp(now())); err != nil {
		logLine("cart alert confirm failed: " + hostCode(err))
		return refuse(pathShop, "error", 0)
	}
	if product == nil {
		return refuse(pathShop, "alertok", 0)
	}
	back := pathShop
	if s, err := readSettings(); err == nil {
		if pr, code := getProduct(*product, s.Currency); code == "" {
			back = pr.Path
		}
	}
	return refuse(back, "alertok", 1)
}

// alertPage is the page of the confirm mail's link: one button that posts the
// token to /alert/confirm. It never confirms.
func alertPage(p sdk.PageContext) sdk.PageContext {
	return noticePage(p, "Email me once when this is back in stock?", routeAlertConfirm, "Yes, email me")
}
