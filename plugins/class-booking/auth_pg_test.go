package main

import (
	"testing"
)

// signinLink is a stored link of a new customer, as POST /signin makes one.
func signinLink(t *testing.T, email string) string {
	t.Helper()
	raw, err := requestLink(email, "/account", 30)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestPGVerifyOnce(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	raw := signinLink(t, "a@example.test")
	session, next, ok, err := verifyLink(raw)
	if err != nil || !ok || next != "/account" || session == "" {
		t.Fatalf("first verify: %q %q %v %v", session, next, ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_signin_tokens`); n != 0 {
		t.Errorf("%d token rows left after use", n)
	}
	if _, _, ok, err := verifyLink(raw); ok || err != nil {
		t.Errorf("second verify: ok %v err %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_auth_sessions`); n != 1 {
		t.Errorf("%d sessions, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE signed_in_at IS NOT NULL`); n != 1 {
		t.Errorf("signed_in_at not set")
	}
	s, _, err := currentSession(session)
	if err != nil || s == nil || s.Email != "a@example.test" {
		t.Fatalf("currentSession = %+v, %v", s, err)
	}
	if err := endSession(session); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := currentSession(session); s != nil {
		t.Error("session survives sign-out")
	}
}

func TestPGVerifyExpired(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	raw := signinLink(t, "a@example.test")
	seed(t, e, `UPDATE cb_signin_tokens SET expires_at = now() - interval '1 minute'`)
	if _, _, ok, err := verifyLink(raw); ok || err != nil {
		t.Errorf("expired link: ok %v err %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_signin_tokens`); n != 0 {
		t.Errorf("an expired link stays usable: %d rows", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_auth_sessions`); n != 0 {
		t.Errorf("an expired link opened a session")
	}
}

func TestPGVerifyAnonymised(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	raw := signinLink(t, "a@example.test")
	seed(t, e, `UPDATE cb_customers SET anonymised_at = now()`)
	if _, _, ok, err := verifyLink(raw); ok || err != nil {
		t.Errorf("anonymised customer: ok %v err %v", ok, err)
	}
}

func TestPGSessionSlide(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	session, _, ok, err := verifyLink(signinLink(t, "a@example.test"))
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	seed(t, e, `UPDATE cb_auth_sessions SET last_used_at = now() - interval '2 hours', expires_at = now() + interval '1 day'`)
	_, cookies, err := currentSession(session)
	if err != nil || len(cookies) != 1 || cookies[0].Value != session {
		t.Fatalf("2 h old: cookies %+v err %v", cookies, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_auth_sessions WHERE last_used_at > now() - interval '1 minute' AND expires_at > now() + interval '29 days'`); n != 1 {
		t.Error("the session was not slid")
	}
	seed(t, e, `UPDATE cb_auth_sessions SET last_used_at = now() - interval '10 minutes', expires_at = now() + interval '1 day'`)
	_, cookies, _ = currentSession(session)
	if len(cookies) != 0 {
		t.Errorf("10 min old: cookies %+v", cookies)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_auth_sessions WHERE expires_at < now() + interval '2 days'`); n != 1 {
		t.Error("a fresh session was written")
	}
	seed(t, e, `UPDATE cb_auth_sessions SET expires_at = now() - interval '1 second'`)
	if s, _, _ := currentSession(session); s != nil {
		t.Error("an expired session resolves")
	}
}

func TestPGSigninCaps(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	for i := 1; i <= 4; i++ {
		if got := signinAllowed("a@example.test", 3); got != (i <= 3) {
			t.Errorf("request %d: allowed = %v", i, got)
		}
	}
	if !signinAllowed("b@example.test", 3) {
		t.Error("another address is limited by the first")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_rate_counters WHERE key !~ '^(a:[0-9a-f]{32}|all)$'`); n != 0 {
		t.Error("a counter key is not a hash")
	}
	// An address over its own cap does not use the overall budget.
	if n := count(t, e, `SELECT n FROM cb_rate_counters WHERE key = 'all'`); n != 4 {
		t.Errorf("overall counter = %d, want 4", n)
	}
	if signinPaused() {
		t.Error("paused at 4")
	}
	seed(t, e, `UPDATE cb_rate_counters SET n = 100 WHERE key = 'all'`)
	if !signinPaused() {
		t.Error("not paused at 100")
	}
	if signinAllowed("c@example.test", 3) {
		t.Error("allowed over the overall cap")
	}
}

func TestPGUnknownEmailCreatesCustomer(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_customers (email, name) VALUES ('known@example.test', 'Known')`)
	for _, addr := range []string{"known@example.test", "new@example.test"} {
		raw := signinLink(t, addr)
		if raw == "" {
			t.Fatal("no token")
		}
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers`); n != 2 {
		t.Errorf("%d customers, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_signin_tokens`); n != 2 {
		t.Errorf("%d tokens, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE email = 'known@example.test' AND name = 'Known'`); n != 1 {
		t.Error("a known customer was changed")
	}
	if n := count(t, e, `SELECT count(*) FROM cb_customers WHERE email = 'new@example.test' AND signed_in_at IS NULL AND name = ''`); n != 1 {
		t.Error("the new customer row is not blank")
	}
}
