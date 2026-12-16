package main

import (
	"fmt"
	"testing"

	"hatamoto.dev/sdk"
)

func TestPGContributorRetention(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug) VALUES ('r1', 'listing'), ('r2', 'listing')`)
	// Tokens and codes: 25 hours past expiry goes, 23 hours stays.
	for i, ago := range []string{"25 hours", "23 hours"} {
		seed(t, e, fmt.Sprintf(`INSERT INTO lst_signin_tokens (token_hash, email, email_hash, back, expires_at) VALUES ('t%d', 'x@example.com', 'h', '/', now() - interval '%s')`, i, ago))
	}
	seed(t, e, `INSERT INTO lst_contributors (id, email, email_hash, created_at, last_signin_at) VALUES
 (1, 'c1@example.com', 'h1', now() - interval '90 days', now() - interval '31 days'),
 (2, 'c2@example.com', 'h2', now() - interval '90 days', now() - interval '29 days'),
 (3, 'c3@example.com', 'h3', now() - interval '31 days', NULL),
 (4, 'c4@example.com', 'h4', now() - interval '29 days', NULL),
 (5, 'c5@example.com', 'h5', now() - interval '90 days', now() - interval '90 days'),
 (6, 'c6@example.com', 'h6', now() - interval '90 days', now() - interval '90 days')`)
	// Claims: contributor 5 keeps an approved claim, 6 a waiting one, both far older than 30 days.
	seed(t, e, `INSERT INTO lst_claims (id, entity_id, contributor_id, method, status, slot, decided_at, updated_at) VALUES
 (11, 'r1', 5, 'manual', 'approved', 1, now() - interval '90 days', now() - interval '90 days')`)
	seed(t, e, `INSERT INTO lst_claims (id, entity_id, contributor_id, method, status) VALUES (12, 'r2', 6, 'manual', 'waiting')`)
	seed(t, e, `UPDATE lst_claims SET created_at = now() - interval '90 days', updated_at = now() - interval '90 days' WHERE id = 12`)
	seed(t, e, `INSERT INTO lst_contributors (id, email, email_hash) VALUES (7, 'c7@example.com', 'h7'), (8, 'c8@example.com', 'h8'), (9, 'c9@example.com', 'h9'), (10, 'c10@example.com', 'h10'), (11, 'c11@example.com', 'h11')`)
	// Ended claims: 31 days goes, 29 days stays. Pending: 31 days since the last change goes, 29 stays.
	seed(t, e, `INSERT INTO lst_claims (id, entity_id, contributor_id, method, status, decided_at, updated_at) VALUES
 (21, 'r1', 7, 'manual', 'rejected', now() - interval '31 days', now()),
 (22, 'r1', 8, 'manual', 'revoked', now() - interval '29 days', now()),
 (23, 'r1', 9, 'manual', 'rejected', now() - interval '29 days', now())`)
	seed(t, e, `INSERT INTO lst_claims (id, entity_id, contributor_id, method, status, updated_at) VALUES
 (24, 'r2', 10, 'listed_code', 'pending', now() - interval '31 days'),
 (25, 'r2', 11, 'listed_code', 'pending', now() - interval '29 days')`)
	seed(t, e, `INSERT INTO lst_claim_notes (claim_id, note) VALUES (21, 'n'), (23, 'n'), (12, 'n')`)
	seed(t, e, `UPDATE lst_claims SET decided_at = now() - interval '31 days' WHERE id = 23`)
	// Codes of claim 24 (deleted with it by the cascade), 25 (expired 25 hours ago), 12 (expired 23 hours ago).
	seed(t, e, `INSERT INTO lst_claim_codes (claim_id, code_hash, expires_at) VALUES (24, 'h', now() + interval '1 hour'), (25, 'h', now() - interval '25 hours'), (12, 'h', now() - interval '23 hours')`)
	// Sessions: expired goes, live stays.
	seed(t, e, `INSERT INTO lst_sessions (sid_hash, contributor_id, expires_at) VALUES ('s1', 5, now() - interval '1 minute'), ('s2', 5, now() + interval '1 day')`)
	// Claimed drift: r1 has an approved claim but claimed=false, r2 has none but claimed=true.
	seed(t, e, `UPDATE lst_entries SET claimed = (entity_id = 'r2')`)

	if err := onContributors(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, sql string
		want      int64
	}{
		{"fresh token kept", `SELECT count(*) FROM lst_signin_tokens WHERE token_hash = 't1'`, 1},
		{"token expired 25 hours ago gone", `SELECT count(*) FROM lst_signin_tokens WHERE token_hash = 't0'`, 0},
		{"code expired 25 hours ago gone", `SELECT count(*) FROM lst_claim_codes WHERE claim_id = 25`, 0},
		{"sessions", `SELECT count(*) FROM lst_sessions`, 1},
		{"contributor 1 (31 d since sign-in, no claim) gone", `SELECT count(*) FROM lst_contributors WHERE id = 1`, 0},
		{"contributor 2 (29 d) kept", `SELECT count(*) FROM lst_contributors WHERE id = 2`, 1},
		{"contributor 3 (never signed in, created 31 d) gone", `SELECT count(*) FROM lst_contributors WHERE id = 3`, 0},
		{"contributor 4 (created 29 d) kept", `SELECT count(*) FROM lst_contributors WHERE id = 4`, 1},
		{"contributors with a claim kept", `SELECT count(*) FROM lst_contributors WHERE id IN (5, 6)`, 2},
		{"rejected 31 d gone, revoked 29 d kept", `SELECT count(*) FROM lst_claims WHERE id IN (21, 22)`, 1},
		{"rejected 31 d with note gone (cascade)", `SELECT count(*) FROM lst_claims WHERE id = 23`, 0},
		{"pending 31 d gone, 29 d kept", `SELECT count(*) FROM lst_claims WHERE id IN (24, 25)`, 1},
		{"waiting claim kept with its note", `SELECT count(*) FROM lst_claims c JOIN lst_claim_notes n ON n.claim_id = c.id WHERE c.id = 12`, 1},
		{"notes left", `SELECT count(*) FROM lst_claim_notes`, 1},
		{"claim 12 code (23 h) kept", `SELECT count(*) FROM lst_claim_codes WHERE claim_id = 12`, 1},
		{"r1 claimed", `SELECT count(*) FROM lst_entries WHERE entity_id = 'r1' AND claimed`, 1},
		{"r2 unclaimed", `SELECT count(*) FROM lst_entries WHERE entity_id = 'r2' AND NOT claimed`, 1},
	} {
		if got := count(t, e, c.sql); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	// Repeating changes nothing.
	if err := onContributors(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims`); n != 4 {
		t.Errorf("claims after the second run = %d, want 4", n)
	}
}

