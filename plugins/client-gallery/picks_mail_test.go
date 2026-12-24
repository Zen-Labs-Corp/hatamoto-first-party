package main

import (
	"errors"
	"sort"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	mailOwner  = "owner@example.com"
	mailClient = "client@example.com"
)

// sentFixture is the list a send answers: a visitor with the client's email.
func sentFixture() map[string]any {
	return map[string]any{
		"gallery": 5, "visitor": 12, "title": "Spring day", "client_name": "Hartley Sam", "client_email": mailClient,
		"visitor_email": mailClient, "sent_at": "2026-08-02T21:14:00Z", "message": "These are our 3.", "count": 3,
		"rows": []map[string]any{
			{"name": "A.jpg", "set": "Ceremony", "note": ""},
			{"name": "B.v2.CR3", "set": "Party", "note": "Warmer?"},
			{"name": "C", "set": "Party", "note": ""},
		},
		"notes": []map[string]any{{"name": "B.v2.CR3", "body": "Warmer?"}},
	}
}

// sendFake answers a successful send of sentFixture for a live session and the given settings.
func sendFake(t *testing.T, settings string) *fakeHost {
	h := pickerFake(t, map[string]any{"visitor": 12}, 0)
	h.settings = settings
	h.siteTitle = "Studio Site"
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlSend:
			return "31", nil
		case sqlSentList:
			return jsonString(sentFixture()), nil
		}
		return inner(c)
	}
	return h
}

// TestSendMailsOwnerAndClient is the A4 check: two mails, one recipient each, plain text only.
func TestSendMailsOwnerAndClient(t *testing.T) {
	h := sendFake(t, `{"owner_email":"`+mailOwner+`"}`)
	if s, loc := sendPost(t, "message=These+are+our+3.", strings.Repeat("3", 64)); s != 303 || loc != sendLoc {
		t.Fatalf("answer %d %q", s, loc)
	}
	mails := h.fnCalls(sdk.FnMailSend)
	if len(mails) != 2 {
		t.Fatalf("%d mails, want 2", len(mails))
	}
	for _, m := range mails {
		keys := []string{}
		for k := range m.raw {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if strings.Join(keys, ",") != "subject,text,to" {
			t.Errorf("mail members = %v", keys)
		}
		to := m.raw["to"].([]any)
		if len(to) != 1 {
			t.Errorf("recipients = %v", to)
		}
		subject := m.raw["subject"].(string)
		if strings.Contains(subject, "Hartley") || strings.Contains(subject, "@") {
			t.Errorf("subject names the client: %q", subject)
		}
	}
	if mails[0].raw["to"].([]any)[0] != mailOwner || mails[1].raw["to"].([]any)[0] != mailClient {
		t.Errorf("recipients = %v then %v", mails[0].raw["to"], mails[1].raw["to"])
	}
	owner := mails[0].raw["text"].(string)
	for _, want := range []string{"A.jpg\nB.v2.CR3\nC", "These are our 3.", "B.v2.CR3: Warmer?", "A OR B.v2 OR C", "Plugins > Client galleries > Spring day > Picks", "2 Aug 2026 21:14 UTC", mailClient + " sent 3 picks"} {
		if !strings.Contains(owner, want) {
			t.Errorf("owner mail lacks %q:\n%s", want, owner)
		}
	}
	client := mails[1].raw["text"].(string)
	for _, want := range []string{"Your 3 picks", "A.jpg\nB.v2.CR3\nC", "Your message: These are our 3.", "Questions? Write to Studio Site at " + mailOwner + "."} {
		if !strings.Contains(client, want) {
			t.Errorf("client mail lacks %q:\n%s", want, client)
		}
	}
	if strings.Contains(client, "OR") && strings.Contains(client, "Filter") {
		t.Error("the client copy holds the owner's filter text")
	}
	logged := 0
	for _, c := range h.calls {
		if c.sql == sqlMailLog {
			logged++
			if c.args[2] != mailKindOwner && c.args[2] != mailKindClient || strings.Contains(jsonString(c.args), "@") {
				t.Errorf("mail log args = %v", c.args)
			}
		}
	}
	if logged != 2 {
		t.Errorf("%d mail log rows, want 2", logged)
	}
}

// TestSendMailFailureKeepsTheSend checks a failing mail changes neither the answer nor the stored send, and the log has no address.
func TestSendMailFailureKeepsTheSend(t *testing.T) {
	h := sendFake(t, `{"owner_email":"`+mailOwner+`"}`)
	h.mailErr = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "quota for " + mailOwner}
	if s, loc := sendPost(t, "message=x", strings.Repeat("3", 64)); s != 303 || loc != sendLoc {
		t.Fatalf("answer %d %q", s, loc)
	}
	if h.count(sdk.FnMailSend) != 2 {
		t.Errorf("%d mail attempts, want 2", h.count(sdk.FnMailSend))
	}
	if len(h.logs) != 2 {
		t.Fatalf("logs = %v", h.logs)
	}
	for _, l := range h.logs {
		if !strings.HasPrefix(l, "client-gallery picks mail failed: ") || strings.Contains(l, "@") || strings.Contains(l, "quota") {
			t.Errorf("log line %q", l)
		}
	}
	for _, c := range h.calls {
		if c.sql == sqlMailLog {
			t.Error("a failed mail was logged as sent")
		}
	}
}

