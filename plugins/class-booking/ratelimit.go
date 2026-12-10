package main

import (
	"errors"
	"time"
)

// overallSigninCap is how many sign-in mails the whole site sends in one UTC
// hour, so anonymous requests cannot use up the mail quota.
const overallSigninCap = 100

// overallKey is the counter of the whole site.
const overallKey = "all"

var errSigninCap = errors.New("overall sign-in cap reached")

// counterSQL adds one to the counter of a key in one hour and returns the new
// count. One upsert, so concurrent requests never lose an increment.
const counterSQL = `WITH c AS (INSERT INTO cb_rate_counters AS r (key, window_start, n) VALUES ($1::text, $2::timestamptz, 1) ` +
	`ON CONFLICT ON CONSTRAINT cb_rate_counters_pkey DO UPDATE SET n = r.n + 1 RETURNING r.n) SELECT to_jsonb(n) FROM c`

const counterReadSQL = `SELECT to_jsonb(COALESCE((SELECT n FROM cb_rate_counters WHERE key = $1::text AND window_start = $2::timestamptz), 0))`

// rateWindow is the start of the current UTC hour.
func rateWindow() time.Time { return now().UTC().Truncate(time.Hour) }

// addressKey is a keyed hash of the address for one hour: the table never
// holds the address, and the same address has an unrelated key in the next
// hour.
func addressKey(key []byte, email string, w time.Time) string {
	return "a:" + mac(key, "rate "+w.Format(time.RFC3339)+" "+email)[:32]
}

func counterBump(key string, w time.Time) (int, error) {
	var n int
	err := dbJSON(counterSQL, &n, key, w.Format(time.RFC3339))
	return n, err
}

// signinAllowed counts one sign-in mail for an address in the current UTC hour
// and reports whether it is within perHour for the address and within the
// overall cap. It fails closed: when a counter does not answer, nothing is
// sent. The visible answer never depends on it. Reaching the overall cap is
// logged once per hour.
func signinAllowed(email string, perHour int) bool {
	key, err := signingKey()
	if err != nil {
		logStep("signin key", err)
		return false
	}
	w := rateWindow()
	n, err := counterBump(addressKey(key, email, w), w)
	if err != nil {
		logStep("signin counter", err)
		return false
	}
	if n > perHour {
		return false
	}
	all, err := counterBump(overallKey, w)
	if err != nil {
		logStep("signin counter", err)
		return false
	}
	if all == overallSigninCap+1 {
		logStep("signin cap", errSigninCap)
	}
	return all <= overallSigninCap
}

// signinPaused reports that the overall cap of this hour is used up. An error
// reads as not paused.
func signinPaused() bool {
	var n int
	if err := dbJSON(counterReadSQL, &n, overallKey, rateWindow().Format(time.RFC3339)); err != nil {
		return false
	}
	return n >= overallSigninCap
}