func TestPGSuggestRetention(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "keep@example.com")
	seed(t, e, `INSERT INTO lst_suggestions (entity_id, contributor_id, fields, status, decided_at, created_at) VALUES
 ('s1', $1, '{}', 'published', now() - interval '91 days', now() - interval '95 days'),
 ('s2', $1, '{}', 'published', now() - interval '89 days', now() - interval '95 days'),
 ('s3', $1, '{}', 'open', NULL, now() - interval '200 days')`, c)
	seed(t, e, `INSERT INTO lst_submissions (contributor_id, fields, name_key, status, decided_at, created_at) VALUES
 ($1, '{}', 'a', 'declined', now() - interval '31 days', now() - interval '40 days'),
 ($1, '{}', 'b', 'declined', now() - interval '29 days', now() - interval '40 days'),
 ($1, '{}', 'c', 'sent', NULL, now() - interval '200 days')`, c)
	for range 2 { // safe to repeat
		if err := onContributors(sdk.CronEvent{}); err != nil {
			t.Fatal(err)
		}
	}
	if got := count(t, e, `SELECT count(*) FROM lst_suggestions WHERE entity_id IN ('s2', 's3')`); got != 2 {
		t.Errorf("suggestions kept = %d, want 2", got)
	}
	if got := count(t, e, `SELECT count(*) FROM lst_suggestions WHERE entity_id = 's1'`); got != 0 {
		t.Error("the old decided suggestion stayed")
	}
	if got := count(t, e, `SELECT count(*) FROM lst_submissions WHERE name_key IN ('b', 'c')`); got != 2 {
		t.Errorf("submissions kept = %d, want 2", got)
	}
	if got := count(t, e, `SELECT count(*) FROM lst_submissions WHERE name_key = 'a'`); got != 0 {
		t.Error("the old declined submission stayed")
	}
}

