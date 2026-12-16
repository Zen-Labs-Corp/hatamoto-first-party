package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// pgClaimEnv is a real-database host where every entry id is a published entry
// with a listed address and a website at example.org.
func pgClaimEnv(t *testing.T) (*pgEnvT, *alertMail, *[]string, []byte) {
	e, mm, logs, key := pgSigninHost(t)
	e.entities = func(fn string, args map[string]any) (any, error) {
		id, _ := args["id"].(string)
		if id == "" {
			return map[string]any{"id": "p0", "url": "https://shop.example/account"}, nil
		}
		return map[string]any{"id": id, "schema_slug": defaultSlug, "name": "Entry " + id, "status": "published",
			"attributes": map[string]any{"public_email": "hello@shop.example.org", "website": "https://www.shop.example.org"}}, nil
	}
	return e, mm, logs, key
}

// pgClaimer is a contributor with a live session.
func pgClaimer(t *testing.T, e *pgEnvT, email string) (int64, string) {
	id := pgContributor(t, e, email)
	return id, pgSessionFor(t, e, id)
}

func postClaim(t *testing.T, key []byte, sid, entry string, extra url.Values) string {
	t.Helper()
	v := url.Values{"b": {signBack(key, back{P: "/account", E: entry})}, "c": {csrfFor(key, tokenHash(sid))}}
	for k, e := range extra {
		v[k] = e
	}
	r := serveClaim(contributorFormReq("/c/claim", v, map[string]string{"sid": sid}))
	_, view := viewOf(t, key, location(t, r))
	return view.M
}

func TestPGClaimListedCodeAndSecondPostKeepsOneClaim(t *testing.T) {
	e, mm, logs, key := pgClaimEnv(t)
	id, sid := pgClaimer(t, e, "jo@example.com")
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {"listed"}, "to": {"x@example.org"}}); m != "code_sent" {
		t.Fatalf("answer %q", m)
	}
	if len(mm.sent) != 1 || mm.sent[0].To != "hello@shop.example.org" {
		t.Fatalf("mail %+v", mm.sent)
	}
	code := regexpCode.FindStringSubmatch(mm.sent[0].Text)[1]
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE contributor_id = $1 AND entity_id = 'p1' AND method = 'listed_code' AND status = 'pending' AND codes_sent = 1 AND attempts = 0`, id); n != 1 {
		t.Fatalf("claim rows = %d", n)
	}
	var claimID int64
	if err := dbJSON(`SELECT to_jsonb(id) FROM lst_claims`, &claimID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claim_codes WHERE claim_id = $1 AND code_hash = $2 AND expires_at > now() + interval '14 minutes' AND expires_at < now() + interval '16 minutes'`, claimID, codeHash(key, claimID, "listed_code", code)); n != 1 {
		t.Errorf("code rows = %d: hash or expiry wrong", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claim_codes WHERE code_hash = $1`, code); n != 0 {
		t.Error("the raw code is stored")
	}
	// Second POST: same claim row (unique active index), new code, count 2.
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {"listed"}}); m != "code_sent" {
		t.Fatalf("second answer %q", m)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims`); n != 1 {
		t.Errorf("claims = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE codes_sent = 2`); n != 1 {
		t.Error("codes_sent not 2")
	}
	for _, l := range *logs {
		if strings.Contains(l, code) || strings.Contains(l, "example.org") {
			t.Errorf("log holds a secret: %q", l)
		}
	}
}

func TestPGClaimCodesPerDayCapAndWindow(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	_, sid := pgClaimer(t, e, "jo@example.com")
	for i := range 3 {
		if m := postClaim(t, key, sid, "p1", url.Values{"method": {"listed"}}); m != "code_sent" {
			t.Fatalf("send %d: %q", i+1, m)
		}
	}
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {"listed"}}); m != "wait" {
		t.Errorf("fourth send answered %q", m)
	}
	if len(mm.sent) != 3 {
		t.Errorf("mails = %d, want 3", len(mm.sent))
	}
	if err := dbExec(`UPDATE lst_claims SET last_code_at = now() - interval '25 hours'`); err != nil {
		t.Fatal(err)
	}
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {"listed"}}); m != "code_sent" {
		t.Errorf("after 24 hours: %q", m)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE codes_sent = 1`); n != 1 {
		t.Error("the window did not restart")
	}
}

func TestPGClaimDomainCodeGoesToTheSignedInAddress(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	_, sid := pgClaimer(t, e, "jo@mail.shop.example.org")
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {"domain"}, "to": {"x@example.org"}}); m != "code_sent" {
		t.Fatalf("answer %q", m)
	}
	if len(mm.sent) != 1 || mm.sent[0].To != "jo@mail.shop.example.org" {
		t.Fatalf("mail %+v", mm.sent)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE method = 'domain_code' AND status = 'pending'`); n != 1 {
		t.Error("claim row missing")
	}
	// An address at another domain gets no code and no row.
	_, sid2 := pgClaimer(t, e, "jo@example.com")
	if m := postClaim(t, key, sid2, "p1", url.Values{"method": {"domain"}}); m != "no_domain" {
		t.Errorf("mismatch answered %q", m)
	}
	if len(mm.sent) != 1 || count(t, e, `SELECT count(*) FROM lst_claims`) != 1 {
		t.Error("a refused claim made a row or a mail")
	}
}

