package main

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

func TestKeysNormalise(t *testing.T) {
	for _, tc := range []struct{ got, want string }{
		{nameKey("Corran & Daughters"), "corrandaughters"},
		{postcodeKey(" kw4 2np"), "KW42NP"},
		{phoneKey("01632 960 411"), "01632960411"},
		{phoneKey("123"), ""},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}

func bizForm(extra url.Values) url.Values {
	f := url.Values{"name": {"Corran & Daughters"}, "postcode": {"KW4 2NP"}, "category": {catA}}
	for k, v := range extra {
		f[k] = v
	}
	return f
}

func TestReadBizFormTable(t *testing.T) {
	s := defaultSettings()
	for name, f := range map[string]url.Values{
		"no name":     bizForm(url.Values{"name": {" "}}),
		"short name":  bizForm(url.Values{"name": {"A"}}),
		"no postcode": bizForm(url.Values{"postcode": {""}}),
		"no category": bizForm(url.Values{"category": {"not-an-id"}}),
	} {
		if _, w := readBizForm(s, f); w != "missing" {
			t.Errorf("%s: word %q", name, w)
		}
	}
	sub, w := readBizForm(s, bizForm(url.Values{
		"category": {catA, catB, catC, catD}, "area": {catD}, "website": {"example.com/x"}, "phone": {"01632 960 411"},
		"address": {"1 Low St"}, "hours_0_opens": {"09:00"}, "hours_0_closes": {"17:00"},
	}))
	if w != "" {
		t.Fatal(w)
	}
	if cats, _ := sub.Attrs["categories"].([]string); !reflect.DeepEqual(cats, []string{catA, catB, catC}) {
		t.Errorf("categories = %v", sub.Attrs["categories"])
	}
	if _, ok := sub.Attrs["website"]; ok {
		t.Error("a website without a scheme was kept")
	}
	if !reflect.DeepEqual(sub.Attrs["area"], []string{catD}) || sub.Attrs["address_line"] != "1 Low St" || sub.Attrs["phone"] != "01632 960 411" || sub.Attrs["hours"] == nil {
		t.Errorf("attrs = %v", sub.Attrs)
	}
	if sub.NameKey != "corrandaughters" || sub.PostcodeKey != "KW42NP" || sub.PhoneKey != "01632960411" {
		t.Errorf("keys = %+v", sub)
	}

	sub, _ = readBizForm(s, bizForm(url.Values{"address": {strings.Repeat("é", 121)}}))
	if n := utf8.RuneCountInString(sub.Attrs["address_line"].(string)); n != 120 {
		t.Errorf("address kept %d characters, want 120", n)
	}

	s.Attr = map[string]string{"postcode_attr": "zip"}
	sub, _ = readBizForm(s, bizForm(nil))
	if sub.Attrs["zip"] != "KW4 2NP" || sub.Attrs["postcode"] != nil {
		t.Errorf("postcode_attr rename: %v", sub.Attrs)
	}
}

// submitHost answers a signed-in contributor, published category entries, and
// the duplicate query with dup.
func submitHost(t *testing.T, dup string) (*fakeHost, *alertMail, []byte) {
	h, mm, key := claimUnitHost(t, nil)
	h.settings = `{"owner_email":"owner@example.com"}`
	h.entities = func(fn string, args map[string]any) (string, error) {
		if args["path"] == "/account" {
			return `{"id":"p0","url":"https://shop.example/account"}`, nil
		}
		return `{"id":"` + args["id"].(string) + `","schema_slug":"category","name":"Cafes","status":"published","attributes":{}}`, nil
	}
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "lst_sessions"):
			return `{"id":7,"email":"jo@shop.example.org"}`, nil
		case strings.Contains(c.sql, "LEFT JOIN LATERAL"):
			return dup, nil
		case strings.Contains(c.sql, "INSERT INTO lst_submissions"):
			return `{"id":4}`, nil
		}
		return "null", nil
	}
	return h, mm, key
}

func postSubmit(t *testing.T, key []byte, f url.Values) (sdk.HTTPResponse, view) {
	t.Helper()
	r := serveSessionPost(contributorFormReq("/c/submit", claimForm(t, key, "", f), map[string]string{"sid": testSID}), submitBiz)
	if r.Status != 303 {
		return r, view{}
	}
	_, v := viewOf(t, key, location(t, r))
	return r, v
}

