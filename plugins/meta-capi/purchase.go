package main

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	evPurchase        = "cart.purchase"
	purchaseIDPrefix  = "order:" // deliveries.submission_id of a purchase; form ids are UUIDs
	purchaseForm      = "cart"   // form_slug of purchase rows
	purchaseEventName = "Purchase"
	maxOrderRef       = 64
)

var currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)

// purchasePayload is the part of the cart.purchase payload this plugin reads.
type purchasePayload struct {
	OrderRef string `json:"order_ref"`
	Currency string `json:"currency"`
	Total    *int64 `json:"total"`
	Email    string `json:"email"`

	NewsletterConsent bool `json:"newsletter_consent"` // the cart checkout tick; without it nothing is sent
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
	return time.Now().UTC()
}

// buildPurchaseEvent is the Conversions API request body for one order. The
// event ID is the order reference, so a pixel Purchase with the same ID is
// deduplicated by Meta.
func buildPurchaseEvent(s settings, p purchasePayload, at time.Time, ud userData, testCode string) []byte {
	data := map[string]any{
		"event_name":    purchaseEventName,
		"event_time":    at.Unix(),
		"event_id":      p.OrderRef,
		"action_source": "website",
		"user_data":     ud,
		"custom_data": map[string]any{
			"value":    json.Number(majorUnits(*p.Total, p.Currency)),
			"currency": p.Currency,
		},
	}
	if s.SiteURL != "" {
		data["event_source_url"] = s.SiteURL + "/order"
	}
	body := map[string]any{
		"data":         []any{data},
		"access_token": s.AccessToken,
	}
	if testCode != "" {
		body["test_event_code"] = testCode
	}
	b, _ := json.Marshal(body)
	return b
}

// onPurchase sends one Purchase event per order, only when the buyer ticked the
// consent box at checkout. A payload no retry can fix is
// acknowledged; a settings or db error is returned so the host redelivers. A
// Meta failure is logged and never returned (a retry could send twice).
func onPurchase(d sdk.EventDelivery) (err error) {
	defer func() {
		if recover() != nil {
			logf("error", "meta-capi: purchase stopped by an internal error")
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
		logf("warn", "meta-capi: ignored a purchase event it cannot read")
		return nil
	}
	if !p.NewsletterConsent {
		return nil
	}
	key := purchaseIDPrefix + p.OrderRef
	skip := func(reason string) error {
		_, err := insertDelivery(key, purchaseForm, "skipped", reason, false)
		return err
	}
	if len(s.missing()) > 0 {
		return skip("not_configured")
	}
	ud := buildUserData(map[string]any{"email": p.Email}, "email", "", "")
	if !ud.hasContact() {
		return skip("no_contact")
	}
	// The row goes in first: it is the dedupe key (see deliver).
	inserted, err := insertDelivery(key, purchaseForm, "failed", "interrupted", false)
	if err != nil {
		return err
	}
	if !inserted {
		return nil
	}
	var o outcome
	if res, ferr := postJSON(s.endpoint(), buildPurchaseEvent(s, p, eventTime(d.EmittedAt), ud, s.TestEventCode)); ferr != nil {
		o = outcome{Status: "failed", Reason: "http_error", Message: hostReason(ferr), Err: cut(ferr.Error(), maxHostErr)}
	} else {
		o = parseMeta(res)
	}
	logFailure(o)
	if err := finishDelivery(key, o); err != nil {
		logf("error", "meta-capi: delivery log update failed: %s", cut(err.Error(), maxHostErr))
	}
	return nil
}
