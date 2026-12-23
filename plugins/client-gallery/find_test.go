package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const sentLoc = "/galleries?view=sent"

// findFake sets up a fake host whose find list is list (JSON array).
func findFake(t *testing.T, list string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"owner_email":"owner@example.com"}`
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM cg_galleries g") {
			return list, nil
		}
		return "null", nil
	}
	return h
}

func postFind(t *testing.T, body string) sdk.HTTPResponse {
	return publicPost(t, "/find", nil, body, nil, "")
}

const oneGallery = `[{"title":"Spring","entry_url":"https://example.test/g/abc1234567","closes_on":"2030-01-31"}]`

// TestFindSameAnswerKnownAndUnknown checks the whole response is identical for a known and an unknown address, and only the known one gets mail.
func TestFindSameAnswerKnownAndUnknown(t *testing.T) {
	h := findFake(t, oneGallery)
	known := postFind(t, "email=Me%40Example.com")
	if known.Status != 303 || known.Headers["Location"] != sentLoc || len(known.SetCookies) != 0 {
		t.Fatalf("known = %+v", known)
	}
	if h.count(sdk.FnMailSend) != 1 {
		t.Fatalf("mails = %d", h.count(sdk.FnMailSend))
	}
	mail := h.fnCalls(sdk.FnMailSend)[0].raw
	text, _ := mail["text"].(string)
	to, _ := json.Marshal(mail["to"])
	if string(to) != `["me@example.com"]` || mail["subject"] != "Your gallery links" ||
		!strings.Contains(text, "Spring - https://example.test/g/abc1234567 (open until 2030-01-31)") ||
		!strings.Contains(text, "Questions? Write to owner@example.com.") {
		t.Errorf("mail = %v", mail)
	}
	u := findFake(t, `[]`)
	unknown := postFind(t, "email=nobody%40example.com")
	if !reflect.DeepEqual(known, unknown) {
		t.Errorf("answers differ:\n%+v\n%+v", known, unknown)
	}
	if u.count(sdk.FnMailSend) != 0 {
		t.Error("mail sent for an unknown address")
	}
	// Malformed address and bad form: same redirect for the former, no host call.
	n := len(u.calls)
	if bad := postFind(t, "email=nope"); !reflect.DeepEqual(known, bad) || len(u.calls) != n {
		t.Errorf("malformed: %+v, calls %d", bad, len(u.calls)-n)
	}
}

// TestFindLimited checks a second post within the hour (0 rows changed) sends no mail and answers the same.
func TestFindLimited(t *testing.T) {
	h := findFake(t, oneGallery)
	h.execRows = 0
	res := postFind(t, "email=me%40example.com")
	if res.Status != 303 || res.Headers["Location"] != sentLoc {
		t.Fatalf("answer = %+v", res)
	}
	if h.count(sdk.FnMailSend) != 0 || len(h.fnCalls(sdk.FnDBQuery)) != 0 {
		t.Errorf("limited post went on: %d mails, %d queries", h.count(sdk.FnMailSend), len(h.fnCalls(sdk.FnDBQuery)))
	}
	ex := h.fnCalls(sdk.FnDBExec)[0]
	assertGuardWords(t, ex.sql)
	if len(ex.args) != 1 || len(ex.args[0].(string)) != 64 || strings.Contains(ex.args[0].(string), "@") {
		t.Errorf("limit args = %v (want a sha256 hex, not the address)", ex.args)
	}
}

// TestFindQueryKeepsOpenAbsoluteOnly checks the SQL filters relative entry addresses and closed galleries, and caps at 20.
func TestFindQueryKeepsOpenAbsoluteOnly(t *testing.T) {
	h := findFake(t, `[]`)
	postFind(t, "email=me%40example.com")
	q := h.fnCalls(sdk.FnDBQuery)[0]
	assertGuardWords(t, q.sql)
	for _, want := range []string{"entry_url ~ '^https?://'", "closed_at IS NULL", "entry_id IS NOT NULL", "LIMIT 20", "lower(g.client_email)", "cg_visitors"} {
		if !strings.Contains(q.sql, want) {
			t.Errorf("query lacks %q", want)
		}
	}
	if q.args[0] != "me@example.com" {
		t.Errorf("args = %v", q.args)
	}
}

// TestFindMailErrorSameAnswer checks a failing mail host gives the same reply.
func TestFindMailErrorSameAnswer(t *testing.T) {
	h := findFake(t, oneGallery)
	h.mailErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "smtp down"}
	res := postFind(t, "email=me%40example.com")
	if res.Status != 303 || res.Headers["Location"] != sentLoc || res.Body != "" {
		t.Errorf("answer = %+v", res)
	}
}

// TestFindWithoutOwnerEmail checks the mail has no questions line when the setting is empty.
func TestFindWithoutOwnerEmail(t *testing.T) {
	text := findMailText([]foundGallery{{Title: "A", EntryURL: "https://x.test/g/a"}}, "")
	if strings.Contains(text, "Questions") || strings.Contains(text, "open until") {
		t.Errorf("text = %q", text)
	}
}

// TestFindBadForm checks a wrong content type is refused without a host call.
func TestFindBadForm(t *testing.T) {
	h := newFakeHost(t)
	res, _ := serve(sdk.HTTPRequest{Method: "POST", Pattern: "/find", Body: "email=a%40b.co"})
	if res.Status != 415 {
		t.Errorf("status = %d", res.Status)
	}
	h.noCalls()
}
