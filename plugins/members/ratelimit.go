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

// clientKey is the counter key of a visitor address key for one hour: a keyed
// hash, so the table holds neither the host's key nor an address.
func clientKey(addrKey string, window time.Time) string {
	mac := hmac.New(sha256.New, []byte("members client "+timeArg(window)))
	mac.Write([]byte(addrKey))
	return "c:" + hex.EncodeToString(mac.Sum(nil))[:32]
}

// netKey is the counter key of a visitor network key (the /64 of an IPv6
// address) for one hour, built like clientKey with its own prefix.
func netKey(key string, window time.Time) string {
	mac := hmac.New(sha256.New, []byte("members net "+timeArg(window)))
	mac.Write([]byte(key))
	return "n:" + hex.EncodeToString(mac.Sum(nil))[:32]
}

// netLimitFactor is how many times the per-address limit a whole network may use.
const netLimitFactor = 4

// clientAllow counts one sign-in, sign-up or enrol request for the visitor's
// address in the current UTC hour and reports whether it is within the limit
// (the signin_per_address_hour setting). The host gives the key to a plugin
// with the client.key permission, from core 1.5.11; with no key (an older host,
// or no address) or with the setting at 0 there is no per-address limit and the
// per-email and site-wide limits still apply. Callers answer a refusal like
// success, so the limit says nothing about any account. It fails closed when the
// counter does not answer, like rateAllow. An IPv6 client can change its address
// inside its /64 at no cost, so the host's network key (NetKey) is counted too,
// at four times the limit; with no NetKey only the address is counted.
func clientAllow(r sdk.HTTPRequest) bool {
	if r.AddrKey == "" {
		return true
	}
	st, err := loadSettings()
	if err != nil {
		logWarn("signin: settings " + hostCode(err))
		return false
	}
	limit := st.signinPerAddress()
	if limit == 0 {
		return true
	}
	n, err := counterBump(clientKey(r.AddrKey, windowStart()))
	if err != nil {
		logWarn("signin: client counter " + hostCode(err))
		return false
	}
	if n > limit {
		return false
	}
	if r.NetKey == "" {
		return true
	}
	n, err = counterBump(netKey(r.NetKey, windowStart()))
	if err != nil {
		logWarn("signin: net counter " + hostCode(err))
		return false
	}
	return n <= limit*netLimitFactor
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
