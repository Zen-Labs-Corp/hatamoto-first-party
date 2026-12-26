package main

import (
	"fmt"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func pgSignupHost(t *testing.T) (*pgEnvT, *alertMail) {
	e := openPG(t)
	e.entities = func(fn string, args map[string]any) (any, error) {
		return map[string]any{"id": "p1", "url": "https://shop.example/alerts"}, nil
	}
	return e, recordMail(t)
}

func TestPGSignupCreatesPendingRowAndMail(t *testing.T) {
	e, mm := pgSignupHost(t)
	r := serveAlertSignup(signupReq("Jo@Example.com", signedField(t, 0), "a1", "n1"))
	if loc := location(t, r); loc != "/alerts?t=sent#lst-alerts-message" {
		t.Fatalf("location %q", loc)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE status = 'pending' AND confirm_sent_at IS NOT NULL AND confirmed_at IS NULL AND frequency = 'daily'`); n != 1 {
		t.Fatalf("pending rows = %d", n)
	}
	if len(mm.sent) != 1 || mm.sent[0].To != "Jo@Example.com" {
		t.Fatalf("mail = %+v", mm.sent)
	}
	var tok string
	if err := dbJSON(`SELECT to_jsonb(token) FROM lst_alerts`, &tok); err != nil || !tokenRe.MatchString(tok) {
		t.Fatalf("token %q %v", tok, err)
	}
	if want := "https://shop.example/p/listings/alerts/confirm/" + tok; !contains(mm.sent[0].Text, want) {
		t.Errorf("confirm mail lacks %q", want)
	}
	// No raw key or address is stored.
	if n := count(t, e, `SELECT count(*) FROM lst_alert_limits WHERE key_hash IN ('a1','n1')`); n != 0 {
		t.Error("raw keys stored")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alert_limits WHERE kind IN ('addr','net')`); n != 2 {
		t.Errorf("limit rows = %d, want addr and net", n)
	}
}

func TestPGSignupFloodFromOneAddressMakesFiveRows(t *testing.T) {
	e, mm := pgSignupHost(t)
	last := ""
	for i := range 30 {
		r := serveAlertSignup(signupReq(fmt.Sprintf("p%d@example.com", i), signedField(t, 0), "flood", fmt.Sprintf("net%d", i)))
		last = location(t, r)
	}
	if last != "/alerts?t=limit#lst-alerts-message" {
		t.Errorf("last answer %q", last)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts`); n != 5 {
		t.Errorf("rows = %d, want 5", n)
	}
	if len(mm.sent) != 5 {
		t.Errorf("mails = %d, want 5", len(mm.sent))
	}
}

func TestPGSignupNetworkLimit(t *testing.T) {
	e, _ := pgSignupHost(t)
	for i := range 30 {
		serveAlertSignup(signupReq(fmt.Sprintf("p%d@example.com", i), signedField(t, 0), fmt.Sprintf("addr%d", i), "same-net"))
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts`); n != 20 {
		t.Errorf("rows = %d, want 20", n)
	}
}

func TestPGSignupOnePendingPerEmailAndTenInAll(t *testing.T) {
	e, mm := pgSignupHost(t)
	serveAlertSignup(signupReq("a@example.com", signedField(t, 0), "", ""))
	r := serveAlertSignup(signupReq("A@example.com", signedField(t, 0), "", ""))
	if loc := location(t, r); loc != "/alerts?t=sent#lst-alerts-message" {
		t.Errorf("repeat answered %q: the answer must not differ", loc)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts`); n != 1 || len(mm.sent) != 1 {
		t.Errorf("rows %d mails %d, want 1 and 1", n, len(mm.sent))
	}
	// Ten alerts in all: activate each, then try again.
	for i := 0; i < 12; i++ {
		seed(t, e, `UPDATE lst_alerts SET status = 'active'`)
		serveAlertSignup(signupReq("a@example.com", signedField(t, 0), "", ""))
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts`); n != 10 {
		t.Errorf("rows = %d, want 10", n)
	}
}

func TestPGSignupRateLimitedMailKeepsRowUnsent(t *testing.T) {
	e, mm := pgSignupHost(t)
	mm.sendErr = func(int) error { return &sdk.HostError{Code: sdk.ErrRateLimited, Message: "quota"} }
	r := serveAlertSignup(signupReq("a@example.com", signedField(t, 0), "", ""))
	if loc := location(t, r); loc != "/alerts?t=sent#lst-alerts-message" {
		t.Errorf("location %q", loc)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE status = 'pending' AND confirm_sent_at IS NULL`); n != 1 {
		t.Errorf("unsent pending rows = %d, want 1", n)
	}
}

func TestPGSignupSpentBudgetLeavesConfirmForCron(t *testing.T) {
	e, mm := pgSignupHost(t)
	withQuota(t, 40) // room 30
	seed(t, e, `INSERT INTO lst_alert_limits (key_hash, kind, day, count) VALUES ($1, 'mail', $2::date, 30)`, alertMailHour(), now().UTC().Format(time.DateOnly))
	serveAlertSignup(signupReq("a@example.com", signedField(t, 0), "a1", "n1"))
	if len(mm.sent) != 0 {
		t.Errorf("sent %d mails past the budget", len(mm.sent))
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts WHERE status = 'pending' AND confirm_sent_at IS NULL`); n != 1 {
		t.Errorf("unsent pending rows = %d, want 1", n)
	}
}

func TestPGSignupCountsItsMailAndHasNoSearchText(t *testing.T) {
	e, mm := pgSignupHost(t)
	serveAlertSignup(signupReq("a@example.com", signedField(t, 0), "a1", "n1"))
	if n := count(t, e, `SELECT COALESCE(sum(count), 0) FROM lst_alert_limits WHERE kind = 'mail'`); n != 1 {
		t.Errorf("mail count = %d, want 1", n)
	}
	if len(mm.sent) != 1 || mm.sent[0].Subject != "Confirm your email alert" {
		t.Errorf("mail = %+v", mm.sent)
	}
}

func TestPGSignupWithoutKeysUsesGlobalBucket(t *testing.T) {
	e, _ := pgSignupHost(t)
	for i := range globalSignupDay + 1 {
		serveAlertSignup(signupReq(fmt.Sprintf("g%d@example.com", i), signedField(t, 0), "", ""))
	}
	if n := count(t, e, `SELECT count(*) FROM lst_alerts`); n != globalSignupDay {
		t.Errorf("rows = %d, want %d", n, globalSignupDay)
	}
}
