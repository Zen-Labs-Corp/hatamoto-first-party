package main

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// enquireHost fakes a venue with a contact address, two spaces and the
// statements the enquiry route runs. inserted counts enquiry inserts.
type enquireHost struct {
	*fakeHost
	inserted int
	outcome  string // "" stores, "limit" or "busy" refuse
	flags    []call
}

func newEnquireHost(t *testing.T) *enquireHost {
	t.Helper()
	h := &enquireHost{fakeHost: newFakeHost(t)}
	h.settings = `{"timezone":"Europe/Lisbon","venue_name":"Osteria Marea","contact_email":"owner@example.com","phone":"+351 000 000 000"}`
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return `{"url":"https://example.com/reserve"}`, nil
		}
		return spacesJSON, nil
	}
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH i AS (INSERT INTO tb_meta"):
			return `"` + strings.Repeat("ab", 32) + `"`, nil
		case strings.HasPrefix(c.sql, "WITH used AS (INSERT INTO tb_meta"):
			return `true`, nil
		case strings.HasPrefix(c.sql, "WITH c AS (SELECT (SELECT count(*) FROM tb_enquiries"):
			switch h.outcome {
			case "limit":
				return `{"id":null,"mine":3,"recent":3}`, nil
			case "busy":
				return `{"id":null,"mine":0,"recent":30}`, nil
			}
			h.inserted++
			return `{"id":7,"mine":0,"recent":0}`, nil
		case strings.HasPrefix(c.sql, "UPDATE tb_enquiries SET owner_mailed"):
			h.flags = append(h.flags, c)
			return "null", nil
		}
		t.Errorf("unexpected statement %.60q", c.sql)
		return "null", nil
	}
	return h
}

func enquiryPost(extra ...string) sdk.HTTPRequest {
	kv := []string{"date", "2027-01-15", "time", "19:30", "party", "12", "space", "the-cellar", "occasion", "Birthday", "budget", "60",
		"name", "Ada Lovelace", "email", "Ada@Example.com", "phone", "+351 912 345 678", "notes", "Secret note about the cake",
		"ft", freshToken()}
	return formPost("/enquire", append(kv, extra...)...)
}

func TestEnquiryPostRedirects(t *testing.T) {
	h := newEnquireHost(t)
	res, _ := serve(enquiryPost())
	if path, q := location(t, res); path != "/enquire/sent" || len(q) != 0 {
		t.Errorf("redirect = %s?%v", path, q)
	}
	if h.inserted != 1 || len(h.flags) != 1 {
		t.Errorf("inserted %d, flag updates %d", h.inserted, len(h.flags))
	}
	if h.flags[0].args[1] != true || h.flags[0].args[2] != true {
		t.Errorf("mail flags = %v", h.flags[0].args)
	}
}

// A blank site address refuses the post with a sentence the guest can read, not a bare "unavailable".
func TestEnquiryBlankSiteURLSaysSo(t *testing.T) {
	h := newEnquireHost(t)
	h.entities = func(string, map[string]any) (string, error) { return `{"url":""}`, nil }
	res, _ := serve(enquiryPost())
	if res.Status != http.StatusServiceUnavailable || res.Body != noSiteAddressText || h.inserted != 0 {
		t.Errorf("status %d body %q inserted %d", res.Status, res.Body, h.inserted)
	}
	if !strings.Contains(res.Body, "Site address") {
		t.Errorf("body does not name the Site address setting: %q", res.Body)
	}
}

func TestEnquiryMailsOwnerAndGuest(t *testing.T) {
	h := newEnquireHost(t)
	serve(enquiryPost())
	if len(h.mails) != 2 {
		t.Fatalf("%d mails, want 2", len(h.mails))
	}
	owner, guest := h.mails[0], h.mails[1]
	if owner.To[0] != "owner@example.com" || guest.To[0] != "ada@example.com" {
		t.Errorf("recipients %v, %v", owner.To, guest.To)
	}
	for _, want := range []string{"Friday 15 January 2027", "19:30", "Guests: 12", "The Cellar", "Ada Lovelace", "ada@example.com", "+351 912 345 678", "Birthday", "60", "Secret note about the cake", "Open the admin to reply."} {
		if !strings.Contains(owner.Text, want) {
			t.Errorf("owner mail lacks %q", want)
		}
	}
	if owner.Subject != "New enquiry: 12 guests on Fri 15 Jan" {
		t.Errorf("owner subject = %q", owner.Subject)
	}
	for _, want := range []string{"We reply within one working day.", "Nothing is booked or charged yet.", "Friday 15 January 2027", "The Cellar", "call +351 000 000 000"} {
		if !strings.Contains(guest.Text, want) {
			t.Errorf("guest mail lacks %q", want)
		}
	}
}

func TestGuestMailNoFreeText(t *testing.T) {
	h := newEnquireHost(t)
	serve(enquiryPost())
	g := h.mails[1]
	for _, bad := range []string{"Ada", "Lovelace", "Secret", "Birthday", "60", "note", "cake"} {
		if strings.Contains(g.Text, bad) || strings.Contains(g.HTML, bad) || strings.Contains(g.Subject, bad) {
			t.Errorf("guest mail carries %q", bad)
		}
	}
}

