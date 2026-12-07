package main

import (
	"hatamoto.dev/sdk"
)

// signInsPerHour is how many sign-in or signup mails one address may ask for
// in one UTC hour.
const signInsPerHour = 5

// rateAllow counts one request for an address in the current UTC hour and
// reports whether it is within the limit. The counter lives in kv under a hash
// of the address. A kv error allows the request: the host's own route limits
// still apply, and the visible answer never changes either way.
func rateAllow(email string) bool {
	key := "rl:" + hashToken(email)[:32] + ":" + now().UTC().Format("2006010215")
	var res struct {
		Found bool `json:"found"`
		Value int  `json:"value"`
	}
	if err := callHost(sdk.FnKVGet, map[string]string{"key": key}, &res); err != nil {
		return true
	}
	if res.Found && res.Value >= signInsPerHour {
		return false
	}
	n := res.Value + 1
	if !res.Found {
		n = 1
	}
	_ = callHost(sdk.FnKVSet, map[string]any{"key": key, "value": n, "ttl_seconds": 3600}, nil)
	return true
}

// newMailsPerHour is the site-wide budget of mails per UTC hour to addresses
// that are not active members yet (new signups and pending resends). It is a
// third of the host's default of 360 mail recipients per hour for a plugin, so
// anonymous signups cannot use up the quota the sign-in links of members need.
const newMailsPerHour = 120

// newMailAllow counts one mail to a not-yet-active address in the current UTC
// hour and reports whether the site-wide budget still has room. It fails
// closed: when kv does not answer, nothing is sent to a stranger.
func newMailAllow() bool {
	key := "rl:new:" + now().UTC().Format("2006010215")
	var res struct {
		Found bool `json:"found"`
		Value int  `json:"value"`
	}
	if err := callHost(sdk.FnKVGet, map[string]string{"key": key}, &res); err != nil {
		logWarn("signup: budget " + hostCode(err))
		return false
	}
	if res.Found && res.Value >= newMailsPerHour {
		logWarn("signup: new-address mail budget spent")
		return false
	}
	n := 1
	if res.Found {
		n = res.Value + 1
	}
	if err := callHost(sdk.FnKVSet, map[string]any{"key": key, "value": n, "ttl_seconds": 3600}, nil); err != nil {
		logWarn("signup: budget " + hostCode(err))
		return false
	}
	return true
}
