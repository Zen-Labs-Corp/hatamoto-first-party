package main

import (
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const lookupList2 = `[{"number":1042,"token":"` + testToken + `","created_at":"2026-12-15T14:03:00Z"},` +
	`{"number":1001,"token":"cccccccccccccccccccccccccccccccc","created_at":"2026-03-02T09:00:00Z"}]`

// lookupHost answers the lookup reads: counts are the answers of the site and
// the address counter, orders the lookup rows.
type lookupHostT struct {
	*fakeHost
	site, mine string
	orders     string
	text       string
}

func newLookupHost(t *testing.T, orders string) *lookupHostT {
	h := &lookupHostT{fakeHost: newFakeHost(t), site: "1", mine: "1", orders: orders, text: "null"}
	h.settings = `{"currency":"GBP","order_prefix":"HL-","owner_email":"owner@example.com","shop_name":"Hill Larder"}`
	h.entities = func(a map[string]any) (string, error) { return `{"url":"https://shop.example/checkout"}`, nil }
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlHitLimit:
			if c.args[0] == scopeSite {
				return h.site, nil
			}
			return h.mine, nil
		case sqlLookupOrders:
			return h.orders, nil
		case sqlMailText:
			return h.text, nil
		}
		return "null", nil
	}
	return h
}

func postOrders(email string) sdk.HTTPResponse {
	return lookupOrders(url.Values{fieldEmail: {email}})
}

func assertLookupDone(t *testing.T, name string, r sdk.HTTPResponse) {
	t.Helper()
	if r.Status != 303 || r.Headers["Location"] != "/orders?sent=1" || r.Headers["Cache-Control"] != "no-store" || len(r.SetCookies) != 0 {
		t.Errorf("%s: answer = %+v", name, r)
	}
}

func sqlSequence(h *lookupHostT) []string {
	var out []string
	for _, c := range h.calls {
		out = append(out, c.sql)
	}
	return out
}

func TestLookupSameAnswerForEveryInput(t *testing.T) {
	const ok = "sam@example.com"
	cases := []struct {
		name  string
		email string
		setup func(h *lookupHostT)
	}{
		{"empty", "", nil},
		{"no at", "x", nil},
		{"two ats", "a@b@c", nil},
		{"long", strings.Repeat("a", 300) + "@example.com", nil},
		{"email limit", ok, func(h *lookupHostT) { h.mine = "4" }},
		{"site limit", ok, func(h *lookupHostT) { h.site = "21" }},
		{"no orders", ok, func(h *lookupHostT) { h.orders = "[]" }},
		{"orders", ok, nil},
		{"settings error", ok, func(h *lookupHostT) { h.settings = "{" }},
		{"text error", ok, func(h *lookupHostT) { wrapFail(h, sqlMailText) }},
		{"counter error", ok, func(h *lookupHostT) { wrapFail(h, sqlHitLimit) }},
		{"lookup error", ok, func(h *lookupHostT) { wrapFail(h, sqlLookupOrders) }},
	}
	for _, c := range cases {
		h := newLookupHost(t, lookupList2)
		if c.setup != nil {
			c.setup(h)
		}
		assertLookupDone(t, c.name, postOrders(c.email))
	}
	h := newLookupHost(t, lookupList2)
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMailSend {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom sam@example.com"}
		}
		return orig(fn, args, out)
	}
	assertLookupDone(t, "mail error", postOrders(ok))
	for _, l := range h.logs {
		if strings.Contains(l, "@") || strings.Contains(l, "boom") {
			t.Errorf("log line holds a message or an address: %q", l)
		}
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], sdk.ErrUnavailable) {
		t.Errorf("logs = %v", h.logs)
	}
	// A bad form is the handler's input too.
	assertLookupDone(t, "no field", lookupOrders(url.Values{}))
}

func wrapFail(h *lookupHostT, sql string) {
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sql {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return inner(c)
	}
}

func TestLookupInvalidEmailMakesNoHostCall(t *testing.T) {
	h := newLookupHost(t, lookupList2)
	for _, e := range []string{"", "x", "a@b@c", strings.Repeat("a", 300) + "@example.com"} {
		postOrders(e)
	}
	if len(h.calls) != 0 || h.entityCalls != 0 || len(h.mails) != 0 {
		t.Errorf("calls %d entities %d mails %d", len(h.calls), h.entityCalls, len(h.mails))
	}
}