func TestEnquiryNoContactOneMail(t *testing.T) {
	h := newEnquireHost(t)
	h.settings = `{"timezone":"Europe/Lisbon"}`
	serve(enquiryPost())
	if len(h.mails) != 1 || h.mails[0].To[0] != "ada@example.com" {
		t.Fatalf("mails = %+v, want only the guest mail", h.mails)
	}
	if h.flags[0].args[1] != false || h.flags[0].args[2] != true {
		t.Errorf("mail flags = %v", h.flags[0].args)
	}
}

func TestEnquiryMailFailureStillRedirects(t *testing.T) {
	h := newEnquireHost(t)
	h.mailErr = func(int) error { return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "ada@example.com down"} }
	res, _ := serve(enquiryPost())
	if path, _ := location(t, res); path != "/enquire/sent" {
		t.Errorf("redirect = %s", path)
	}
	if h.flags[0].args[1] != false || h.flags[0].args[2] != false {
		t.Errorf("mail flags = %v", h.flags[0].args)
	}
}

func TestEnquiryHoneypotSilent(t *testing.T) {
	h := newEnquireHost(t)
	res, _ := serve(enquiryPost("website", "http://spam.example"))
	if path, _ := location(t, res); path != "/enquire/sent" {
		t.Errorf("redirect = %s", path)
	}
	if h.inserted != 0 || len(h.mails) != 0 {
		t.Errorf("honeypot stored %d, mailed %d", h.inserted, len(h.mails))
	}
}

func TestEnquiryTokenOneUse(t *testing.T) {
	h := newEnquireHost(t)
	// A forged and a too-fresh token go back with no message.
	for name, tok := range map[string]string{"forged": "1700000000000.00", "stale": formToken(bytes.Repeat([]byte{0xab}, 32))} {
		res, _ := serve(enquiryPost("ft", tok))
		if path, q := location(t, res); path != "/enquire" || q.Get("step") != "" {
			t.Errorf("%s: %s?%v", name, path, q)
		}
	}
	// A used token: the host answers false the second time.
	orig := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH used AS (INSERT INTO tb_meta") {
			return `false`, nil
		}
		return orig(c)
	}
	res, _ := serve(enquiryPost())
	if path, q := location(t, res); path != "/enquire" || q.Get("step") != "" {
		t.Errorf("used token: %s?%v", path, q)
	}
	if h.inserted != 0 || len(h.mails) != 0 {
		t.Errorf("stored %d, mailed %d", h.inserted, len(h.mails))
	}
}

func TestEnquiryBadFieldBackWithPrefill(t *testing.T) {
	h := newEnquireHost(t)
	res, _ := serve(enquiryPost("email", "not-an-email"))
	path, q := location(t, res)
	if path != "/enquire" || q.Get("step") != "email" || q.Get("date") != "2027-01-15" || q.Get("party") != "12" || q.Get("time") != "19:30" || q.Get("space") != "the-cellar" {
		t.Errorf("redirect = %s?%v", path, q)
	}
	for _, k := range []string{"notes", "name", "email", "phone", "occasion", "budget", "ft"} {
		if q.Has(k) {
			t.Errorf("the redirect carries %s", k)
		}
	}
	if h.inserted != 0 || len(h.mails) != 0 {
		t.Error("a bad form stored or mailed")
	}
	for field, kv := range map[string][]string{
		"date": {"date", "2020-01-01"}, "party": {"party", "0"}, "space": {"space", "nope"}, "occasion": {"occasion", strings.Repeat("x", 81)},
		"budget": {"budget", strings.Repeat("x", 41)}, "notes": {"notes", strings.Repeat("x", 1001)}, "name": {"name", ""}, "phone": {"phone", "abc"},
	} {
		res, _ := serve(enquiryPost(kv...))
		if _, q := location(t, res); q.Get("step") != field {
			t.Errorf("%s: step = %q", field, q.Get("step"))
		}
	}
}

func TestEnquiryCapsGoBackWithMessage(t *testing.T) {
	h := newEnquireHost(t)
	for outcome, step := range map[string]string{"limit": "limit", "busy": "busy"} {
		h.outcome = outcome
		res, _ := serve(enquiryPost())
		if path, q := location(t, res); path != "/enquire" || q.Get("step") != step {
			t.Errorf("%s: %s?%v", outcome, path, q)
		}
	}
	if len(h.mails) != 0 {
		t.Error("a refused enquiry sent mail")
	}
}

func TestEnquiryRefusesOriginAndType(t *testing.T) {
	newEnquireHost(t)
	req := enquiryPost()
	req.Headers["origin"] = "https://evil.example"
	if res, _ := serve(req); res.Status != http.StatusForbidden {
		t.Errorf("foreign origin = %d", res.Status)
	}
	req = enquiryPost()
	req.Headers["content-type"] = "application/json"
	if res, _ := serve(req); res.Status != http.StatusUnsupportedMediaType {
		t.Errorf("json = %d", res.Status)
	}
}

func TestEnquiryLogsNoPII(t *testing.T) {
	h := newEnquireHost(t)
	h.mailErr = func(int) error {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "cannot reach ada@example.com Ada Lovelace"}
	}
	serve(enquiryPost())
	serve(enquiryPost("email", "bad"))
	if len(h.logs) == 0 {
		t.Fatal("a mail failure must be logged")
	}
	for _, l := range h.logs {
		for _, bad := range []string{"ada", "Ada", "Lovelace", "example.com", "Secret", "912"} {
			if strings.Contains(l, bad) {
				t.Errorf("log line %q holds %q", l, bad)
			}
		}
	}
}
