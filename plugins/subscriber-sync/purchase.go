package main

import (
	"encoding/json"
	"strings"
	"unicode"

	"hatamoto.dev/sdk"
)

const (
	evPurchase       = "cart.purchase"
	purchaseIDPrefix = "order:"
)

// purchasePayload is the part of the cart.purchase payload this plugin reads.
type purchasePayload struct {
	OrderRef          string `json:"order_ref"`
	Email             string `json:"email"`
	NewsletterConsent bool   `json:"newsletter_consent"`
}

// parsePurchase decodes the payload and checks the order reference, which
// becomes the queue and log key.
func parsePurchase(raw []byte) (purchasePayload, bool) {
	var p purchasePayload
	if json.Unmarshal(raw, &p) != nil {
		return purchasePayload{}, false
	}
	if p.OrderRef == "" || len(p.OrderRef) > 64 || strings.ContainsFunc(p.OrderRef, unicode.IsControl) {
		return purchasePayload{}, false
	}
	return p, true
}

// purchaseSettled reports whether the order already has a final log row.
func purchaseSettled(key string) (bool, error) {
	var done bool
	err := dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM log WHERE form_slug = $1 AND status IN ('sent','updated','failed','expired')))`, &done, key)
	return done, err
}

// onPurchase adds a buyer who ticked the newsletter box to the list. Only a
// database error is returned (the host redelivers); provider failures go to
// the retry cron like form submissions.
func onPurchase(d sdk.EventDelivery) (err error) {
	defer func() {
		if recover() != nil {
			logf("error", "subscriber-sync: purchase stopped by an internal error")
			err = nil
		}
	}()
	c, err := loadCfg()
	if err != nil {
		return err
	}
	if !c.SendPurchases {
		return nil
	}
	p, ok := parsePurchase([]byte(d.Payload))
	if !ok {
		logf("warn", "subscriber-sync: ignored a purchase event it cannot read")
		return nil
	}
	if !p.NewsletterConsent {
		return nil
	}
	key := purchaseIDPrefix + p.OrderRef
	if !c.configured() {
		record(key, "skipped", "not configured", 0)
		return nil
	}
	email := strings.TrimSpace(p.Email)
	if !validEmail(email) {
		record(key, "skipped", "no email", 0)
		return nil
	}
	done, err := purchaseSettled(key)
	if err != nil {
		return err
	}
	if done {
		return nil
	}
	j := job{SubmissionID: key, FormSlug: key, Email: email}
	fresh, err := enqueue(j)
	if err != nil {
		return err
	}
	if !fresh {
		return nil
	}
	deliverInline(c, j)
	return nil
}
