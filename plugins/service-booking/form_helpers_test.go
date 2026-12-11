package main

import (
	"net/http"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// formPost is a form post to a public route, from the site's own origin.
func formPost(path, pattern string, v url.Values) sdk.HTTPRequest {
	r := formReq(v.Encode(), map[string]string{"origin": testOrigin})
	r.Path, r.Pattern = path, pattern
	return r
}

var raceTokens atomic.Int64

// raceFormToken is a form time token issued ten seconds ago (the form is
// refused when posted too fast), each a millisecond apart. The key is the one
// of the database.
func raceFormToken(t *testing.T) string {
	t.Helper()
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	issued := strconv.FormatInt(now().Add(-10*time.Second-time.Duration(raceTokens.Add(1))*time.Millisecond).UnixMilli(), 10)
	return issued + "." + tokenMAC(key, issued)
}

// withSiteOrigin makes entities.get answer the appointments page url, as a
// site with an address does. Set it before any goroutine starts.
func withSiteOrigin(t *testing.T) {
	t.Helper()
	base := callHost
	t.Cleanup(func() { callHost = base })
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesGet {
			return jsonInto(`{"url":"`+testOrigin+pathSlots+`"}`, out)
		}
		return base(fn, args, out)
	}
}

// holdForm is the hold form of one visit.
func holdForm(services []string, staff, date, start, ft string) url.Values {
	v := url.Values{"service": services, "start": {start}, "ft": {ft}}
	if staff != "" {
		v.Set("staff", staff)
	}
	if date != "" {
		v.Set("date", date)
	}
	return v
}

// postHold runs the hold route and returns the redirect it answers.
func postHold(t *testing.T, v url.Values) *url.URL {
	t.Helper()
	res, err := serve(formPost(routeHold, routeHold, v))
	if err != nil || res.Status != http.StatusSeeOther {
		t.Fatalf("hold route: %d %q %v", res.Status, res.Body, err)
	}
	u, err := url.Parse(res.Headers["Location"])
	if err != nil {
		t.Fatal(err)
	}
	return u
}