func TestSubmitBizStoresAndMails(t *testing.T) {
	h, mm, key := submitHost(t, `{"entity":null,"name":null,"sub":null}`)
	_, v := postSubmit(t, key, bizForm(url.Values{"phone": {"01632 960 411"}}))
	if v.M != "submit_sent" {
		t.Fatalf("view %+v", v)
	}
	var inserts []call
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "INSERT INTO lst_submissions") {
			inserts = append(inserts, c)
		}
	}
	if len(inserts) != 1 || inserts[0].args[2] != "corrandaughters" || inserts[0].args[3] != "KW42NP" || inserts[0].args[5] != "" {
		t.Fatalf("inserts = %+v", inserts)
	}
	assertGuardWords(t, inserts[0].sql)
	assertGuardWords(t, dupSQL)
	if len(mm.sent) != 1 || mm.sent[0].To != "owner@example.com" || strings.Contains(mm.sent[0].Text+mm.sent[0].HTML, "Corran") {
		t.Errorf("mail = %+v", mm.sent)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "Corran") {
			t.Errorf("log holds the name: %q", l)
		}
	}
}

func TestSubmitBizRefusals(t *testing.T) {
	_, _, key := submitHost(t, "null")
	if _, v := postSubmit(t, key, bizForm(url.Values{"name": {""}})); v.M != "missing" {
		t.Errorf("missing: %+v", v)
	}

	// A category that is itself a listing type is refused.
	h, _, key := submitHost(t, "null")
	h.entities = func(fn string, args map[string]any) (string, error) {
		if args["path"] == "/account" {
			return `{"id":"p0","url":"https://shop.example/account"}`, nil
		}
		return `{"id":"x","schema_slug":"listing","name":"Entry","status":"published","attributes":{}}`, nil
	}
	if _, v := postSubmit(t, key, bizForm(nil)); v.M != "missing" {
		t.Errorf("listing as category: %+v", v)
	}

	// Limits.
	_, _, key = submitHost(t, "null")
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if a, _ := args.(map[string]any); fn == sdk.FnDBExec && strings.Contains(a["sql"].(string), "lst_alert_limits") {
			return jsonInto(`{"rows_affected":0}`, out)
		}
		return inner(fn, args, out)
	}
	if _, v := postSubmit(t, key, bizForm(nil)); v.M != "limit" {
		t.Errorf("limit: %+v", v)
	}
	callHost = inner

	// A database error shows no error text.
	h, _, key = submitHost(t, "null")
	base := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "INSERT INTO lst_submissions") {
			return "", &sdk.HostError{Code: sdk.ErrInternal, Message: "secret db detail"}
		}
		return base(c)
	}
	if r, _ := postSubmit(t, key, bizForm(nil)); r.Status != 503 || strings.Contains(r.Body, "secret") {
		t.Errorf("db error: %d %q", r.Status, r.Body)
	}
}

func TestSubmitBizDuplicateWord(t *testing.T) {
	h, _, key := submitHost(t, `{"entity":"p1","name":"Corran & Daughters","sub":null}`)
	_, v := postSubmit(t, key, bizForm(nil))
	if v.M != "duplicate" || v.E != "p1" {
		t.Fatalf("view %+v", v)
	}
	stored := false
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "INSERT INTO lst_submissions") {
			stored = c.args[5] == "p1"
		}
	}
	if !stored {
		t.Error("the submission was not stored with duplicate_of")
	}

	h, _, key = submitHost(t, `{"entity":null,"name":null,"sub":9}`)
	_, v = postSubmit(t, key, bizForm(nil))
	if v.M != "submit_sent" {
		t.Errorf("submission duplicate view %+v", v)
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "INSERT INTO lst_submissions") && c.args[5] != "submission:9" {
			t.Errorf("duplicate_of = %v", c.args[5])
		}
	}
}

// A *_attr setting that names the category attribute overwrites the list; the
// form is refused instead of trapping.
func TestSubmitBizCollidingAttrSettings(t *testing.T) {
	for _, setting := range []string{"postcode_attr", "area_attr", "address_line_attr"} {
		h, _, key := submitHost(t, "null")
		h.settings = `{"owner_email":"owner@example.com","` + setting + `":"categories"}`
		f := bizForm(url.Values{"area": {catD}, "address": {"1 High Street"}})
		if _, v := postSubmit(t, key, f); v.M != "missing" {
			t.Errorf("%s: %+v", setting, v)
		}
	}
}
