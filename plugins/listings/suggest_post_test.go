package main

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	catA = "11111111-1111-4111-8111-111111111111"
	catB = "22222222-2222-4222-8222-222222222222"
	catC = "33333333-3333-4333-8333-333333333333"
	catD = "44444444-4444-4444-8444-444444444444"
)

func TestReadSuggestFormTable(t *testing.T) {
	s := defaultSettings()
	s.SuggestFields = []string{"summary", "body", "phone", "public_email", "website", "hours", "features", "categories"}
	cur := map[string]any{"summary": "Old summary", "phone": "01234 567890", "features": []any{"Parking"}}
	form := url.Values{
		"summary":      {"Old summary"},                                             // unchanged
		"phone":        {"01234 000000"},                                            // changed
		"public_email": {"not an address"},                                          // invalid
		"website":      {"https://example.com/x"},                                   // new
		"features":     {"Parking\r\nWi-Fi\n\n"},                                    // changed list
		"name":         {"Hijack"}, "address_line": {"9 Low St"}, "latitude": {"1"}, // never suggestible
		"categories": {catA, catB, catC, catD, catA},
	}
	got := readSuggestForm(s, form, cur)
	want := map[string]any{
		"phone": "01234 000000", "website": "https://example.com/x",
		"features": []string{"Parking", "Wi-Fi"}, "categories": []string{catA, catB, catC},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}

	// A key outside suggest_fields is dropped.
	s.SuggestFields = []string{"phone"}
	if got := readSuggestForm(s, url.Values{"phone": {"01234 000000"}, "website": {"https://example.com"}}, cur); len(got) != 1 || got["phone"] == nil {
		t.Errorf("narrowed: %v", got)
	}

	// A rich current body is not offered; a plain one is.
	s.SuggestFields = []string{"body"}
	if got := readSuggestForm(s, url.Values{"body": {"New"}}, map[string]any{"body": map[string]any{"type": "doc"}}); len(got) != 0 {
		t.Errorf("rich body read: %v", got)
	}
	if got := readSuggestForm(s, url.Values{"body": {"New"}}, map[string]any{"body": "Old"}); got["body"] != "New" {
		t.Errorf("plain body: %v", got)
	}

	// Invalid shapes are dropped.
	s.SuggestFields = []string{"phone", "website", "hours"}
	bad := url.Values{"phone": {"call me"}, "website": {"javascript:alert(1)"}, "hours_0_opens": {"9am"}, "hours_0_closes": {"17:00"}}
	if got := readSuggestForm(s, bad, nil); len(got) != 0 {
		t.Errorf("bad values read: %v", got)
	}
}

func TestReadSuggestFormHours(t *testing.T) {
	s := defaultSettings()
	s.SuggestFields = []string{"hours"}
	form := url.Values{"hours_0_opens": {"09:00"}, "hours_0_closes": {"17:00"}, "hours_6_closed": {"on"}}
	got := readSuggestForm(s, form, nil)
	want := []any{
		map[string]any{"day": "mon", "opens": "09:00", "closes": "17:00"},
		map[string]any{"day": "sun", "closed": true},
	}
	if !reflect.DeepEqual(got["hours"], want) {
		t.Errorf("hours = %v", got["hours"])
	}
	if got := readSuggestForm(s, form, map[string]any{"hours": want}); len(got) != 0 {
		t.Errorf("unchanged hours read: %v", got)
	}
	full := []any{
		map[string]any{"day": "Monday", "opens": "09:00", "closes": "17:00"},
		map[string]any{"day": "Sunday", "closed": true},
	}
	if got := readSuggestForm(s, form, map[string]any{"hours": full}); len(got) != 0 {
		t.Errorf("unchanged full-name hours read: %v", got)
	}
	dup := []any{map[string]any{"day": "Monday", "closed": true}, map[string]any{"day": "mon", "closed": true}}
	if got := readSuggestForm(s, form, map[string]any{"hours": dup}); len(got) != 0 {
		t.Errorf("a day given twice was overwritten: %v", got)
	}
	multi := map[string]any{"hours": []any{map[string]any{"days": []any{"Mon", "Tue"}, "opens": "09:00", "closes": "17:00"}}}
	if got := readSuggestForm(s, form, multi); len(got) != 0 {
		t.Errorf("a multi-day rule was overwritten: %v", got)
	}
}

