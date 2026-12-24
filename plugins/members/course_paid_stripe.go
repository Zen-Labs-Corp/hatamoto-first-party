package main

import (
	"net/http"
	"net/url"
)

// stripeStatus is stripeCall without decoding: the HTTP status of one call,
// for scope probes. It sends the same headers as stripeCall and never keeps
// the answer.
func stripeStatus(s settings, method, path string, form url.Values, dl deadline) (int, error) {
	key := s.stripeKey()
	if key == "" {
		return 0, errProviderRefused
	}
	headers := map[string]string{"Authorization": "Bearer " + key, "Accept": "application/json"}
	body := ""
	if form != nil {
		headers["Content-Type"] = "application/x-www-form-urlencoded"
		body = form.Encode()
	}
	status, _, err := fetchJSON(method, stripeAPI+path, headers, body, dl)
	return status, err
}

// courseScopes probes the write scopes course sales need and names the ones
// the key lacks. The probes are requests Stripe refuses for bad input, so
// nothing is ever created: a key without the scope answers 401 or 403, one
// with it 400 or 404. Any other answer proves nothing and lists nothing.
func courseScopes(s settings, dl deadline) []string {
	probes := []struct {
		name, path string
		form       url.Values
	}{
		{"Checkout Sessions (write)", "/v1/checkout/sessions", url.Values{}},
		{"Refunds (write)", "/v1/refunds", url.Values{"payment_intent": {"pi_scope_probe"}}},
	}
	var missing []string
	for _, p := range probes {
		status, err := stripeStatus(s, "POST", p.path, p.form, dl)
		switch {
		case err != nil:
			logWarn("admin: scope probe " + syncReason(err))
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			missing = append(missing, p.name)
		case status != http.StatusBadRequest && status != http.StatusNotFound:
			logWarn("admin: scope probe unclear")
		}
	}
	return missing
}