func TestPGUnusedContributorKeptWhileWaiting(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "wait@example.com")
	seed(t, e, `UPDATE lst_contributors SET last_signin_at = now() - interval '60 days' WHERE id = $1`, c)
	seed(t, e, `INSERT INTO lst_submissions (contributor_id, fields, name_key, status) VALUES ($1, '{}', 'x', 'open')`, c)
	if err := onContributors(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if got := count(t, e, `SELECT count(*) FROM lst_contributors WHERE id = $1`, c); got != 1 {
		t.Fatal("a contributor with an open submission was deleted")
	}
	seed(t, e, `UPDATE lst_submissions SET status = 'declined', decided_at = now() - interval '31 days'`)
	if err := onContributors(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if got := count(t, e, `SELECT count(*) FROM lst_contributors WHERE id = $1`, c); got != 0 {
		t.Error("the idle contributor stayed once nothing waited")
	}
}

func TestPGPendingRetention(t *testing.T) {
	e := openPG(t)
	c := pgContributor(t, e, "posts@example.com")
	seed(t, e, `INSERT INTO lst_pending (id, contributor_id, kind, schema_slug, name, state, decided_at, updated_at) VALUES
 (1, $1, 'create', 'listing', 'a', 'published', now() - interval '8 days', now()),
 (2, $1, 'create', 'listing', 'b', 'published', now() - interval '6 days', now()),
 (3, $1, 'create', 'listing', 'c', 'rejected', now() - interval '8 days', now()),
 (4, $1, 'create', 'listing', 'd', 'draft', NULL, now() - interval '31 days'),
 (5, $1, 'create', 'listing', 'e', 'draft', NULL, now() - interval '29 days'),
 (6, $1, 'create', 'listing', 'f', 'staged', NULL, now() - interval '31 days'),
 (7, $1, 'create', 'listing', 'g', 'staged', NULL, now() - interval '29 days'),
 (8, $1, 'create', 'listing', 'h', 'waiting_review', NULL, now() - interval '400 days')`, c)
	for range 2 { // safe to repeat
		if err := onContributors(sdk.CronEvent{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, k := range []struct {
		name, sql string
		want      int64
	}{
		{"published 8 d gone, 6 d kept, rejected 8 d gone", `SELECT count(*) FROM lst_pending WHERE id IN (1, 2, 3)`, 1},
		{"draft 31 d gone, 29 d kept", `SELECT count(*) FROM lst_pending WHERE id IN (4, 5)`, 1},
		{"staged 31 d rejected", `SELECT count(*) FROM lst_pending WHERE id = 6 AND state = 'rejected' AND decided_by = 'expired'`, 1},
		{"staged 29 d kept as staged", `SELECT count(*) FROM lst_pending WHERE id = 7 AND state = 'staged'`, 1},
		{"waiting_review kept", `SELECT count(*) FROM lst_pending WHERE id = 8`, 1},
		{"contributor with open posts kept", `SELECT count(*) FROM lst_contributors WHERE id = $1`, 1},
	} {
		args := []any{}
		if k.name == "contributor with open posts kept" {
			args = append(args, c)
		}
		if got := count(t, e, k.sql, args...); got != k.want {
			t.Errorf("%s: %d, want %d", k.name, got, k.want)
		}
	}
}

func TestPGContributorRetentionMonths(t *testing.T) {
	e := openPG(t)
	// seedPoster makes a contributor who holds an approved submission claim on an entry
	// with the given status (expiry reopen value 'open') and was last active idle ago.
	n := 0
	seedPoster := func(status, idle string) int64 {
		n++
		c := pgContributor(t, e, fmt.Sprintf("poster%d@example.com", n))
		id := fmt.Sprintf("post%d", n)
		seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status) VALUES ($1, 'listing', $2)`, id, status)
		seed(t, e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ($1, '2020-01-01', $2, 30, 'open')`, id, n)
		seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ($1, $2, 'submission', 'approved', 1)`, id, c)
		seed(t, e, `UPDATE lst_contributors SET created_at = now() - interval '40 months', last_signin_at = now() - interval '`+idle+`', last_active_at = now() - interval '`+idle+`' WHERE id = $1`, c)
		return c
	}
	live := seedPoster("open", "40 months")
	old := seedPoster("closed", "25 months")
	recent := seedPoster("closed", "23 months")
	mixed := seedPoster("closed", "40 months")
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug) VALUES ('listed', 'listing')`)
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ('listed', $1, 'listed_code', 'approved', 2)`, mixed)
	openPost := seedPoster("closed", "40 months")
	seed(t, e, `INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, state) VALUES ($1, 'create', 'listing', 'n', 'waiting_review')`, openPost)
	openSuggestion := seedPoster("closed", "40 months")
	seed(t, e, `INSERT INTO lst_suggestions (entity_id, contributor_id, fields, status) VALUES ('sg1', $1, '{}', 'open')`, openSuggestion)
	openSubmission := seedPoster("closed", "40 months")
	seed(t, e, `INSERT INTO lst_submissions (contributor_id, fields, name_key, status) VALUES ($1, '{}', 'k', 'sent')`, openSubmission)
	active := seedPoster("closed", "40 months")
	seed(t, e, `UPDATE lst_contributors SET last_active_at = now() - interval '1 month', last_signin_at = NULL WHERE id = $1`, active)

	if err := onContributors(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		id   int64
		kept int64
	}{
		"live entry": {live, 1}, "closed, 25 months idle": {old, 0}, "closed, 23 months idle": {recent, 1},
		"also holds a listed_code claim": {mixed, 1}, "has an open post": {openPost, 1},
		"has an open suggestion": {openSuggestion, 1}, "has an open submission": {openSubmission, 1}, "recently active": {active, 1},
	} {
		if got := count(t, e, `SELECT count(*) FROM lst_contributors WHERE id = $1`, c.id); got != c.kept {
			t.Errorf("%s: kept %d, want %d", name, got, c.kept)
		}
	}
	if got := count(t, e, `SELECT count(*) FROM lst_entry_expiry`); got != 8 {
		t.Errorf("expiry rows = %d, want all 8 (they live with the entry)", got)
	}
}
