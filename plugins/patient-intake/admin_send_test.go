package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const sendJSON = `{"form":"first-visit","email":"jane@example.com","name":"Jane Smith"}`

// sendHost answers the form lookup and the send statement; failSend, when
// set, makes the send statement fail with a host error that names the email.
func sendHost(t *testing.T, origin string, failSend bool) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "pti_form_versions v"):
			return `{"form":4,"form_version":2,"status":"live","slug":"first-visit","definition":{"version":1,"steps":[]},"title":"Secret title"}`, nil
		case strings.Contains(c.sql, "FROM pti_meta"):
			raw := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("k", personKeyLen)))
			sealed, err := sealValue(personKeyContext, raw)
			return `{"v":"` + sealed + `"}`, err
		case strings.Contains(c.sql, "INSERT INTO pti_mail_queue"):
			if failSend {
				return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: jane@example.com"}
			}
			return `{"response":9}`, nil
		}
		return "null", nil
	}
	old := siteOrigin
	siteOrigin = func() string { return origin }
	t.Cleanup(func() { siteOrigin = old })
	return h
}

// sendCalls is the arguments of every send statement the host saw.
func sendCalls(h *fakeHost) [][]any {
	var out [][]any
	for _, c := range h.calls {
		if strings.Contains(c.sql, "INSERT INTO pti_mail_queue") {
			out = append(out, c.args)
		}
	}
	return out
}

func TestSendRefusals(t *testing.T) {
	h := sendHost(t, "https://site.example", false)
	for name, u := range map[string]*sdk.HTTPUser{"viewer": {ID: "u-v", Role: "viewer"}, "nobody": nil} {
		if code, _ := adminSend(t, http.MethodPost, "/admin/send", "", u, sendJSON); code != http.StatusForbidden {
			t.Errorf("send as %s = %d, want 403", name, code)
		}
	}
	for name, body := range map[string]string{
		"unknown key": `{"form":"first-visit","email":"jane@example.com","name":"Jane","x":1}`,
		"bad email":   `{"form":"first-visit","email":"jane","name":"Jane"}`,
		"no name":     `{"form":"first-visit","email":"jane@example.com","name":"  "}`,
		"bad slug":    `{"form":"No Way","email":"jane@example.com","name":"Jane"}`,
		"trailing":    sendJSON + `{}`,
	} {
		if code, _ := adminSend(t, http.MethodPost, "/admin/send", "", asEditor, body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if len(sendCalls(h)) != 0 {
		t.Error("a refused send reached the queue")
	}
}

func TestSendNoLiveFormOrOrigin(t *testing.T) {
	h := sendHost(t, "https://site.example", false)
	h.answer = func(c call) (string, error) { return "null", nil }
	if code, _ := adminSend(t, http.MethodPost, "/admin/send", "", asOwner, sendJSON); code != http.StatusNotFound {
		t.Errorf("unknown form = %d, want 404", code)
	}
	h = sendHost(t, "", false)
	if code, body := adminSend(t, http.MethodPost, "/admin/send", "", asOwner, sendJSON); code != http.StatusConflict || body["error"] != "Set the site address first" {
		t.Errorf("no origin = %d %v, want 409", code, body)
	}
	if len(sendCalls(h)) != 0 {
		t.Error("a send without an origin reached the queue")
	}
}

func TestSendQueuesTheMail(t *testing.T) {
	h := sendHost(t, "https://site.example", false)
	code, body := adminSend(t, http.MethodPost, "/admin/send", "", asEditor, sendJSON)
	if code != http.StatusOK || body["ok"] != true || body["expires"] == "" {
		t.Fatalf("send = %d %v", code, body)
	}
	raw, _ := json.Marshal(body)
	calls := sendCalls(h)
	if len(calls) != 1 {
		t.Fatalf("%d send statements, want 1", len(calls))
	}
	a := calls[0]
	subject, mail := a[8].(string), a[9].(string)
	for _, bad := range []string{"Jane", "Smith", "first-visit", "Secret", "jane@"} {
		if strings.Contains(subject, bad) {
			t.Errorf("subject %q holds %q", subject, bad)
		}
	}
	i := strings.Index(mail, "https://site.example/intake?t=")
	if i < 0 {
		t.Fatalf("mail body has no link: %q", mail)
	}
	rest := mail[i+len("https://site.example/intake?t="):]
	tok := rest[:strings.IndexAny(rest, "\n ")]
	if a[6] != tokenHash(tok) || strings.Contains(string(raw), tok) {
		t.Error("the stored hash is not the token's, or the reply carries the token")
	}
	if strings.Contains(string(raw), "https://") || a[3] != "jane@example.com" {
		t.Errorf("reply %s or recipient %v", raw, a[3])
	}
}

func TestSendLogsNeitherEmailNorToken(t *testing.T) {
	h := sendHost(t, "https://site.example", true)
	if code, _ := adminSend(t, http.MethodPost, "/admin/send", "", asOwner, sendJSON); code != http.StatusServiceUnavailable {
		t.Fatalf("failed send = %d, want 503", code)
	}
	tok := ""
	for _, a := range sendCalls(h) {
		mail := a[9].(string)
		tok = mail[strings.Index(mail, "t=")+2:]
	}
	if len(h.logs) == 0 || tok == "" {
		t.Fatalf("logs %v, token seen %v", h.logs, tok != "")
	}
	for _, l := range h.logs {
		if strings.Contains(l, "jane") || strings.Contains(l, "Jane") || strings.Contains(l, tok[:20]) {
			t.Errorf("log line %q", l)
		}
	}
}
