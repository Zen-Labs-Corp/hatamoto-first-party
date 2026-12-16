package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

func postCode(t *testing.T, key []byte, sid, entry, code string) string {
	t.Helper()
	v := url.Values{"b": {signBack(key, back{P: "/account", E: entry})}, "c": {csrfFor(key, tokenHash(sid))}, "code": {code}}
	r := serveClaimCode(contributorFormReq("/c/claim/code", v, map[string]string{"sid": sid}))
	_, view := viewOf(t, key, location(t, r))
	return view.M
}

// pgPendingClaim starts a claim on p1 by method ("listed" or "domain") and
// returns the code that was mailed.
func pgPendingClaim(t *testing.T, e *pgEnvT, mm *alertMail, key []byte, sid, method string) string {
	t.Helper()
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug) VALUES ('p1', 'listing') ON CONFLICT DO NOTHING`)
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {method}}); m != "code_sent" {
		t.Fatalf("claim answered %q", m)
	}
	return regexpCode.FindStringSubmatch(mm.sent[len(mm.sent)-1].Text)[1]
}

func wrongCode(code string) string {
	if code == "000000" {
		return "000001"
	}
	return "000000"
}

func TestPGClaimCodeApprovesTheFirstManager(t *testing.T) {
	e, mm, logs, key := pgClaimEnv(t)
	id, sid := pgClaimer(t, e, "jo@example.com")
	code := pgPendingClaim(t, e, mm, key, sid, "listed")
	if m := postCode(t, key, sid, "p1", code); m != "verified" {
		t.Fatalf("answer %q", m)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE contributor_id = $1 AND status = 'approved' AND slot = 1 AND decided_by = ''`, id); n != 1 {
		t.Error("claim not approved in slot 1")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'p1' AND claimed`); n != 1 {
		t.Error("entry not claimed")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claim_codes`); n != 0 {
		t.Error("the used code is kept")
	}
	// The code works once.
	if m := postCode(t, key, sid, "p1", code); m != "no_claim" {
		t.Errorf("reuse answered %q", m)
	}
	for _, l := range *logs {
		if strings.Contains(l, code) {
			t.Errorf("log holds the code: %q", l)
		}
	}
}

func TestPGClaimCodeFifthTryStillWorks(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	_, sid := pgClaimer(t, e, "jo@example.com")
	code := pgPendingClaim(t, e, mm, key, sid, "listed")
	for i := range 4 {
		if m := postCode(t, key, sid, "p1", wrongCode(code)); m != "bad_code" {
			t.Fatalf("wrong try %d answered %q", i+1, m)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE attempts = 4 AND locked_until IS NULL`); n != 1 {
		t.Fatal("four tries are not counted")
	}
	if m := postCode(t, key, sid, "p1", code); m != "verified" {
		t.Errorf("fifth try answered %q", m)
	}
}

func TestPGClaimCodeMalformedInputIsNotCounted(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	_, sid := pgClaimer(t, e, "jo@example.com")
	pgPendingClaim(t, e, mm, key, sid, "listed")
	for _, c := range []string{"12345", "abcdef", ""} {
		postCode(t, key, sid, "p1", c)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE attempts = 0`); n != 1 {
		t.Error("malformed input was counted")
	}
}

func TestPGClaimCodeLockAfterFiveWrongTries(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	_, sid := pgClaimer(t, e, "jo@example.com")
	code := pgPendingClaim(t, e, mm, key, sid, "listed")
	for i := range 4 {
		if m := postCode(t, key, sid, "p1", wrongCode(code)); m != "bad_code" {
			t.Fatalf("try %d answered %q", i+1, m)
		}
	}
	if m := postCode(t, key, sid, "p1", wrongCode(code)); m != "locked" {
		t.Fatalf("fifth wrong try answered %q", m)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE attempts = 5 AND locked_until > now() + interval '23 hours' AND locked_until < now() + interval '25 hours'`); n != 1 {
		t.Fatal("no 24 hour lock")
	}
	// The right code during the lock is refused and counts as nothing.
	if m := postCode(t, key, sid, "p1", code); m != "locked" {
		t.Errorf("right code in the lock answered %q", m)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE status = 'pending' AND attempts = 5`); n != 1 {
		t.Error("the claim changed during the lock")
	}
	// Asking for a new code does not lift the lock.
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {"listed"}}); m != "locked" {
		t.Errorf("new code in the lock answered %q", m)
	}
	// When the lock has ended the count starts fresh and the right code works.
	if err := dbExec(`UPDATE lst_claims SET locked_until = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if m := postCode(t, key, sid, "p1", wrongCode(code)); m != "bad_code" {
		t.Errorf("first try after the lock answered %q", m)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE attempts = 1 AND locked_until IS NULL`); n != 1 {
		t.Error("the count did not restart")
	}
	if m := postCode(t, key, sid, "p1", code); m != "verified" {
		t.Errorf("right code after the lock answered %q", m)
	}
}

func TestPGClaimCodeTriesSettingIsUsed(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	e.settings = `{"claim_code_tries":3}`
	_, sid := pgClaimer(t, e, "jo@example.com")
	code := pgPendingClaim(t, e, mm, key, sid, "listed")
	postCode(t, key, sid, "p1", wrongCode(code))
	postCode(t, key, sid, "p1", wrongCode(code))
	if m := postCode(t, key, sid, "p1", wrongCode(code)); m != "locked" {
		t.Errorf("third wrong try answered %q", m)
	}
}