// TestSendMailWithoutOwnerAddress checks the client still gets a copy, with a warning and no Questions line.
func TestSendMailWithoutOwnerAddress(t *testing.T) {
	h := sendFake(t, `{}`)
	sendPost(t, "message=x", strings.Repeat("3", 64))
	mails := h.fnCalls(sdk.FnMailSend)
	if len(mails) != 1 || mails[0].raw["to"].([]any)[0] != mailClient {
		t.Fatalf("mails = %+v", mails)
	}
	if strings.Contains(mails[0].raw["text"].(string), "Questions?") {
		t.Error("a Questions line without an owner address")
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "no owner address") {
		t.Errorf("logs = %v", h.logs)
	}
}

// TestClientMailText checks the Questions line with and without a site title, and the fallback to the client's address of the gallery.
func TestClientMailText(t *testing.T) {
	var s sentList
	s.Count, s.Title, s.SentAt = 1, "T", "bad time"
	s.Rows = []pickRow{{Name: "A.jpg"}}
	if got := clientMailText(s, "", mailOwner); !strings.Contains(got, "\nQuestions? Write to "+mailOwner+".\n") || !strings.Contains(got, "bad time") {
		t.Errorf("no site title:\n%s", got)
	}
	if got := clientMailText(s, "Site", ""); strings.Contains(got, "Questions?") {
		t.Errorf("no owner address:\n%s", got)
	}
	if strings.Contains(clientMailText(s, "", ""), "Notes:") || strings.Contains(clientMailText(s, "", ""), "Your message") {
		t.Error("empty parts are printed")
	}

	// Password and link visitors have no email: the client copy goes to the gallery's client address.
	h := sendFake(t, `{"owner_email":"`+mailOwner+`"}`)
	fixture := sentFixture()
	fixture["visitor_email"] = nil
	fixture["client_email"] = "family@example.com"
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlSentList {
			return jsonString(fixture), nil
		}
		return inner(c)
	}
	sendPost(t, "message=x", strings.Repeat("3", 64))
	mails := h.fnCalls(sdk.FnMailSend)
	if len(mails) != 2 || mails[1].raw["to"].([]any)[0] != "family@example.com" {
		t.Errorf("mails = %+v", mails)
	}
	if !strings.Contains(mails[0].raw["text"].(string), "Hartley Sam sent 3 picks") {
		t.Errorf("owner mail = %s", mails[0].raw["text"])
	}

	// site.info failing only drops the site title.
	h = sendFake(t, `{"owner_email":"`+mailOwner+`"}`)
	h.siteErr = errors.New("denied")
	sendPost(t, "message=x", strings.Repeat("3", 64))
	mails = h.fnCalls(sdk.FnMailSend)
	if len(mails) != 2 || !strings.Contains(mails[1].raw["text"].(string), "Questions? Write to "+mailOwner+".") {
		t.Errorf("without site title: %+v", mails)
	}
}
