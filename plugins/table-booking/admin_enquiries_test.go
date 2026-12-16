package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	enquiriesPattern    = "/admin/enquiries"
	enquiryReplyPattern = "/admin/enquiries/{id}/reply"
	enquiryStatusPatt   = "/admin/enquiries/{id}/status"
)

var enquiryOne = map[string]string{"id": "5"}

// enquiryAnswers answers the statements of the enquiry routes with a found,
// open enquiry.
func enquiryAnswers(c call) (string, error) {
	switch {
	case strings.Contains(c.sql, "FROM tb_enquiries WHERE id = $1::bigint AND anonymised_at IS NULL), '{}'"):
		return `{"email":"ada@example.com","day":"2027-01-15","replies":0}`, nil
	case strings.Contains(c.sql, "'status', (SELECT status FROM u)"):
		return `{"n":1,"status":"replied"}`, nil
	case strings.Contains(c.sql, "'booked', (SELECT count(*) FROM u)"):
		return `{"found":true,"open":true,"area_ok":true,"booked":1,"hold":1}`, nil
	case strings.Contains(c.sql, "'lost', (SELECT count(*) FROM u)"):
		return `{"found":true,"lost":1,"released":1}`, nil
	}
	return `{"enquiries":[],"lost_this_month":0,"areas":[]}`, nil
}

func TestEnquiryStaffRoles(t *testing.T) {
	h := newFakeHost(t)
	h.answer = enquiryAnswers
	if code, _ := adminGet(t, enquiriesPattern, asEditor, nil); code != http.StatusOK {
		t.Errorf("editor list got %d", code)
	}
	if code, body := adminPost(t, enquiryReplyPattern, enquiryOne, asEditor, `{"text":"Hello"}`); code != http.StatusOK || body["status"] != "replied" {
		t.Errorf("editor reply got %d %v", code, body)
	}
	if code, body := adminPost(t, enquiryStatusPatt, enquiryOne, asEditor, `{"status":"booked"}`); code != http.StatusOK || body["status"] != "booked" || body["hold"] != true {
		t.Errorf("editor book got %d %v", code, body)
	}
	if code, body := adminPost(t, enquiryStatusPatt, enquiryOne, asEditor, `{"status":"lost"}`); code != http.StatusOK || body["status"] != "lost" {
		t.Errorf("editor lose got %d %v", code, body)
	}
	before := len(h.calls)
	for _, u := range []*sdk.HTTPUser{nil, {ID: "v", Role: "viewer"}} {
		if code, _ := adminGet(t, enquiriesPattern, u, nil); code != http.StatusForbidden {
			t.Errorf("%v list got %d", u, code)
		}
		if code, _ := adminPost(t, enquiryReplyPattern, enquiryOne, u, `{"text":"Hello"}`); code != http.StatusForbidden {
			t.Errorf("%v reply got %d", u, code)
		}
		if code, _ := adminPost(t, enquiryStatusPatt, enquiryOne, u, `{"status":"lost"}`); code != http.StatusForbidden {
			t.Errorf("%v status got %d", u, code)
		}
	}
	if len(h.calls) != before {
		t.Errorf("%d database calls for refused requests", len(h.calls)-before)
	}
}

func TestReplyMailFailsNothingStored(t *testing.T) {
	h := newFakeHost(t)
	h.answer = enquiryAnswers
	h.mailErr = func(int) error { return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "mail down"} }
	code, _ := adminPost(t, enquiryReplyPattern, enquiryOne, asOwner, `{"text":"Hello"}`)
	if code != http.StatusBadGateway {
		t.Fatalf("got %d, want 502", code)
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "UPDATE tb_enquiries") {
			t.Errorf("a reply was stored after the mail failed")
		}
	}
	for _, l := range h.logs {
		if strings.Contains(l, "Hello") || strings.Contains(l, "mail down") {
			t.Errorf("log line holds text: %q", l)
		}
	}
}

func TestReplyBodyStrict(t *testing.T) {
	h := newFakeHost(t)
	h.answer = enquiryAnswers
	for _, body := range []string{`{"text":"Hi","extra":1}`, `{"text":""}`, `{"text":"  \n "}`, `{}`, `{"text":"a\u0007b"}`,
		`{"text":"` + strings.Repeat("x", maxReplyRunes+1) + `"}`, `[]`} {
		if code, _ := adminPost(t, enquiryReplyPattern, enquiryOne, asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%.40q got %d", body, code)
		}
	}
	if len(h.mails) != 0 || len(h.calls) != 0 {
		t.Errorf("%d mails, %d calls for refused bodies", len(h.mails), len(h.calls))
	}
	if code, _ := adminPost(t, enquiryReplyPattern, enquiryOne, asOwner, `{"text":"Line one\nLine two"}`); code != http.StatusOK {
		t.Errorf("a multi-line text got %d", code)
	}
	if len(h.mails) != 1 || !strings.HasPrefix(h.mails[0].Subject, "Re: your enquiry for 15 January 2027") {
		t.Errorf("mails = %+v", h.mails)
	}
}

func TestEnquiryStatusRefusals(t *testing.T) {
	h := newFakeHost(t)
	h.answer = enquiryAnswers
	for _, body := range []string{`{"status":"replied"}`, `{"status":"booked","x":1}`, `{"status":"booked","refund":true}`, `{"status":"booked","area_id":-1}`, `{}`} {
		if code, _ := adminPost(t, enquiryStatusPatt, enquiryOne, asOwner, body); code != http.StatusBadRequest {
			t.Errorf("%s got %d", body, code)
		}
	}
	if code, _ := adminPost(t, enquiryStatusPatt, enquiryOne, asEditor, `{"status":"lost","refund":true}`); code != http.StatusForbidden {
		t.Errorf("an editor's refund got %d", code)
	}
	if code, _ := adminPost(t, enquiryStatusPatt, map[string]string{"id": "x"}, asOwner, `{"status":"lost"}`); code != http.StatusNotFound {
		t.Errorf("bad id got %d", code)
	}
}
