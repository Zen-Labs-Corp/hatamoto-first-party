package main

import (
	"encoding/json"
	"net/url"
)

// stripeGet is the only Stripe entry point of the import. It has no method
// parameter, sends no body and no idempotency key, so it cannot change
// anything in the account. It does not use stripeCall because the import must
// tell a missing object (404, status returned with no error) from a refusal.
func stripeGet(s settings, path string, q url.Values, dl deadline, out any) (status int, err error) {
	key := s.stripeKey()
	if key == "" {
		return 0, errProviderRefused
	}
	u := stripeAPI + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	headers := map[string]string{"Authorization": "Bearer " + key, "Accept": "application/json"}
	st, raw, err := fetchJSON("GET", u, headers, "", dl)
	if err != nil {
		return st, err
	}
	switch {
	case st >= 500 || st == 429:
		return st, errProviderDown
	case st == 404:
		return st, nil
	case st < 200 || st > 299:
		return st, errProviderRefused
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		return st, errProviderBadAnswer
	}
	return st, nil
}
