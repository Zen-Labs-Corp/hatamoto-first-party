package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	entryOne = "11111111-2222-3333-4444-555555555555"
	entryTwo = "11111111-2222-3333-4444-666666666666"
)

func entriesPage(t *testing.T, sid string) (map[string]any, string) {
	t.Helper()
	p := sdk.PageContext{Path: "/employers", Query: map[string]string{}, Blocks: []sdk.Block{dashBlock("")}, Cookies: map[string]string{"sid": sid}}
	out, _ := searchPage(p)
	return dashLst(t, out), renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
}

func seedManaged(t *testing.T, e *pgEnvT, id string, cid int64, status, endsAt string) {
	t.Helper()
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, name, path, status) VALUES ($1, 'listing', $2, '/jobs/'||$1, $3)`, id, "Job "+id[len(id)-3:], status)
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ($1, $2, 'submission', 'approved', 1)`, id, cid)
	seed(t, e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ($1, $2::date, 1, 30, 'open')`, id, endsAt)
}

func TestPGDashboardEntriesTable(t *testing.T) {
	e, _, _, _ := pgSigninHost(t)
	a, sid := pgClaimer(t, e, "a@example.com")
	b, _ := pgClaimer(t, e, "b@example.com")
	seedManaged(t, e, entryOne, a, "open", "2999-01-01")
	seedManaged(t, e, entryTwo, a, "closed", "2020-01-01")
	seedManaged(t, e, "11111111-2222-3333-4444-777777777777", b, "open", "2999-01-01")
	seed(t, e, `INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, attrs, state) VALUES ($1, 'create', 'listing', 'Draft post', '{}', 'draft')`, a)
	seed(t, e, `INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, attrs, state, reason) VALUES ($1, 'create', 'listing', 'Held post', '{}', 'waiting_review', 'first_post')`, a)
	seed(t, e, `INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, attrs, state, decided_at) VALUES ($1, 'create', 'listing', 'Old no', '{}', 'rejected', now() - interval '40 days')`, a)

	l, html := entriesPage(t, sid)
	if l["entries"] == nil {
		t.Fatalf("no entries table: %v", l)
	}
	for _, want := range []string{"Your entries", "Job 555", "Job 666", "Draft post", "Held post", "Live", "Closed", "In review", "Draft",
		`action="/p/listings/c/entry/` + entryOne + `/close"`, `action="/p/listings/c/entry/` + entryTwo + `/renew"`,
		`href="/jobs/` + entryOne + `"`, "Your live entries stay until they expire."} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	for _, bad := range []string{"Job 777", "Old no", `/entry/` + entryOne + `/renew"`, `/entry/` + entryTwo + `/close"`} {
		if strings.Contains(html, bad) {
			t.Errorf("html has %q", bad)
		}
	}
	if n := strings.Count(html, "Job 555"); n != 1 {
		t.Errorf("a posted entry is listed %d times, want once (table only)", n)
	}
	if strings.Count(html, `<td>-</td>`) < 4 {
		t.Errorf("responses and clicks are not '-': %s", html)
	}

	seed(t, e, `UPDATE lst_claims SET status = 'revoked', slot = NULL WHERE entity_id = $1`, entryTwo)
	if _, html := entriesPage(t, sid); strings.Contains(html, "Job 666") {
		t.Error("a revoked claim still lists the entry")
	}
}

func TestPGDashboardWithoutPostsIsUnchanged(t *testing.T) {
	e, _, _, _ := pgSigninHost(t)
	a, sid := pgClaimer(t, e, "a@example.com")
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, name, path, status) VALUES ($1, 'listing', 'Plain shop', '/shop', 'published')`, entryOne)
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ($1, $2, 'listed_code', 'approved', 1)`, entryOne, a)
	l, html := entriesPage(t, sid)
	if l["entries"] != nil || strings.Contains(html, "lst-dash-entries") || strings.Contains(html, "stay until they expire") {
		t.Errorf("entries shown without posts: %s", html)
	}
	if !strings.Contains(html, "Plain shop") {
		t.Error("the claim is not listed")
	}
}

func TestPGDashboardBusyEntryHasNoActions(t *testing.T) {
	e, _, _, _ := pgSigninHost(t)
	a, sid := pgClaimer(t, e, "a@example.com")
	seedManaged(t, e, entryOne, a, "open", "2999-01-01")
	seed(t, e, `INSERT INTO lst_pending (kind, action, entity_id, schema_slug, name, attrs, state) VALUES ('update', 'expire', $1, 'listing', '-', '{}', 'queued')`, entryOne)
	_, html := entriesPage(t, sid)
	if !strings.Contains(html, "Change waiting") || strings.Contains(html, "/close") {
		t.Errorf("busy entry: %s", html)
	}
}

func TestDashboardNoEntryLineOnlyWhenNothingListed(t *testing.T) {
	dash := map[string]any{"title": "Account", "claims": []map[string]any{}, "empty": "You manage no entry yet.", "fairness": "f"}
	render := func(entries map[string]any) string {
		lst := map[string]any{"mode": "dashboard", "dash": dash}
		if entries != nil {
			lst["entries"] = entries
		}
		return renderSection(t, "contributor_dashboard", map[string]any{"lst": lst})
	}
	rows := map[string]any{"title": "Your entries", "items": []map[string]any{{"name": "Job", "status": "Live"}}}
	if html := render(rows); strings.Contains(html, "You manage no entry yet.") {
		t.Errorf("the empty line contradicts the entries table: %s", html)
	}
	if html := render(nil); !strings.Contains(html, "You manage no entry yet.") {
		t.Errorf("the empty line is gone with nothing listed: %s", html)
	}
}

func TestPGDashboardFeatureButton(t *testing.T) {
	e, _, _, _ := pgSigninHost(t)
	a, sid := pgClaimer(t, e, "a@example.com")
	seedManaged(t, e, entryOne, a, "open", "2999-01-01")
	seedManaged(t, e, entryTwo, a, "closed", "2020-01-01")
	feature := `action="/p/listings/c/entry/` + entryOne + `/feature"`
	if _, html := entriesPage(t, sid); strings.Contains(html, "/feature\"") {
		t.Errorf("a Feature button without a feature credit: %s", html)
	}
	seed(t, e, `INSERT INTO lst_credit_plans (title, price_minor, currency, credits, days, featured_days, created_at, updated_at) VALUES ('Boost', 500, 'GBP', 0, 30, 7, now(), now())`)
	id := ledgerPurchase(t, e, a, 1, "cs_dash", 0)
	seed(t, e, "UPDATE lst_credits SET kind = 'feature', featured_days = 7 WHERE id = $1", id)
	if got, err := ledgerGrant(id, "cs_dash", "pi_1", 500, now()); err != nil || got == nil {
		t.Fatalf("grant = %v, %v", got, err)
	}
	_, html := entriesPage(t, sid)
	if !strings.Contains(html, feature) || !strings.Contains(html, "lst-dash-feature") || !strings.Contains(html, ">Feature<") {
		t.Errorf("no Feature button for the live entry: %s", html)
	}
	if strings.Contains(html, `/entry/`+entryTwo+`/feature"`) {
		t.Error("a Feature button on a closed entry")
	}
}