func TestPGClaimCodeExpired(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	_, sid := pgClaimer(t, e, "jo@example.com")
	code := pgPendingClaim(t, e, mm, key, sid, "listed")
	if err := dbExec(`UPDATE lst_claim_codes SET expires_at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if m := postCode(t, key, sid, "p1", code); m != "expired" {
		t.Errorf("answer %q", m)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE status = 'pending'`); n != 1 {
		t.Error("an expired code changed the claim")
	}
}

func TestPGClaimCodeOfSomeoneElseIsNoClaim(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	_, sid := pgClaimer(t, e, "jo@example.com")
	_, other := pgClaimer(t, e, "al@example.com")
	code := pgPendingClaim(t, e, mm, key, sid, "listed")
	if m := postCode(t, key, other, "p1", code); m != "no_claim" {
		t.Errorf("answer %q", m)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE status = 'pending'`); n != 1 {
		t.Error("the claim moved")
	}
}

func TestPGClaimCodeSecondManagerWaitsAndManagersAreTold(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	e.settings = `{"owner_email":"owner@example.net"}`
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, claimed) VALUES ('p1', 'listing', true)`)
	m1 := pgContributor(t, e, "manager@example.com")
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ('p1', $1, 'manual', 'approved', 1)`, m1)
	id, sid := pgClaimer(t, e, "jo@example.com")
	code := pgPendingClaim(t, e, mm, key, sid, "listed")
	if m := postCode(t, key, sid, "p1", code); m != "waiting" {
		t.Fatalf("answer %q", m)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE contributor_id = $1 AND status = 'waiting' AND slot IS NULL AND attempts = 0`, id); n != 1 {
		t.Error("the claim does not wait")
	}
	toManager, toOwner := 0, 0
	for _, m := range mm.sent[1:] { // the first mail is the code
		switch m.To {
		case "manager@example.com":
			toManager++
		case "owner@example.net":
			toOwner++
		default:
			t.Errorf("unexpected mail to %q", m.To)
		}
	}
	if toManager != 1 || toOwner != 1 {
		t.Errorf("manager mails %d, owner mails %d, want 1 and 1", toManager, toOwner)
	}
}

func TestPGClaimCodeAutoApproveSettings(t *testing.T) {
	for name, tc := range map[string]struct {
		setting, method, want string
	}{
		"none waits":                   {"none", "listed", "waiting"},
		"listed approves listed code":  {"listed", "listed", "verified"},
		"listed holds a domain code":   {"listed", "domain", "waiting"},
		"default approves domain code": {"listed_and_domain", "domain", "verified"},
	} {
		t.Run(name, func(t *testing.T) {
			e, mm, _, key := pgClaimEnv(t)
			e.settings = `{"claim_auto_approve":"` + tc.setting + `"}`
			_, sid := pgClaimer(t, e, "jo@mail.shop.example.org")
			code := pgPendingClaim(t, e, mm, key, sid, tc.method)
			if m := postCode(t, key, sid, "p1", code); m != tc.want {
				t.Errorf("answer %q, want %q", m, tc.want)
			}
			status := map[string]string{"waiting": "waiting", "verified": "approved"}[tc.want]
			if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE status = $1`, status); n != 1 {
				t.Errorf("no %s claim", status)
			}
		})
	}
}

// A domain code must not approve a claim that has since switched to the listed
// method: with claim_auto_approve=listed that would skip the owner's check.
func TestPGClaimCodeOfAnotherMethodIsRefused(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	e.settings = `{"claim_auto_approve":"listed"}`
	id, sid := pgClaimer(t, e, "jo@shop.example.org")
	var code string
	for range maxCodesPerDay {
		code = pgPendingClaim(t, e, mm, key, sid, "domain")
	}
	// The fourth code is refused ("wait"), but the claim switches to listed_code.
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {"listed"}}); m != "wait" {
		t.Fatalf("switch answered %q", m)
	}
	if m := postCode(t, key, sid, "p1", code); m == "verified" {
		t.Fatal("a domain code approved a listed claim")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE contributor_id = $1 AND status = 'approved'`, id); n != 0 {
		t.Error("the claim was approved")
	}
}

// Deleting the account removes the claim and its lock, but the entry's own
// caps for tries and mailed codes stay.
func TestPGClaimEntryCapsSurviveDeletingTheAccount(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	sent := func() int { return len(mm.sent) }
	tries := 0
	for cycle := 0; cycle < 20; cycle++ {
		_, sid := pgClaimer(t, e, fmt.Sprintf("u%d@example.com", cycle))
		if sent() >= claimEntryCodesDay {
			if m := postClaim(t, key, sid, "p1", url.Values{"method": {"listed"}}); m != "wait" {
				t.Fatalf("cycle %d: %d codes mailed, answered %q", cycle, sent(), m)
			}
			break
		}
		code := pgPendingClaim(t, e, mm, key, sid, "listed")
		for range 5 {
			tries++
			m := postCode(t, key, sid, "p1", wrongCode(code))
			if tries > claimEntryTriesDay && m != "locked" {
				t.Fatalf("try %d answered %q, want locked", tries, m)
			}
		}
		// "Delete my account": the claim and its counters go.
		v := url.Values{"b": {signBack(key, back{P: "/account", E: "p1"})}, "c": {csrfFor(key, tokenHash(sid))}, "confirm": {"1"}}
		serveSessionPost(contributorFormReq("/c/delete-me", v, map[string]string{"sid": sid}), deleteMe)
	}
	if sent() != claimEntryCodesDay {
		t.Errorf("%d codes mailed for one entry in a day, want %d", sent(), claimEntryCodesDay)
	}
	if tries < claimEntryTriesDay {
		t.Errorf("only %d tries made", tries)
	}
}
