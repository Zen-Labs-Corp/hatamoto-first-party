package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	evPurchase       = "cart.purchase"
	purchaseIDPrefix = "order:"    // queue and log submission_id of a purchase; form ids are UUIDs
	purchaseKVPrefix = "purchase:" // kv key of the value and currency of one order
	purchaseKVTTL    = 48 * 3600   // longer than the 24 h queue age
	purchaseForm     = "cart"      // form_slug of purchase rows
	maxOrderRef      = 64

	tiktokPurchaseEvent = "CompletePayment"
)

// purchasePayload is the part of the cart.purchase payload this plugin reads.
type purchasePayload struct {
	OrderRef string `json:"order_ref"`
	Currency string `json:"currency"`
	Total    *int64 `json:"total"`
	Email    string `json:"email"`

	NewsletterConsent bool `json:"newsletter_consent"` // the cart checkout tick; without it nothing is sent
}

// purchaseInfo is what the send step needs and the queue has no column for.
type purchaseInfo struct {
	OrderRef string `json:"order_ref"`
	Value    string `json:"value"` // major units as decimal text, e.g. "32.95"
	Currency string `json:"currency"`
}

// parsePurchase reads a payload. ok is false for one no retry can fix.
func parsePurchase(raw []byte) (p purchasePayload, ok bool) {
	if json.Unmarshal(raw, &p) != nil {
		return p, false
	}
	if p.OrderRef == "" || len(p.OrderRef) > maxOrderRef || strings.IndexFunc(p.OrderRef, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return p, false
	}
	if !currencyRe.MatchString(p.Currency) || p.Total == nil || *p.Total < 0 {
		return p, false
	}
	return p, true
}

// zeroDecimal and threeDecimal are the currencies whose minor unit is not a
// hundredth (the same table the cart uses).
var (
	zeroDecimal = map[string]bool{
		"BIF": true, "CLP": true, "DJF": true, "GNF": true, "JPY": true, "KMF": true, "KRW": true, "MGA": true,
		"PYG": true, "RWF": true, "UGX": true, "VND": true, "VUV": true, "XAF": true, "XOF": true, "XPF": true,
	}
	threeDecimal = map[string]bool{"BHD": true, "JOD": true, "KWD": true, "OMR": true, "TND": true}
)

func currencyExp(cur string) int {
	switch {
	case zeroDecimal[cur]:
		return 0
	case threeDecimal[cur]:
		return 3
	}
	return 2
}

// majorUnits formats an amount in minor units as decimal text, with integer
// math only: 3295 GBP is "32.95", 3295 JPY "3295", 3295 KWD "3.295".
func majorUnits(minor int64, cur string) string {
	exp := currencyExp(cur)
	s := strconv.FormatInt(minor, 10)
	if exp == 0 {
		return s
	}
	for len(s) <= exp {
		s = "0" + s
	}
	return s[:len(s)-exp] + "." + s[len(s)-exp:]
}

// eventTime is the delivery's emission time, or now when it is unreadable.
func eventTime(emittedAt string) time.Time {
	if t, err := time.Parse(time.RFC3339, emittedAt); err == nil {
		return t.UTC()
	}
	return now()
}

// onPurchase queues one purchase conversion per active platform, only when the
// buyer ticked the consent box at checkout. A payload no
// retry can fix is acknowledged; a settings, kv or db error is returned so the
// host redelivers. A platform failure is never returned: the cron path owns it.
func onPurchase(d sdk.EventDelivery) (err error) {
	defer func() {
		if recover() != nil {
			logf("error", "ads-conversions: purchase stopped by an internal error")
			err = nil
		}
	}()
	s, err := loadSettings()
	if err != nil {
		return err
	}
	if !s.SendPurchases {
		return nil
	}
	p, ok := parsePurchase([]byte(d.Payload))
	if !ok {
		logf("warn", "ads-conversions: ignored a purchase event it cannot read")
		return nil
	}
	if !p.NewsletterConsent {
		return nil
	}
	active := activePlatforms(s)
	if len(active) == 0 {
		return nil
	}
	info := purchaseInfo{OrderRef: p.OrderRef, Value: majorUnits(*p.Total, p.Currency), Currency: p.Currency}
	if err := kvSet(purchaseKVPrefix+p.OrderRef, info, purchaseKVTTL); err != nil {
		return err
	}
	id := buildIdentity(map[string]any{"email": p.Email}, "email", "", "")
	for _, pl := range active {
		if _, err := enqueuePurchase(job{
			SubmissionID: purchaseIDPrefix + p.OrderRef, Form: purchaseForm, Platform: pl,
			EmHash: id.Em, EmGoogleHash: id.EmGoogle, SubmittedAt: eventTime(d.EmittedAt),
		}); err != nil {
			return err
		}
	}
	return nil
}

// enqueuePurchase is enqueue plus a guard on final log rows, so a redelivery
// after the row settled (and left the queue) queues nothing.
func enqueuePurchase(j job) (fresh bool, err error) {
	t := now()
	n, err := dbExecRows(`INSERT INTO queue (submission_id, form_slug, platform, em_hash, em_google_hash, submitted_at, next_attempt_at, created_at)
SELECT $1::text, $2::text, $3::text, $4::text, $5::text, $6::timestamptz, $7::timestamptz, $7::timestamptz
WHERE NOT EXISTS (SELECT 1 FROM log WHERE submission_id = $1::text AND platform = $3::text AND status IN ('sent','failed','skipped'))
ON CONFLICT (submission_id, platform) DO NOTHING`,
		j.SubmissionID, j.Form, j.Platform, nullable(j.EmHash), nullable(j.EmGoogleHash), ts(j.SubmittedAt), ts(t))
	return n > 0, err
}

func isPurchase(j job) bool { return strings.HasPrefix(j.SubmissionID, purchaseIDPrefix) }

// loadPurchase fills j.Purchase from kv. ok is false when the row was settled
// (its data is gone) or released (kv failed), so the caller stops.
func loadPurchase(j *job) (ok bool) {
	var info purchaseInfo
	found, err := kvGet(purchaseKVPrefix+strings.TrimPrefix(j.SubmissionID, purchaseIDPrefix), &info)
	if err != nil {
		logf("warn", "ads-conversions: could not read the purchase data")
		release(*j)
		return false
	}
	if !found {
		settleFailed(*j, "purchase_data", "", "")
		return false
	}
	j.Purchase = &info
	return true
}
