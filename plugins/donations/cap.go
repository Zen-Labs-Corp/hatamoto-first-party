package main

import (
	"encoding/json"
	"strconv"

	"hatamoto.dev/sdk"
)

const capTTLSeconds = 120

// sessionCapReached counts one new Checkout session in this UTC minute and
// reports whether the site-wide cap was already reached. The counter is a
// soft cap: kv has no atomic increment, so concurrent posts can overshoot by
// a few. On a kv error it returns (false, err) and the caller fails open, so
// a kv outage never loses a gift.
func sessionCapReached(limit int) (bool, error) {
	return counterReached("cap:"+strconv.FormatInt(now().UTC().Unix()/60, 10), limit, capTTLSeconds)
}

// counterReached counts one use of the kv counter key and reports whether
// limit uses were already made. The counter expires after ttl seconds.
func counterReached(key string, limit, ttl int) (bool, error) {
	var got struct {
		Found bool            `json:"found"`
		Value json.RawMessage `json:"value"`
	}
	if err := callHost(sdk.FnKVGet, map[string]any{"key": key}, &got); err != nil {
		return false, err
	}
	n := 0
	if got.Found {
		var s string
		if json.Unmarshal(got.Value, &s) == nil {
			n, _ = strconv.Atoi(s)
		}
	}
	if n >= limit {
		return true, nil
	}
	err := callHost(sdk.FnKVSet, map[string]any{"key": key, "value": strconv.Itoa(n + 1), "ttl_seconds": ttl}, nil)
	return false, err
}

const (
	ipCapLimit = 5   // new Checkout sessions per address per window (contract 1.7)
	ipCapTTL   = 600 // seconds, the window
)

// ipCapReached counts one use for the visitor behind addrKey in this
// 10-minute window and reports whether limit uses were already made. The key is
// the host's pseudonymous address key (the plugin never sees the address). An
// empty key, which is what a host without the client.key grant sends, is not
// capped: only the site-wide counter applies then.
func ipCapReached(prefix, addrKey string, limit int) (bool, error) {
	if addrKey == "" {
		return false, nil
	}
	window := strconv.FormatInt(now().UTC().Unix()/ipCapTTL, 10)
	return counterReached(prefix+":"+sha256Hex(addrKey)+":"+window, limit, ipCapTTL)
}
