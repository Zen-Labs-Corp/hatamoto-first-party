package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"hatamoto.dev/sdk"
)

// signInsPerHour is how many sign-in or signup mails one address may ask for
// in one UTC hour.
const signInsPerHour = 5

// Both counters live in the rate_counters table, one row per key and UTC hour.
// One upsert adds one and returns the new count, so concurrent requests never
// lose an increment and an attacker cannot fill the store: the table holds at
// most one row per address asked for in the hour, and prune drops past hours.
// A failed upsert refuses the request; the visible answer never changes.
const sqlCounterBump = `WITH c AS (INSERT INTO rate_counters AS r (key, window_start, n) VALUES ($1, $2::timestamptz, 1) ` +
	`ON CONFLICT (key, window_start) DO UPDATE SET n = r.n + 1 RETURNING r.n) SELECT to_jsonb(n) FROM c`

// sqlPruneCounters deletes the counters of past hours.
const sqlPruneCounters = `DELETE FROM rate_counters WHERE (key, window_start) IN ` +
	`(SELECT key, window_start FROM rate_counters WHERE window_start < $1::timestamptz LIMIT $2::int)`

// windowStart is the start of the current UTC hour.
func windowStart() time.Time { return now().UTC().Truncate(time.Hour) }

// counterBump adds one to the counter of key in the current hour and returns
// the new count.
func counterBump(key string) (int, error) {
	var n int
	err := dbJSON(sqlCounterBump, &n, key, timeArg(windowStart()))
	return n, err
}

// addressKey is a keyed hash of the address for one hour: the table never
// holds the address, and the same address has an unrelated key in the next
// hour.
func addressKey(email string, window time.Time) string {
	mac := hmac.New(sha256.New, []byte("members rate "+timeArg(window)))
	mac.Write([]byte(email))
	return "a:" + hex.EncodeToString(mac.Sum(nil))[:32]
}

// rateAllow counts one request for an address in the current UTC hour and
// reports whether it is within the limit. It fails closed: when the counter
// does not answer, nothing is sent.
func rateAllow(email string) bool {
	n, err := counterBump(addressKey(email, windowStart()))
	if err != nil {
		logWarn("signin: counter " + hostCode(err))
		return false
	}
	return n <= signInsPerHour
}

// defaultNewMailsPerHour is the budget when the host does not tell the mail
// quota: a third of the default of 360 mail recipients per hour.
const defaultNewMailsPerHour = 120

// newMailBudget is the site-wide budget of mails per UTC hour to addresses that
// are not active members yet (new signups and pending resends): a third of the
// plugin's mail quota, at least 1, so anonymous signups cannot use up the quota
// the sign-in links of members need.
func newMailBudget() int {
	var res sdk.PermissionsResult
	if err := callHost("permissions", map[string]any{}, &res); err != nil || res.Mail == nil || res.Mail.RecipientsPerHour < 1 {
		return defaultNewMailsPerHour
	}
	return max(1, res.Mail.RecipientsPerHour/3)
}

// newMailAllow counts one mail to a not-yet-active address in the current UTC
// hour and reports whether the site-wide budget still has room. It fails
// closed: when the counter does not answer, nothing is sent to a stranger.
func newMailAllow() bool {
	n, err := counterBump("new")
	if err != nil {
		logWarn("signup: budget " + hostCode(err))
		return false
	}
	budget := newMailBudget()
	if n > budget {
		if n == budget+1 {
			// Once per hour, so a flood does not fill the log.
			logWarn("signup: new-address mail budget spent")
		}
		return false
	}
	return true
}
