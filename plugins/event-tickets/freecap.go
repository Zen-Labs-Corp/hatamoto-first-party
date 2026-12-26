package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// Free bookings need no payment, so they are capped per visitor: a connection,
// a network and a form token may each book only so many times in a window.
// A refused booking does not count.
const (
	freeWindow      = time.Hour
	freePerAddr     = 20
	freePerNet      = 60
	freePerToken    = 4
	freeCapText     = "Too many bookings from your connection. Try again later."
	freeCapErrorKey = "free_cap"
)

// freeLimit is one counter: the key kind, its hash and the most bookings per window.
type freeLimit struct {
	kind, hash string
	most       int
}

// freeLimits is the counters of a free booking: the form token always, the
// connection and the network when the host gave their keys.
func freeLimits(g guardedPost, token string) []freeLimit {
	out := []freeLimit{{"token", codeMAC(g.Key, "free-token", token), freePerToken}}
	if g.Addr != "" {
		out = append(out, freeLimit{"addr", codeMAC(g.Key, "free-addr", g.Addr), freePerAddr})
	}
	if g.Net != "" {
		out = append(out, freeLimit{"net", codeMAC(g.Key, "free-net", g.Net), freePerNet})
	}
	return out
}

// countFree adds one booking to every counter unless one is full. In a new
// window the counter starts again at 1. The conflict update takes the row lock,
// so parallel bookings of one key run one after the other.
const countFreeSQL = `INSERT INTO free_clients AS c (kind, key_hash, n, window_start) VALUES ($1::text, $2::text, 1, now())
ON CONFLICT (kind, key_hash) DO UPDATE SET
  n = CASE WHEN c.window_start <= now() - make_interval(secs => $3::int) THEN 1 ELSE c.n + 1 END,
  window_start = CASE WHEN c.window_start <= now() - make_interval(secs => $3::int) THEN now() ELSE c.window_start END
WHERE c.window_start <= now() - make_interval(secs => $3::int) OR c.n < $4::int`

const uncountFreeSQL = `UPDATE free_clients SET n = greatest(n - 1, 0) WHERE kind = $1::text AND key_hash = $2::text`

// claimFree counts one free booking. ok is false when a counter is full; the
// counters already raised are given back.
func claimFree(limits []freeLimit) (ok bool, err error) {
	secs := int(freeWindow / time.Second)
	for i, l := range limits {
		n, err := dbExecN(countFreeSQL, l.kind, l.hash, secs, l.most)
		if err != nil || n == 0 {
			unclaimFree(limits[:i])
			return false, err
		}
	}
	return true, nil
}

func unclaimFree(limits []freeLimit) {
	for _, l := range limits {
		_ = dbExec(uncountFreeSQL, l.kind, l.hash)
	}
}

// freeCapped is the 429 for a visitor over the free booking cap.
func freeCapped() sdk.HTTPResponse {
	return jsonReply(http.StatusTooManyRequests, map[string]any{"ok": false, "error": freeCapErrorKey, "message": freeCapText})
}

// dropOldFree deletes up to a batch of the counters whose window is over.
func dropOldFree() {
	_ = dbExec(`DELETE FROM free_clients WHERE (kind, key_hash) IN (SELECT kind, key_hash FROM free_clients
    WHERE window_start < now() - make_interval(secs => $1::int) LIMIT $2)`, int(freeWindow/time.Second), retainBatch)
}

// withFreeCap runs book (the part of a free booking that takes places) behind
// the counters. A booking that did not succeed gives its count back.
func withFreeCap(g guardedPost, token string, book func() sdk.HTTPResponse) sdk.HTTPResponse {
	limits := freeLimits(g, token)
	ok, err := claimFree(limits)
	if err != nil {
		return failReply(http.StatusServiceUnavailable, laterError)
	}
	if !ok {
		return freeCapped()
	}
	res := book()
	if res.Status != http.StatusOK {
		unclaimFree(limits)
	}
	return res
}
