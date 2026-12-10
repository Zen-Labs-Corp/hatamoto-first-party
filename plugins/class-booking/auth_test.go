package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const testKeyCell = `"abababababababababababababababababababababababababababababababab"`

// authAnswers answers the statements of the auth store with plausible cells.
func authAnswers(lastUsed time.Time) func(c call) (string, error) {
	return func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM cb_meta"):
			return testKeyCell, nil
		case strings.Contains(c.sql, "INSERT INTO cb_signin_tokens"):
			return `7`, nil
		case strings.Contains(c.sql, "DELETE FROM cb_signin_tokens"):
			return `{"ok":true,"next":"/account"}`, nil
		case strings.Contains(c.sql, "FROM cb_auth_sessions a JOIN"):
			return fmt.Sprintf(`{"id":3,"customer_id":5,"email":"a@example.test","name":"","last_used_at":%q}`, lastUsed.Format(time.RFC3339)), nil
		case strings.Contains(c.sql, "INSERT INTO cb_rate_counters"):
			return `1`, nil
		}
		return "null", nil
	}
}

func TestAuthStoresHashesOnly(t *testing.T) {
	h := newFakeHost(t)
	h.answer = authAnswers(now().Add(-2 * time.Hour))
	withBookHost(t)

	link, err := requestLink("a@example.test", "/account", 30)
	if err != nil {
		t.Fatal(err)
	}
	session, _, ok, err := verifyLink(link)
	if err != nil || !ok {
		t.Fatalf("verifyLink: %v %v", ok, err)
	}
	if _, _, err := currentSession(session); err != nil {
		t.Fatal(err)
	}
	if err := endSession(session); err != nil {
		t.Fatal(err)
	}
	if !signinAllowed("a@example.test", 3) {
		t.Fatal("signinAllowed = false")
	}
	if len(h.calls) < 6 {
		t.Fatalf("only %d calls recorded", len(h.calls))
	}
	for _, c := range h.calls {
		b, _ := json.Marshal(c.args)
		for _, secret := range []string{link, session} {
			if strings.Contains(string(b), secret) || strings.Contains(c.sql, secret) {
				t.Errorf("a raw token reached the database: %.60s", c.sql)
			}
		}
		if strings.Contains(c.sql, "cb_rate_counters") && strings.Contains(string(b), "example.test") {
			t.Errorf("an address reached the rate counters")
		}
	}
	stored := false
	for _, c := range h.calls {
		if strings.Contains(c.sql, "INSERT INTO cb_signin_tokens") {
			stored = true
			if c.args[1] != hashToken(link) {
				t.Errorf("the link is stored as %v, want its hash", c.args[1])
			}
		}
	}
	if !stored {
		t.Error("no INSERT INTO cb_signin_tokens recorded")
	}
}

func TestSessionCookieShape(t *testing.T) {
	c := sessionCookie("abc")
	if c.Name != "s" || c.Value != "abc" || c.MaxAge != 30*24*3600 || c.Path != "/" {
		t.Errorf("sessionCookie = %+v", c)
	}
	c = clearSessionCookie()
	if c.Name != "s" || c.Value != "" || c.MaxAge != 1 || c.Path != "/" {
		t.Errorf("clearSessionCookie = %+v", c)
	}
}

func TestCurrentSessionRejectsLongCookie(t *testing.T) {
	h := newFakeHost(t)
	for _, cookie := range []string{"", strings.Repeat("a", 129)} {
		s, cookies, err := currentSession(cookie)
		if s != nil || cookies != nil || err != nil {
			t.Errorf("currentSession(%d bytes) = %v %v %v", len(cookie), s, cookies, err)
		}
	}
	if err := endSession(strings.Repeat("a", 129)); err != nil {
		t.Error(err)
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls, want none", len(h.calls))
	}
}

func TestCurrentSessionSlides(t *testing.T) {
	h := newFakeHost(t)
	withBookHost(t)
	h.answer = authAnswers(now().Add(-2 * time.Hour))
	s, cookies, err := currentSession("raw-cookie")
	if err != nil || s == nil || s.CustomerID != 5 || s.Hash != hashToken("raw-cookie") || len(s.CSRF) != 32 {
		t.Fatalf("session = %+v, %v", s, err)
	}
	if len(cookies) != 1 || cookies[0].Value != "raw-cookie" || cookies[0].MaxAge != sessionMaxAge {
		t.Errorf("cookies = %+v, want the renewed cookie", cookies)
	}
	h.calls = nil
	h.answer = authAnswers(now().Add(-10 * time.Minute))
	s, cookies, _ = currentSession("raw-cookie")
	if s == nil || len(cookies) != 0 {
		t.Errorf("a fresh session slid: %+v", cookies)
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "UPDATE") {
			t.Errorf("a fresh session was written: %s", c.sql)
		}
	}
}

func TestSigninAllowedFailsClosed(t *testing.T) {
	h := newFakeHost(t)
	withBookHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM cb_meta") {
			return testKeyCell, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down for a@example.test"}
	}
	if signinAllowed("a@example.test", 3) {
		t.Error("allowed with a failing counter")
	}
	for _, l := range h.logs {
		if strings.Contains(l, "example.test") {
			t.Errorf("log line carries the address: %q", l)
		}
	}
	h.answer = func(c call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	keyMuReset()
	if signinAllowed("a@example.test", 3) {
		t.Error("allowed without a signing key")
	}
	if signinPaused() {
		t.Error("an unreadable counter reads as paused")
	}
}

func keyMuReset() {
	keyMu.Lock()
	keyCache = nil
	keyMu.Unlock()
}

func TestOverallCapLogsOnce(t *testing.T) {
	h := newFakeHost(t)
	withBookHost(t)
	all := 99
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM cb_meta"):
			return testKeyCell, nil
		case strings.Contains(c.sql, "INSERT INTO cb_rate_counters") && c.args[0] == "all":
			all++
			return fmt.Sprint(all), nil
		case strings.Contains(c.sql, "INSERT INTO cb_rate_counters"):
			return "1", nil
		}
		return "null", nil
	}
	var got []bool
	for i := 0; i < 4; i++ { // the 100th, 101st, 102nd and 103rd of the hour
		got = append(got, signinAllowed(fmt.Sprintf("u%d@example.test", i), 3))
	}
	if fmt.Sprint(got) != "[true false false false]" {
		t.Errorf("allowed = %v", got)
	}
	n := 0
	for _, l := range h.logs {
		if strings.Contains(l, "signin cap") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d cap log lines, want 1: %v", n, h.logs)
	}
}

func TestAddressKeyHidesTheAddress(t *testing.T) {
	w := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)
	k := addressKey(testKey, "a@example.test", w)
	if len(k) != 34 || !strings.HasPrefix(k, "a:") || strings.Contains(k, "example") {
		t.Errorf("key = %q", k)
	}
	if k == addressKey(testKey, "a@example.test", w.Add(time.Hour)) || k == addressKey(testKey, "b@example.test", w) {
		t.Error("the key must depend on the hour and the address")
	}
	if got := rateWindow(); got.Minute() != 0 || got.Location() != time.UTC {
		t.Errorf("rateWindow = %v", got)
	}
}