func entryRows(t *testing.T, l map[string]any) map[string]map[string]any {
	t.Helper()
	box, _ := l["entries"].(map[string]any)
	rows, _ := box["rows"].([]map[string]any)
	out := map[string]map[string]any{}
	for _, r := range rows {
		out[r["name"].(string)] = r
	}
	return out
}

func TestPGDashboardEntriesCounts(t *testing.T) {
	e, _, _, _ := pgSigninHost(t)
	a, sidA := pgClaimer(t, e, "a@example.com")
	b, sidB := pgClaimer(t, e, "b@example.com")
	seedManaged(t, e, entryOne, a, "open", "2999-01-01")
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ($1, $2, 'listed_code', 'approved', 2)`, entryOne, b)
	seedManaged(t, e, entryTwo, b, "open", "2999-01-01")
	seed(t, e, `INSERT INTO lst_pending (contributor_id, kind, schema_slug, name, attrs, state) VALUES ($1, 'create', 'listing', 'Draft post', '{}', 'draft')`, a)
	for _, id := range []string{"1", "2"} {
		seed(t, e, `INSERT INTO lst_enquiries (submission_id, form_slug, entity_id, kind, routed) VALUES ($1, 'f', $2, '', 'submitter')`, "s"+id, entryOne)
		seed(t, e, `INSERT INTO lst_responses (enquiry_id, entity_id, contributor_id) SELECT id, $1, $2 FROM lst_enquiries WHERE submission_id = $3`, entryOne, a, "s"+id)
	}
	seed(t, e, `INSERT INTO lst_out_clicks (entity_id, day, count) VALUES ($1, '2026-01-01', 2), ($1, '2026-01-02', 3)`, entryOne)

	l, _ := entriesPage(t, sidA)
	rows := entryRows(t, l)
	mine := rows["Job 555"]
	if mine["responses"] != "2" || mine["clicks"] != "5" {
		t.Errorf("counts = %v/%v, want 2/5", mine["responses"], mine["clicks"])
	}
	if href, _ := mine["responses_href"].(string); !strings.HasPrefix(href, "/employers?t=") {
		t.Errorf("responses_href = %q", href)
	}
	if d := rows["Draft post"]; d["responses"] != "-" || d["clicks"] != "-" || d["responses_href"] != nil {
		t.Errorf("post row = %v", d)
	}

	l, _ = entriesPage(t, sidB)
	rows = entryRows(t, l)
	if other := rows["Job 555"]; other["responses"] != "2" || other["clicks"] != "5" || other["responses_href"] != nil {
		t.Errorf("co-manager row = %v, want counts and no link", other)
	}
	if own := rows["Job 666"]; own["responses"] != "0" || own["responses_href"] == nil {
		t.Errorf("own row = %v", own)
	}
}
