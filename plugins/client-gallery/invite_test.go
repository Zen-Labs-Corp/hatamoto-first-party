package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestInviteSQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlInviteGallery, sqlInvited, sqlMailLogKind} {
		assertGuardWords(t, q)
	}
}

// inviteFake answers sqlInviteGallery with g merged over an open gallery that can be invited.
func inviteFake(t *testing.T, g map[string]any) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"owner_email":"owner@example.com"}`
	h.siteTitle = "Studio"
	row := map[string]any{"title": "Smith wedding", "client_email": "Client@Example.com", "entry_id": "e1",
		"entry_url": "https://studio.example/gallery/smith", "access": "password", "password_hash": nil, "closes_on": "2027-06-14", "closed": false}
	for k, v := range g {
		row[k] = v
	}
	h.answer = func(c call) (string, error) {
		if c.sql == sqlInviteGallery {
			b, _ := json.Marshal(row)
			return string(b), nil
		}
		return "null", nil
	}
	return h
}

func invitePost(id, body string, user *sdk.HTTPUser) sdk.HTTPRequest {
	r := picksAdminReq("POST", "/admin/galleries/{id}/invite", id, user)
	r.Body = body
	return r
}

// TestInviteRefusals checks no user, a bad body, and each state that cannot be invited sends no mail.
func TestInviteRefusals(t *testing.T) {
	h := newFakeHost(t)
	if res, _ := serve(invitePost("3", `{}`, nil)); res.Status != http.StatusForbidden {
		t.Errorf("no user = %d", res.Status)
	}
	h.noCalls()
	if res, _ := serve(invitePost("x", `{}`, asOwner)); res.Status != http.StatusNotFound {
		t.Errorf("bad id = %d", res.Status)
	}
	for _, body := range []string{`{`, `{"other":1}`, `{} {}`} {
		if res, _ := serve(invitePost("3", body, asOwner)); res.Status != http.StatusBadRequest {
			t.Errorf("body %q = %d", body, res.Status)
		}
	}
	h.noCalls()
	cases := map[string]map[string]any{
		"closed":     {"closed": true},
		"no email":   {"client_email": ""},
		"bad email":  {"client_email": "nobody"},
		"no entry":   {"entry_id": nil},
		"relative":   {"entry_url": "/gallery/smith"},
		"no address": {"entry_url": ""},
	}
	for name, g := range cases {
		h := inviteFake(t, g)
		h.entities = func(string, map[string]any) (string, error) { return `{"url":"/g/x"}`, nil }
		if res, _ := serve(invitePost("3", `{}`, asEditor)); res.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s = %d", name, res.Status)
		}
		if len(h.mails()) != 0 {
			t.Errorf("%s sent a mail", name)
		}
	}
	h = inviteFake(t, nil)
	h.answer = func(call) (string, error) { return "null", nil }
	if res, _ := serve(invitePost("3", `{}`, asOwner)); res.Status != http.StatusNotFound {
		t.Errorf("unknown gallery = %d", res.Status)
	}
}

// TestInvitePassword checks the password goes in only when ticked and right (ISC-7).
func TestInvitePassword(t *testing.T) {
	hash, err := hashSecret("Sunny day 42")
	if err != nil {
		t.Fatal(err)
	}
	g := map[string]any{"password_hash": hash}
	h := inviteFake(t, g)
	for _, body := range []string{`{"include_password":true,"password":"wrong one 99"}`, `{"include_password":true}`} {
		if res, _ := serve(invitePost("3", body, asOwner)); res.Status != http.StatusUnprocessableEntity || len(h.mails()) != 0 {
			t.Errorf("%s = %d, mails %d", body, res.Status, len(h.mails()))
		}
	}
	if res, _ := serve(invitePost("3", `{"include_password":true,"password":"Sunny day 42"}`, asOwner)); res.Status != http.StatusOK {
		t.Fatalf("right password = %d", res.Status)
	}
	if m := h.mails(); len(m) != 1 || !strings.Contains(m[0]["text"].(string), "Password: Sunny day 42\n") {
		t.Errorf("mails = %v", h.mails())
	}
	h = inviteFake(t, g)
	serve(invitePost("3", `{"password":"Sunny day 42"}`, asOwner))
	if m := h.mails(); len(m) != 1 || strings.Contains(m[0]["text"].(string), "Password:") {
		t.Errorf("unticked mail = %v", h.mails())
	}
	h = inviteFake(t, map[string]any{"access": "link"})
	if res, _ := serve(invitePost("3", `{"include_password":true,"password":"Sunny day 42"}`, asOwner)); res.Status != http.StatusUnprocessableEntity {
		t.Errorf("password on a link gallery = %d", res.Status)
	}
}

// TestInviteSends checks the mail, the invited time and the log row hold no address (ISC-7, ISC-A-2).
func TestInviteSends(t *testing.T) {
	h := inviteFake(t, nil)
	code, body := adminRequest(t, invitePost("3", `{}`, asOwner))
	if code != http.StatusOK || body["ok"] != true || body["invited_at"] == nil {
		t.Fatalf("invite = %d %v", code, body)
	}
	m := h.mails()
	if len(m) != 1 || m[0]["subject"] != "Your gallery: Smith wedding" || m[0]["headers"] != nil {
		t.Fatalf("mails = %v", m)
	}
	want := "Your gallery is ready. Open it: https://studio.example/gallery/smith\nOpen until 14 June 2027.\n\nQuestions? Write to Studio at owner@example.com.\n"
	if m[0]["text"] != want {
		t.Errorf("text = %q", m[0]["text"])
	}
	var invited, logged *call
	for _, c := range h.fnCalls(sdk.FnDBExec) {
		c := c
		switch c.sql {
		case sqlInvited:
			invited = &c
		case sqlMailLogKind:
			logged = &c
		}
	}
	if invited == nil || logged == nil {
		t.Fatalf("calls = %+v", h.calls)
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(logged.args[3].(string)) || logged.args[2] != mailKindInvite || logged.args[1] != float64(0) {
		t.Errorf("log args = %v", logged.args)
	}
	for _, c := range h.calls {
		if c.fn != sdk.FnMailSend && strings.Contains(strings.ToLower(string(mustJSON(c.raw))), "client@example.com") {
			t.Errorf("address stored or logged in %s", c.fn)
		}
	}
	for _, l := range h.logs {
		if strings.Contains(l, "@") {
			t.Errorf("log holds an address: %q", l)
		}
	}
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

// TestInviteMailFailures checks the answers for a refused or failed mail and that nothing is recorded.
func TestInviteMailFailures(t *testing.T) {
	for code, want := range map[string]int{sdk.ErrRateLimited: http.StatusTooManyRequests, sdk.ErrUnavailable: http.StatusServiceUnavailable} {
		h := inviteFake(t, nil)
		h.mailErr = &sdk.HostError{Code: code, Message: "host detail"}
		res, _ := serve(invitePost("3", `{}`, asOwner))
		if res.Status != want || strings.Contains(res.Body, "host detail") {
			t.Errorf("%s = %d %s", code, res.Status, res.Body)
		}
		if len(h.fnCalls(sdk.FnDBExec)) != 0 {
			t.Errorf("%s recorded: %+v", code, h.calls)
		}
		if len(h.logs) != 1 || strings.Contains(h.logs[0], "host detail") || !strings.Contains(h.logs[0], code) {
			t.Errorf("%s logs = %v", code, h.logs)
		}
	}
}

func TestGalleryOrigin(t *testing.T) {
	for in, want := range map[string]string{"https://a.example/x/y?q=1": "https://a.example", "http://a.example:8080/": "http://a.example:8080",
		"/x": "", "": "", "ftp://a.example/": "", "https:///x": ""} {
		if got := galleryOrigin(in); got != want {
			t.Errorf("galleryOrigin(%q) = %q, want %q", in, got, want)
		}
	}
	if mailFooter("", "") != "" || mailFooter("", "o@example.com") != "\nQuestions? Write to o@example.com.\n" {
		t.Error("footer")
	}
}

// TestInviteRefreshesRelativeEntryURL checks a gallery stored without a site address gets its address re-derived.
func TestInviteRefreshesRelativeEntryURL(t *testing.T) {
	h := inviteFake(t, map[string]any{"entry_url": nil})
	if res, _ := serve(invitePost("3", `{}`, asOwner)); res.Status != http.StatusOK {
		t.Fatalf("invite = %d", res.Status)
	}
	if len(h.fnCalls(sdk.FnEntitiesUpdate)) != 1 || len(dbSQL(h, "UPDATE cg_galleries SET entry_url")) != 1 {
		t.Errorf("calls: %+v", h.calls)
	}
	if m := h.mails(); len(m) != 1 || !strings.Contains(m[0]["text"].(string), "Open it: https://example.test/g/") {
		t.Errorf("mails = %v", m)
	}
	h = inviteFake(t, map[string]any{"entry_url": nil})
	h.entities = func(string, map[string]any) (string, error) { return `{"url":"/g/x"}`, nil }
	if res, _ := serve(invitePost("3", `{}`, asOwner)); res.Status != http.StatusUnprocessableEntity || len(h.mails()) != 0 {
		t.Errorf("still relative = %d", res.Status)
	}
}
