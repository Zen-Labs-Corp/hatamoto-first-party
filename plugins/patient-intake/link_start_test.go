package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

var (
	startNow  = time.Date(2027, 1, 12, 9, 0, 0, 0, time.UTC)
	keyNew    = "pik1_" + strings.Repeat("A", 43)
	keyOld    = "pik1_" + strings.Repeat("B", 43)
	keyOther  = "pik1_" + strings.Repeat("C", 43)
	linkName  = "Alex Example"
	linkEmail = "alex@example.com"
)

// linkPlain is the plaintext of a link to form first-visit, valid until x.
func linkPlain(x time.Time) []byte {
	b, _ := json.Marshal(map[string]any{"f": "first-visit", "b": "K7M2QX", "at": "2027-01-20T10:00:00Z",
		"n": linkName, "e": linkEmail, "p": "Sam", "bd": "1990-05-17", "x": x.Unix()})
	return b
}

// linkFakeHost answers the key rows: keyNew is current; keyOld became the
// previous key prevAge ago.
func linkFakeHost(t *testing.T, prevAge time.Duration) *fakeHost {
	t.Helper()
	oldNow := now
	now = func() time.Time { return startNow }
	t.Cleanup(func() { now = oldNow })
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "'prev_at'") {
			cur, _ := sealValue(linkKeyContext, keyNew)
			prev, _ := sealValue(linkKeyPrevContext, keyOld)
			b, _ := json.Marshal(map[string]any{"cur": cur, "prev": prev, "prev_at": startNow.Add(-prevAge).Format(time.RFC3339)})
			return string(b), nil
		}
		return "null", nil
	}
	return h
}

func startGet(t *testing.T, q url.Values) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(sdk.HTTPRequest{Method: "GET", Path: routeStart, Pattern: routeStart, Query: q})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// TestLinkStartRefusals: every refused link answers one body, with 400 or 410,
// writes nothing and logs no reason.
func TestLinkStartRefusals(t *testing.T) {
	h := linkFakeHost(t, 25*time.Hour)
	good := func(key string, x time.Time) string {
		d, err := sealLink(key, linkPlain(x), nil)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	tampered := []byte(good(keyNew, startNow.Add(time.Hour)))
	if tampered[10] == 'A' {
		tampered[10] = 'B'
	} else {
		tampered[10] = 'A'
	}
	cases := []struct {
		name string
		q    url.Values
	}{
		{"one byte changed", url.Values{"v": {"1"}, "d": {string(tampered)}}},
		{"wrong key", url.Values{"v": {"1"}, "d": {good(keyOther, startNow.Add(time.Hour))}}},
		{"previous key after 24 hours", url.Values{"v": {"1"}, "d": {good(keyOld, startNow.Add(time.Hour))}}},
		{"expired", url.Values{"v": {"1"}, "d": {good(keyNew, startNow.Add(-time.Second))}}},
		{"version 2", url.Values{"v": {"2"}, "d": {good(keyNew, startNow.Add(time.Hour))}}},
		{"no d", url.Values{"v": {"1"}}},
		{"empty d", url.Values{"v": {"1"}, "d": {""}}},
	}
	var body string
	for _, c := range cases {
		res := startGet(t, c.q)
		if res.Status != http.StatusBadRequest && res.Status != http.StatusGone {
			t.Errorf("%s: status %d", c.name, res.Status)
		}
		if body == "" {
			body = res.Body
		}
		if res.Body != body || res.Headers["Location"] != "" || res.Headers["Cache-Control"] != "no-store" {
			t.Errorf("%s: body or headers differ", c.name)
		}
	}
	for _, l := range h.logs {
		if l != "link refused" {
			t.Errorf("log line %q", l)
		}
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "INSERT") || strings.Contains(c.sql, "UPDATE") {
			t.Errorf("a refused link wrote: %.60s", c.sql)
		}
	}
}

// TestLinkStartNoKey: before any key exists every link is refused the same way.
func TestLinkStartNoKey(t *testing.T) {
	h := linkFakeHost(t, time.Hour)
	h.answer = func(call) (string, error) { return `{}`, nil }
	d, _ := sealLink(keyNew, linkPlain(startNow.Add(time.Hour)), nil)
	res := startGet(t, url.Values{"v": {"1"}, "d": {d}})
	if res.Status != http.StatusBadRequest || !strings.Contains(res.Body, "not valid") {
		t.Errorf("no key = %d", res.Status)
	}
	for _, l := range h.logs {
		if strings.Contains(l, d) || strings.Contains(l, keyNew) || strings.Contains(l, linkName) || strings.Contains(l, linkEmail) {
			t.Error("a log line carries link data")
		}
	}
}