// suggestHost answers a signed-in manager of the published entry p1.
func suggestHost(t *testing.T, attrs map[string]any, manager bool) (*fakeHost, *alertMail, []byte) {
	h, mm, key := claimUnitHost(t, attrs)
	h.settings = `{"owner_email":"owner@example.com"}`
	base := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "EXISTS (SELECT 1 FROM lst_claims"):
			return mustJSON(manager), nil
		case strings.Contains(c.sql, "INSERT INTO lst_suggestions"):
			return `{"id":9}`, nil
		}
		return base(c)
	}
	return h, mm, key
}

func suggestForm(t *testing.T, key []byte, entry string, extra url.Values) url.Values {
	f := claimForm(t, key, entry, extra)
	f.Set("e", entry)
	return f
}

func postSuggest(t *testing.T, key []byte, f url.Values) view {
	t.Helper()
	r := serveSessionPost(contributorFormReq("/c/suggest", f, map[string]string{"sid": testSID}), suggestEdit)
	_, v := viewOf(t, key, location(t, r))
	return v
}

func TestSuggestEditRefusals(t *testing.T) {
	attrs := map[string]any{"phone": "01234 567890"}
	change := url.Values{"phone": {"01234 000000"}}
	h, _, key := suggestHost(t, attrs, true)
	if v := postSuggest(t, key, suggestForm(t, key, "p1", url.Values{"phone": {"01234 567890"}})); v.M != "no_change" {
		t.Errorf("no change: %+v", v)
	}
	if v := postSuggest(t, key, suggestForm(t, key, "nope", change)); v.M != "gone" {
		t.Errorf("unknown entry: %+v", v)
	}
	f := suggestForm(t, key, "p1", change)
	f.Set("e", "p2")
	if v := postSuggest(t, key, f); v.M != "gone" {
		t.Errorf("entry differs from the signed one: %+v", v)
	}
	long := strings.Repeat(strings.Repeat("x", 190)+"\n", 20)
	if v := postSuggest(t, key, suggestForm(t, key, "p1", url.Values{"features": {long}})); v.M != "too_long" {
		t.Errorf("too long: %+v", v)
	}

	// Signed out.
	r := serveSessionPost(contributorFormReq("/c/suggest", suggestForm(t, key, "p1", change), nil), suggestEdit)
	if _, v := viewOf(t, key, location(t, r)); v.M != "signed_out" {
		t.Errorf("signed out: %+v", v)
	}

	// Not a manager.
	h, _, key = suggestHost(t, attrs, false)
	if v := postSuggest(t, key, suggestForm(t, key, "p1", change)); v.M != "not_manager" {
		t.Errorf("not manager: %+v", v)
	}

	// Another schema.
	h, _, key = suggestHost(t, attrs, true)
	baseEntities := h.entities
	h.entities = func(fn string, args map[string]any) (string, error) {
		if args["path"] == "/account" {
			return baseEntities(fn, args)
		}
		return `{"id":"p1","schema_slug":"offer","name":"Entry One","status":"published","attributes":{}}`, nil
	}
	h.settings = `{"schema_slugs":"listing,offer"}`
	if v := postSuggest(t, key, suggestForm(t, key, "p1", change)); v.M != "gone" {
		t.Errorf("other schema: %+v", v)
	}

	// A database error shows no error text.
	h, _, key = suggestHost(t, attrs, true)
	base := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "INSERT INTO lst_suggestions") {
			return "", &sdk.HostError{Code: sdk.ErrInternal, Message: "secret db detail"}
		}
		return base(c)
	}
	r = serveSessionPost(contributorFormReq("/c/suggest", suggestForm(t, key, "p1", change), map[string]string{"sid": testSID}), suggestEdit)
	if r.Status != 503 || strings.Contains(r.Body, "secret") {
		t.Errorf("db error: %d %q", r.Status, r.Body)
	}
}

