package main

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func reportForm() url.Values {
	return url.Values{"review": {"7"}, "target": {"review"}, "reason": {"fake"}, "details": {"Not a customer."}, "email": {"Pat@Example.com"}}
}

func reportPost(v url.Values) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Path: "/p/listings/r/report", Pattern: "/r/report", Body: v.Encode(), AddrKey: "a1", NetKey: "n1",
		Headers: map[string]string{"origin": "https://shop.example"}}
}

const reportSID = "5555555555555555555555555555555555555555555555555555555555555555"

// reportHost is a fake host with one published review of the entry "e1", a
// known site address, a recording mailer and, with a sid cookie, one signed-in
// contributor who manages that entry.
func reportHost(t *testing.T) *mailHost {
	h := reviewHost(t)
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM lst_sessions"):
			return `{"id":3,"email":"Mgr@Example.com"}`, nil
		case strings.Contains(c.sql, "FROM lst_claims"):
			return `true`, nil
		}
		return `{"entity_id":"e1","name":"Cedar Hall","path":"/places/cedar-hall"}`, nil
	}
	return h
}

func TestReportRefusesBadFormsAndCrossSite(t *testing.T) {
	cases := map[string]func(v url.Values){
		"reason":  func(v url.Values) { v.Set("reason", "annoying") },
		"target":  func(v url.Values) { v.Set("target", "entry") },
		"review":  func(v url.Values) { v.Set("review", "x") },
		"details": func(v url.Values) { v.Set("details", strings.Repeat("x", 1001)) },
		"email":   func(v url.Values) { v.Set("email", "nope") },
	}
	for name, set := range cases {
		h := reportHost(t)
		v := reportForm()
		set(v)
		if r := serveReport(reportPost(v)); r.Status != 400 {
			t.Errorf("%s: status %d, want 400", name, r.Status)
		}
		if countStmts(h, "INSERT INTO lst_review_reports") != 0 || len(h.sent) != 0 {
			t.Errorf("%s: stored or sent something", name)
		}
	}
	h := reportHost(t)
	req := reportPost(reportForm())
	req.Headers = map[string]string{"origin": "https://evil.example"}
	if r := serveReport(req); r.Status != 403 {
		t.Errorf("cross-site: status %d, want 403", r.Status)
	}
	if countStmts(h, "INSERT INTO lst_review_reports") != 0 || len(h.sent) != 0 {
		t.Error("a cross-site report stored or sent something")
	}
}

func TestReportOverTheCapIs429(t *testing.T) {
	h := reportHost(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if a, _ := args.(map[string]any); fn == sdk.FnDBExec && strings.Contains(a["sql"].(string), "lst_review_limits") && out != nil {
			return jsonInto(`{"rows_affected":0}`, out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	if r := serveReport(reportPost(reportForm())); r.Status != 429 {
		t.Errorf("status %d, want 429", r.Status)
	}
	if countStmts(h, "INSERT INTO lst_review_reports") != 0 || len(h.sent) != 0 {
		t.Error("a report over the cap stored or sent something")
	}
}

func TestReportPublicStoresAndMailsTheReporterAndOwner(t *testing.T) {
	h := reportHost(t)
	h.settings = `{"owner_email":"owner@example.com"}`
	r := serveReport(reportPost(reportForm()))
	if r.Status != 200 || !strings.Contains(r.Body, "We received your report.") || strings.Contains(r.Body, "@") {
		t.Fatalf("status %d body %q", r.Status, r.Body)
	}
	if len(h.sent) != 2 || h.sent[0].To != "pat@example.com" || h.sent[1].To != "owner@example.com" {
		t.Fatalf("mails %+v", h.sent)
	}
	if !strings.Contains(h.sent[0].Text, "The site owner decides") {
		t.Errorf("ack text %q", h.sent[0].Text)
	}
	if o := h.sent[1]; strings.Contains(o.Text+o.HTML, "pat@") || strings.Contains(o.Text+o.HTML, "Not a customer") {
		t.Error("the owner mail carries the reporter address or the details")
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "INSERT INTO lst_review_reports") && c.args[3] != false {
			t.Errorf("from_manager = %v, want false", c.args[3])
		}
	}
}

func managerReport(t *testing.T, key []byte, csrf string, origin bool) sdk.HTTPRequest {
	t.Helper()
	v := reportForm()
	v.Del("email")
	v.Set("b", signBack(key, back{P: "/account"}))
	v.Set("c", csrf)
	req := reportPost(v)
	req.Cookies = map[string]string{"sid": reportSID}
	if !origin {
		req.Headers = nil
	}
	return req
}

func TestReportManagerNeedsAValidCSRFFieldElseFollowsThePublicRules(t *testing.T) {
	h := reportHost(t)
	key, _ := hmacSecret()
	// A wrong c and no Origin: the public rules apply and refuse.
	if r := serveReport(managerReport(t, key, "wrong", false)); r.Status != 403 {
		t.Fatalf("status %d, want 403", r.Status)
	}
	// A wrong c with an Origin and no email: the public rules ask for an address.
	if r := serveReport(managerReport(t, key, "wrong", true)); r.Status != 400 {
		t.Fatalf("status %d, want 400", r.Status)
	}
	if countStmts(h, "INSERT INTO lst_review_reports") != 0 {
		t.Fatal("a refused report was stored")
	}
	// A valid c needs no Origin and no email: the manager path.
	r := serveReport(managerReport(t, key, csrfFor(key, tokenHash(reportSID)), false))
	if r.Status != 303 {
		t.Fatalf("status %d, want 303", r.Status)
	}
	if _, v := viewOf(t, key, location(t, r)); v.M != "report_sent" {
		t.Errorf("view %+v", v)
	}
	var found bool
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "INSERT INTO lst_review_reports") {
			found = true
			if c.args[2] != "mgr@example.com" || c.args[3] != true {
				t.Errorf("insert args %v, want the manager address and from_manager true", c.args)
			}
		}
	}
	if !found {
		t.Error("the manager report was not stored")
	}
}
