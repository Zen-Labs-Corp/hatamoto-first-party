package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// evReviewRequested is the cart event sent with one review request mail.
const evReviewRequested = "cart.review_requested"

// maxReviewItems caps the items used from one event.
const maxReviewItems = 300

var tokenHashRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// reviewRequested is the part of the event payload ratings reads. Anything
// else in it (the order reference included) is ignored and never stored.
type reviewRequested struct {
	EventKey  string `json:"event_key"`
	ExpiresAt string `json:"expires_at"`
	Items     []struct {
		ProductID string `json:"product_id"`
		TokenHash string `json:"token_hash"`
	} `json:"items"`
}

// sqlReviewTokens records the event key and its token hashes in one statement.
// A key seen before (also after its tokens were used) or an expiry in the past
// inserts nothing. Times are compared by the database, never the guest clock.
const sqlReviewTokens = `WITH k AS (
  INSERT INTO review_events (event_key, expires_at)
  SELECT $1, LEAST($2::timestamptz, now() + interval '366 days') WHERE $2::timestamptz > now()
  ON CONFLICT (event_key) DO NOTHING RETURNING expires_at)
INSERT INTO purchase_tokens (token_hash, product_id, expires_at)
SELECT x->>'token_hash', (x->>'product_id')::uuid, k.expires_at
FROM k, jsonb_array_elements($3::jsonb) x
ON CONFLICT (token_hash) DO NOTHING`

// onReviewRequested stores the token hashes of one review request mail. A
// payload no retry can fix is acknowledged; a database error is returned so
// the host redelivers.
func onReviewRequested(d sdk.EventDelivery) error {
	var ev reviewRequested
	if json.Unmarshal([]byte(d.Payload), &ev) != nil {
		return nil
	}
	if ev.EventKey == "" || len(ev.EventKey) > 120 || strings.ContainsRune(ev.EventKey, 0) {
		return nil
	}
	exp, err := time.Parse(time.RFC3339, ev.ExpiresAt)
	if err != nil {
		return nil
	}
	items := []map[string]string{}
	for _, it := range ev.Items {
		id := strings.ToLower(it.ProductID)
		if len(items) < maxReviewItems && isUUID(id) && tokenHashRe.MatchString(it.TokenHash) {
			items = append(items, map[string]string{"product_id": id, "token_hash": it.TokenHash})
		}
	}
	if len(items) == 0 {
		return nil
	}
	sweepExpired()
	doc, err := json.Marshal(items)
	if err != nil {
		return nil
	}
	return dbExec(sqlReviewTokens, ev.EventKey, exp.UTC().Format(time.RFC3339), string(doc))
}