func TestLookupWorkBeforeTheSendIsTheSame(t *testing.T) {
	none := newLookupHost(t, "[]")
	postOrders("sam@example.com")
	seqNone := sqlSequence(none)
	found := newLookupHost(t, lookupList2)
	postOrders("sam@example.com")
	if !reflect.DeepEqual(seqNone, sqlSequence(found)) {
		t.Errorf("statements differ:\n none  %v\n found %v", seqNone, sqlSequence(found))
	}
	want := []string{sqlMailText, sqlHitLimit, sqlHitLimit, sqlLookupOrders}
	if !reflect.DeepEqual(seqNone, want) {
		t.Errorf("statements = %v, want %v", seqNone, want)
	}
	if len(none.mails) != 0 || len(found.mails) != 1 {
		t.Errorf("mails: none %d, found %d", len(none.mails), len(found.mails))
	}
	// Over the per-email limit the same work runs, so the answer's work does not show it.
	limited := newLookupHost(t, lookupList2)
	limited.mine = "99"
	postOrders("sam@example.com")
	if !reflect.DeepEqual(seqNone, sqlSequence(limited)) || len(limited.mails) != 0 {
		t.Errorf("limited: %v, %d mails", sqlSequence(limited), len(limited.mails))
	}
}

// Past the site cap no counter row is written for the address and nothing is looked up.
func TestLookupOverSiteCapWritesNoAddressCounter(t *testing.T) {
	h := newLookupHost(t, lookupList2)
	h.site = "21"
	for _, e := range []string{"a@example.com", "b@example.com", "sam@example.com"} {
		assertLookupDone(t, e, postOrders(e))
	}
	for _, c := range h.calls {
		if c.sql == sqlLookupOrders || (c.sql == sqlHitLimit && c.args[0] != scopeSite) {
			t.Errorf("work past the site cap: %s %v", c.sql, c.args)
		}
	}
	if len(h.mails) != 0 {
		t.Errorf("mails = %v", h.mails)
	}
}

func TestLookupSendsLinks(t *testing.T) {
	h := newLookupHost(t, lookupList2)
	assertLookupDone(t, "found", postOrders(" sam@example.com "))
	if len(h.mails) != 1 {
		t.Fatalf("%d mails", len(h.mails))
	}
	m := h.mails[0]
	if to := m["to"].([]string); len(to) != 1 || to[0] != "sam@example.com" {
		t.Errorf("to = %v", to)
	}
	text, _ := m["text"].(string)
	for _, w := range []string{
		"Order HL-1042, 15 Dec 2026: https://shop.example/order?t=" + testToken,
		"Order HL-1001, 2 Mar 2026: https://shop.example/order?t=cccccccccccccccccccccccccccccccc",
	} {
		if !strings.Contains(text, w) {
			t.Errorf("text lacks %q:\n%s", w, text)
		}
	}
	if m["subject"] != "Your orders" {
		t.Errorf("subject = %v", m["subject"])
	}
	for _, c := range h.calls {
		if c.sql == sqlMailEvent || strings.Contains(c.sql, "mail_queue") {
			t.Errorf("the lookup wrote %q", c.sql)
		}
	}
}

func TestLookupCountersNeverHoldTheAddress(t *testing.T) {
	h := newLookupHost(t, lookupList2)
	postOrders("Sam@Example.com")
	var scopes []any
	for _, c := range h.calls {
		if c.sql == sqlHitLimit {
			scopes = append(scopes, c.args[0])
		}
	}
	if len(scopes) != 2 || scopes[0] != scopeSite || scopes[1] != emailScope("sam@example.com") {
		t.Fatalf("scopes = %v", scopes)
	}
	if s := scopes[1].(string); len(s) != 64 || strings.Contains(s, "@") {
		t.Errorf("scope = %q", s)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "@") {
			t.Errorf("log holds an address: %q", l)
		}
	}
}

func TestLookupAppliesOwnerText(t *testing.T) {
	h := newLookupHost(t, lookupList2)
	h.text = `{"subject":"Your orders at {shop}","intro":"Hello","footer":"Bye"}`
	postOrders("sam@example.com")
	if len(h.mails) != 1 || h.mails[0]["subject"] != "Your orders at Hill Larder" {
		t.Fatalf("mails = %v", h.mails)
	}
	text, _ := h.mails[0]["text"].(string)
	if !strings.HasPrefix(text, "Hello\n\n") || !strings.HasSuffix(text, "Bye\n\n") || !strings.Contains(text, "HL-1042") {
		t.Errorf("text = %q", text)
	}
}

func TestLookupNoSiteAddressSendsNothing(t *testing.T) {
	h := newLookupHost(t, lookupList2)
	h.entities = func(a map[string]any) (string, error) { return "", errors.New("down") }
	assertLookupDone(t, "no origin", postOrders("sam@example.com"))
	if len(h.mails) != 0 {
		t.Error("sent without a site address")
	}
}
