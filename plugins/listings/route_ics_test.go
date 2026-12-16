package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const icsRow = `{"status":"booked","confirmed_at":"2027-01-14T10:30:00Z","name":"4 Orchard Row","facets":{"address_line":"4 Orchard Row","town":"Leeds","postcode":"LS1 1AA"}}`

func icsHost(t *testing.T, row string) (*fakeHost, string) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return row, nil }
	h.kv[keyHMAC] = []byte(`"` + strings.Repeat("ab", 32) + `"`)
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	return h, signICS(key, 5, now().Add(icsLifetime))
}

func icsGet(method, tok string) sdk.HTTPResponse {
	res, _ := serve(sdk.HTTPRequest{Method: method, Pattern: routeICS, PathValues: map[string]string{"token": tok}})
	return res
}

func TestICSRouteServes(t *testing.T) {
	h, tok := icsHost(t, icsRow)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		res := icsGet(method, tok)
		if res.Status != http.StatusOK || !strings.Contains(res.Body, "DTSTART:20270114T103000Z") ||
			!strings.Contains(res.Body, `LOCATION:4 Orchard Row\, Leeds\, LS1 1AA`) {
			t.Fatalf("%s: %d %q", method, res.Status, res.Body)
		}
		if res.Headers["Content-Type"] != "text/calendar; charset=utf-8" || res.Headers["Cache-Control"] != "private, no-store" ||
			res.Headers["Content-Disposition"] != `attachment; filename="appointment-5.ics"` {
			t.Errorf("headers = %v", res.Headers)
		}
	}
	for _, c := range h.dbCalls() {
		assertGuardWords(t, c.sql)
		if len(c.args) != 1 || c.args[0] != "5" {
			t.Errorf("args = %v", c.args)
		}
	}
}

func TestICSRouteRefusals(t *testing.T) {
	_, tok := icsHost(t, icsRow)
	bad := tok[:len(tok)-1] + map[bool]string{true: "0", false: "1"}[tok[len(tok)-1] != '0']
	for name, token := range map[string]string{"tampered": bad, "shape": "nope"} {
		if res := icsGet(http.MethodGet, token); res.Status != http.StatusNotFound || res.Body != "not found" {
			t.Errorf("%s: %d %q", name, res.Status, res.Body)
		}
	}
	if res, _ := serve(sdk.HTTPRequest{Method: http.MethodPost, Pattern: routeICS, PathValues: map[string]string{"token": tok}}); res.Status != http.StatusNotFound {
		t.Errorf("POST: %d", res.Status)
	}
}

func TestICSRouteExpired(t *testing.T) {
	_, tok := icsHost(t, icsRow)
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return orig().Add(icsLifetime + time.Second) }
	if res := icsGet(http.MethodGet, tok); res.Status != http.StatusGone || res.Body != "link expired" {
		t.Errorf("%d %q", res.Status, res.Body)
	}
}

func TestICSRouteNotBooked(t *testing.T) {
	for _, row := range []string{
		`{"status":"contacted","confirmed_at":"2027-01-14T10:30:00Z","name":"x","facets":{}}`,
		`{"status":"booked","confirmed_at":null,"name":"x","facets":{}}`,
	} {
		_, tok := icsHost(t, row)
		if res := icsGet(http.MethodGet, tok); res.Status != http.StatusNotFound {
			t.Errorf("%s: %d", row, res.Status)
		}
	}
}

func TestICSRouteRowGone(t *testing.T) {
	h, tok := icsHost(t, icsRow)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBQuery {
			return jsonInto(`{"rows":[]}`, out)
		}
		return inner(fn, args, out)
	}
	if res := icsGet(http.MethodGet, tok); res.Status != http.StatusNotFound {
		t.Errorf("gone: %d", res.Status)
	}
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBQuery {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret"}
		}
		return inner(fn, args, out)
	}
	if res := icsGet(http.MethodGet, tok); res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "secret") {
		t.Errorf("db error: %d %q", res.Status, res.Body)
	}
	_ = h
}

func TestICSRouteKeyReadError(t *testing.T) {
	_, tok := icsHost(t, icsRow)
	failKV(t)
	if res := icsGet(http.MethodGet, tok); res.Status != http.StatusServiceUnavailable || res.Body != "unavailable" {
		t.Errorf("%d %q", res.Status, res.Body)
	}
}

func TestICSRouteBadTokenWritesNothing(t *testing.T) {
	h := newFakeHost(t)
	if res := icsGet(http.MethodGet, "nope"); res.Status != http.StatusNotFound {
		t.Errorf("%d", res.Status)
	}
	if len(h.kvCalls) != 0 || len(h.dbCalls()) != 0 {
		t.Errorf("work for a bad token: kv %d db %d", len(h.kvCalls), len(h.dbCalls()))
	}
}

func TestICSSummaryUsesTheKind(t *testing.T) {
	for kind, want := range map[string]string{
		"site_visit": "SUMMARY:Site visit: 4 Orchard Row",
		"viewing":    "SUMMARY:Viewing: 4 Orchard Row",
		"":           "SUMMARY:Viewing: 4 Orchard Row",
		"info":       "SUMMARY:Viewing: 4 Orchard Row",
		"offer":      "SUMMARY:Viewing: 4 Orchard Row",
	} {
		row := strings.Replace(icsRow, `"name"`, `"kind":"`+kind+`","name"`, 1)
		h, tok := icsHost(t, row)
		res := icsGet(http.MethodGet, tok)
		if res.Status != http.StatusOK || !strings.Contains(res.Body, want) {
			t.Errorf("kind %q: %d %q, want %s", kind, res.Status, res.Body, want)
		}
		for _, c := range h.dbCalls() {
			if len(c.args) != 1 || c.args[0] != "5" {
				t.Errorf("args = %v", c.args)
			}
		}
	}
}