func TestPGClaimManualMakesWaitingClaimNoteAndOwnerMail(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	e.settings = `{"owner_email":"owner@example.net"}`
	id, sid := pgClaimer(t, e, "jo@example.com")
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {"manual"}, "note": {"I run the place. Call the listed number."}}); m != "waiting" {
		t.Fatalf("answer %q", m)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims c JOIN lst_claim_notes n ON n.claim_id = c.id WHERE c.contributor_id = $1 AND c.method = 'manual' AND c.status = 'waiting' AND n.note LIKE 'I run the place%'`, id); n != 1 {
		t.Fatalf("claim and note rows = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claim_codes`); n != 0 {
		t.Error("a manual claim has a code")
	}
	if len(mm.sent) != 1 || mm.sent[0].To != "owner@example.net" || strings.Contains(mm.sent[0].Text, "Call the listed") {
		t.Fatalf("owner mail %+v", mm.sent)
	}
	// A second try on a waiting claim changes nothing and mails nobody.
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {"manual"}, "note": {"again"}}); m != "already" {
		t.Errorf("second answer %q", m)
	}
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {"listed"}}); m != "already" {
		t.Errorf("code after waiting answered %q", m)
	}
	if len(mm.sent) != 1 || count(t, e, `SELECT count(*) FROM lst_claim_notes WHERE note = 'again'`) != 0 {
		t.Error("a waiting claim was changed")
	}
}

func TestPGClaimPendingSwitchesToManual(t *testing.T) {
	e, _, _, key := pgClaimEnv(t)
	_, sid := pgClaimer(t, e, "jo@example.com")
	postClaim(t, key, sid, "p1", url.Values{"method": {"listed"}})
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {"manual"}, "note": {"owner"}}); m != "waiting" {
		t.Fatalf("answer %q", m)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE method = 'manual' AND status = 'waiting'`); n != 1 {
		t.Error("the pending claim did not become a manual one")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims`); n != 1 {
		t.Error("a second claim row appeared")
	}
}

func TestPGClaimOpenClaimCaps(t *testing.T) {
	e, _, _, key := pgClaimEnv(t)
	// Five contributors fill entry p1; the sixth is refused.
	var last string
	for i := range 6 {
		_, sid := pgClaimer(t, e, fmt.Sprintf("p%d@example.com", i))
		last = postClaim(t, key, sid, "p1", url.Values{"method": {"manual"}, "note": {"x"}})
	}
	if last != "busy" {
		t.Errorf("sixth claim on one entry answered %q", last)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE entity_id = 'p1'`); n != 5 {
		t.Errorf("claims on p1 = %d, want 5", n)
	}
	// One contributor holds three open claims, not four.
	_, sid := pgClaimer(t, e, "solo@example.com")
	for i := range 4 {
		last = postClaim(t, key, sid, fmt.Sprintf("q%d", i), url.Values{"method": {"manual"}, "note": {"x"}})
	}
	if last != "busy" {
		t.Errorf("fourth open claim answered %q", last)
	}
	// A pending claim at the cap can still re-send its code.
	_, sid2 := pgClaimer(t, e, "pend@example.com")
	for i := range 3 {
		if m := postClaim(t, key, sid2, fmt.Sprintf("r%d", i), url.Values{"method": {"listed"}}); m != "code_sent" {
			t.Fatalf("pending %d: %q", i, m)
		}
	}
	if m := postClaim(t, key, sid2, "r0", url.Values{"method": {"listed"}}); m != "code_sent" {
		t.Errorf("re-send at the cap answered %q", m)
	}
}

func TestPGClaimLockedClaimGetsNoCode(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	_, sid := pgClaimer(t, e, "jo@example.com")
	postClaim(t, key, sid, "p1", url.Values{"method": {"listed"}})
	if err := dbExec(`UPDATE lst_claims SET locked_until = now() + interval '23 hours'`); err != nil {
		t.Fatal(err)
	}
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {"listed"}}); m != "locked" {
		t.Errorf("answer %q", m)
	}
	if len(mm.sent) != 1 {
		t.Errorf("mails = %d, a locked claim must get no new code", len(mm.sent))
	}
}

func TestPGClaimMailFailureSaysSo(t *testing.T) {
	e, mm, _, key := pgClaimEnv(t)
	mm.sendErr = func(int) error { return &sdk.HostError{Code: sdk.ErrUnavailable} }
	_, sid := pgClaimer(t, e, "jo@example.com")
	if m := postClaim(t, key, sid, "p1", url.Values{"method": {"listed"}}); m != "mail_failed" {
		t.Errorf("answer %q", m)
	}
}

func TestPGClaimNeedsSessionAndCSRF(t *testing.T) {
	e, _, _, key := pgClaimEnv(t)
	_, sid := pgClaimer(t, e, "jo@example.com")
	if m := postClaim(t, key, "bad"+sid[3:], "p1", url.Values{"method": {"listed"}}); m != "signed_out" {
		t.Errorf("no session answered %q", m)
	}
	v := url.Values{"b": {signBack(key, back{P: "/account", E: "p1"})}, "c": {"bad"}, "method": {"listed"}}
	if r := serveClaim(contributorFormReq("/c/claim", v, map[string]string{"sid": sid})); r.Status != 400 {
		t.Errorf("bad csrf: status %d", r.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims`); n != 0 {
		t.Error("a refused post made a claim")
	}
}
