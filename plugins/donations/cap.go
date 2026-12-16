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
	key := "cap:" + strconv.FormatInt(now().UTC().Unix()/60, 10)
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
	err := callHost(sdk.FnKVSet, map[string]any{"key": key, "value": strconv.Itoa(n + 1), "ttl_seconds": capTTLSeconds}, nil)
	return false, err
}