func TestSuggestEditStoresAndMailsOwner(t *testing.T) {
	h, mm, key := suggestHost(t, map[string]any{"phone": "01234 567890"}, true)
	f := suggestForm(t, key, "p1", url.Values{"phone": {"01234 000000"}, "name": {"Hijack"}, "latitude": {"1"}})
	if v := postSuggest(t, key, f); v.M != "edit_sent" {
		t.Fatalf("view %+v", v)
	}
	var stored []call
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "INSERT INTO lst_suggestions") {
			stored = append(stored, c)
		}
	}
	if len(stored) != 1 || stored[0].args[0] != "p1" || stored[0].args[2] != `{"phone":"01234 000000"}` {
		t.Fatalf("stored = %+v", stored)
	}
	assertGuardWords(t, stored[0].sql)
	if len(mm.sent) != 1 || mm.sent[0].To != "owner@example.com" || !strings.Contains(mm.sent[0].Text, "Entry One") ||
		strings.Contains(mm.sent[0].Text+mm.sent[0].HTML, "000000") {
		t.Errorf("mail = %+v", mm.sent)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "000000") {
			t.Errorf("log holds form text: %q", l)
		}
	}
}

// categoryHost answers the entry p1 and these ids: catA a published category,
// catB a draft, catC a listing; every other id is unknown.
func categoryHost(t *testing.T, attrs map[string]any) (*fakeHost, []byte) {
	h, _, key := suggestHost(t, attrs, true)
	base := h.entities
	h.entities = func(fn string, args map[string]any) (string, error) {
		switch args["id"] {
		case catA:
			return `{"id":"` + catA + `","schema_slug":"category","name":"Cafes","status":"published","attributes":{}}`, nil
		case catB:
			return `{"id":"` + catB + `","schema_slug":"category","name":"Draft","status":"draft","attributes":{}}`, nil
		case catC:
			return `{"id":"` + catC + `","schema_slug":"listing","name":"Entry","status":"published","attributes":{}}`, nil
		}
		return base(fn, args)
	}
	return h, key
}

func storedSuggestions(h *fakeHost) int {
	n := 0
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "INSERT INTO lst_suggestions") {
			n++
		}
	}
	return n
}

func TestSuggestEditChecksNewCategories(t *testing.T) {
	for name, cats := range map[string][]string{
		"draft":      {catB},
		"a listing":  {catC},
		"unknown id": {catD},
		"one bad":    {catA, catB},
	} {
		h, key := categoryHost(t, map[string]any{"categories": []any{}})
		if v := postSuggest(t, key, suggestForm(t, key, "p1", url.Values{"categories": cats})); v.M != "bad_category" || storedSuggestions(h) != 0 {
			t.Errorf("%s: view %+v, stored %d", name, v, storedSuggestions(h))
		}
	}
	h, key := categoryHost(t, map[string]any{"categories": []any{}})
	if v := postSuggest(t, key, suggestForm(t, key, "p1", url.Values{"categories": {catA}})); v.M != "edit_sent" || storedSuggestions(h) != 1 {
		t.Errorf("published category: view %+v, stored %d", v, storedSuggestions(h))
	}
	// an id already on the entry is not looked up again, so dropping the other one still works
	h, key = categoryHost(t, map[string]any{"categories": []any{catB, catA}})
	if v := postSuggest(t, key, suggestForm(t, key, "p1", url.Values{"categories": {catB}})); v.M != "edit_sent" || storedSuggestions(h) != 1 {
		t.Errorf("keeping an existing id: view %+v, stored %d", v, storedSuggestions(h))
	}
}
