package main

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// alertMail records mail.send over whatever host is installed.
type alertMail struct {
	sent    []outMail
	sendErr func(n int) error
}

func recordMail(t *testing.T) *alertMail {
	m := &alertMail{}
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnMailSend {
			return inner(fn, args, out)
		}
		a, _ := args.(map[string]any)
		for k := range a {
			if k != "to" && k != "subject" && k != "text" && k != "html" && k != "headers" && k != "private" {
				t.Errorf("mail.send got the key %q", k)
			}
		}
		if p, ok := a["private"].(bool); !ok || !p {
			t.Errorf("mail.send to %v without private: %v", a["to"], a["private"])
		}
		to, _ := a["to"].([]string)
		subject, _ := a["subject"].(string)
		text, _ := a["text"].(string)
		html, _ := a["html"].(string)
		m.sent = append(m.sent, outMail{To: to[0], Subject: subject, Text: text, HTML: html})
		if m.sendErr != nil {
			return m.sendErr(len(m.sent))
		}
		return nil
	}
	return m
}

// signedField is a valid s field for a search of "/entries-page".
func signedField(t *testing.T, iatAgo int64) string {
	t.Helper()
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	f := alertFilters{V: alertSnapshotV, Path: "/entries-page", Title: "2+ bed", Filters: []alertFilter{}, Fixed: map[string][]any{}, Q: map[string]string{}, IAT: now().Unix() - iatAgo}
	raw, _ := json.Marshal(f)
	return signFilters(key, raw)
}

func signupReq(email, s, addr, net string) sdk.HTTPRequest {
	v := url.Values{"email": {email}, "frequency": {"daily"}, "s": {s}}
	return sdk.HTTPRequest{Method: "POST", Path: "/alerts", Pattern: "/alerts", Body: v.Encode(), AddrKey: addr, NetKey: net}
}

func originHost(t *testing.T) *fakeHost {
	h := newFakeHost(t)
	h.siteInfo = `{"title":"Example Homes"}`
	h.entities = func(fn string, args map[string]any) (string, error) {
		return `{"id":"p1","url":"https://shop.example/alerts"}`, nil
	}
	return h
}

func location(t *testing.T, r sdk.HTTPResponse) string {
	t.Helper()
	if r.Status != 303 {
		t.Fatalf("status %d body %q, want 303", r.Status, r.Body)
	}
	return r.Headers["Location"]
}

func TestSignupForgedFieldIs400(t *testing.T) {
	h := originHost(t)
	good := signedField(t, 0)
	for name, s := range map[string]string{
		"flipped": good[:len(good)-1] + flip(good[len(good)-1]), "empty": "", "no mac": strings.Split(good, ".")[0],
		"old":  signedField(t, 25*3600),
		"junk": "a.b",
	} {
		if r := serveAlertSignup(signupReq("a@example.com", s, "ak", "nk")); r.Status != 400 {
			t.Errorf("%s: status %d", name, r.Status)
		}
	}
	for _, c := range h.dbCalls() {
		t.Errorf("a refused form reached the database: %.60s", c.sql)
	}
}

func TestSignupBadEmailMakesNoRow(t *testing.T) {
	h := originHost(t)
	mm := recordMail(t)
	r := serveAlertSignup(signupReq("not an email", signedField(t, 0), "ak", "nk"))
	if loc := location(t, r); loc != "/alerts?t=sent#lst-alerts-message" {
		t.Errorf("location %q", loc)
	}
	if len(h.dbCalls()) != 0 || len(mm.sent) != 0 {
		t.Error("a bad email stored or sent something")
	}
}

func TestSignupWithoutSiteAddressIsNoAddress(t *testing.T) {
	h := newFakeHost(t) // entities.get fails
	mm := recordMail(t)
	r := serveAlertSignup(signupReq("a@example.com", signedField(t, 0), "ak", "nk"))
	if loc := location(t, r); loc != "/alerts?t=no_address#lst-alerts-message" {
		t.Errorf("location %q", loc)
	}
	if len(h.dbCalls()) != 0 || len(mm.sent) != 0 {
		t.Error("no origin: nothing may be stored or sent")
	}
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "site address") || strings.Contains(h.logs[0], "a@example.com") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestSignupStoresHashedKeysOnly(t *testing.T) {
	h := originHost(t)
	recordMail(t)
	withQuota(t, 360)
	serveAlertSignup(signupReq("a@example.com", signedField(t, 0), "ADDR-KEY", "NET-KEY"))
	for _, c := range h.dbCalls() {
		for _, a := range c.args {
			if s, _ := a.(string); strings.Contains(s, "ADDR-KEY") || strings.Contains(s, "NET-KEY") {
				t.Errorf("a raw key reached the database: %.60s", c.sql)
			}
		}
		assertGuardWords(t, c.sql)
	}
}

func TestSignupPostRouteIsPublic(t *testing.T) {
	originHost(t)
	recordMail(t)
	withQuota(t, 360)
	r, err := serve(signupReq("a@example.com", signedField(t, 0), "", ""))
	if err != nil || r.Status != 303 {
		t.Fatalf("%v %+v", err, r)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

func flip(c byte) string {
	if c == '0' {
		return "1"
	}
	return "0"
}

func TestSignupRedirectUsesRememberedAlertsPage(t *testing.T) {
	h := originHost(t)
	h.kv[keyAlertsPage] = json.RawMessage(`"/job-alerts"`)
	r := serveAlertSignup(signupReq("not an email", signedField(t, 0), "ak", "nk"))
	if loc := location(t, r); loc != "/job-alerts?t=sent#lst-alerts-message" {
		t.Errorf("location %q", loc)
	}
}

func TestAlertsBackHonoursOwnerPath(t *testing.T) {
	h := newFakeHost(t)
	h.kv[keyAlertsPage] = json.RawMessage(`"/job-alerts"`)
	s := defaultSettings()
	s.AlertsPath = "/x"
	if loc := location(t, alertsBack(s, "sent")); loc != "/x?t=sent" {
		t.Errorf("location %q", loc)
	}
}
