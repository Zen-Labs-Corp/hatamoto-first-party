package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

// Hourly counters keep the order lookup and the test send from being used as a
// mail cannon. One statement counts and returns the new count, so two requests
// never read the same number.
const sqlHitLimit = `WITH u AS (INSERT INTO mail_limits (scope, hour, n) VALUES ($1::text, $2::timestamptz, 1)
  ON CONFLICT (scope, hour) DO UPDATE SET n = mail_limits.n + 1 RETURNING n) SELECT to_jsonb(n) FROM u`

const sqlPruneLimits = `DELETE FROM mail_limits WHERE hour < $1::timestamptz`

// sqlLookupOrders lists the paid orders of one address, newest first.
const sqlLookupOrders = `SELECT COALESCE(jsonb_agg(jsonb_build_object('number', number, 'token', token, 'created_at', created_at) ORDER BY created_at DESC), '[]'::jsonb)
  FROM (SELECT number, token, created_at FROM orders WHERE lower(email) = lower($1::text) AND anonymised_at IS NULL AND number > 0
    AND created_at >= $2::timestamptz ORDER BY created_at DESC LIMIT $3::int) o`

type lookupOrder struct {
	Number    int64     `json:"number"`
	Token     string    `json:"token"`
	CreatedAt time.Time `json:"created_at"`
}

// emailScope is the counter scope of an address: a hash, never the address.
func emailScope(email string) string {
	s := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(s[:])
}

// hitLimit counts one use of scope in the current UTC hour and returns the count.
func hitLimit(scope string) (int, error) {
	var n int
	err := dbJSON(sqlHitLimit, &n, scope, stamp(now().UTC().Truncate(time.Hour)))
	return n, err
}

// lookupList is the newest orders of an address from the last lookupMonths.
func lookupList(email string) ([]lookupOrder, error) {
	var out []lookupOrder
	err := dbJSON(sqlLookupOrders, &out, email, stamp(now().AddDate(0, -lookupMonths, 0)), maxLookupOrders)
	return out, err
}

// pruneLimits deletes the counters of hours that are over.
func pruneLimits() error {
	return dbExec(sqlPruneLimits, stamp(now().Add(-2*time.Hour)))
}
