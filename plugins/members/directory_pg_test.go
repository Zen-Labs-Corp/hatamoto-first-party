package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// listAll gives every seeded member a listed listing named after the address.
func listAll(t *testing.T, e *pgEnv) {
	t.Helper()
	seed(t, e, `INSERT INTO listings (member_id, slug, name, state, approved_at, member_since_year) `+
		`SELECT id, 'm-' || id, email, 'listed', now(), 2020 FROM members`)
}

// TestDirectoryCurrentPlanMatchesHoldsPaidPg: for every plan state, at several
// graces, the directory page, the profile and the sitemap list the members
// holdsPaid grants, and only active ones.
func TestDirectoryCurrentPlanMatchesHoldsPaidPg(t *testing.T) {
	e := openPG(t)
	useClock(t, clock0)
	seedPaidRows(t, e)
	seed(t, e, `INSERT INTO members (email, status, source, added_by, plan_status, tier_slug) VALUES ('pending-paid@example.com', 'pending', '', 'form', 'active', 'gold')`)
	listAll(t, e)
	for _, grace := range []int{7, 1, 0, 30} {
		g := grace
		s := settings{DirectoryEnabled: true, PastDueGraceDays: &g}
		var want []string
		for _, r := range paidRows {
			if paid, _ := holdsPaid(r.plan(), clock0, grace); paid {
				want = append(want, r.email)
			}
		}
		slices.Sort(want)
		page, err := loadDirectoryPage(dirQuery{}, normaliseFields(nil), s)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, r := range page.Rows {
			got = append(got, r.Name)
			p, err := loadDirectoryProfile(r.Slug, s)
			if err != nil || p == nil {
				t.Errorf("grace %d: %s listed but its profile is %v %v", grace, r.Name, p, err)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) || page.Count != len(want) {
			t.Errorf("grace %d:\n sql %v\n go  %v", grace, got, want)
		}
		var slugs []struct{ Slug string }
		if err := dbJSON(sqlDirectorySitemap, &slugs, timeArg(clock0), grace); err != nil || len(slugs) != len(want) {
			t.Errorf("grace %d: sitemap rows %d %v, want %d", grace, len(slugs), err, len(want))
		}
		for _, r := range paidRows {
			if paid, _ := holdsPaid(r.plan(), clock0, grace); paid {
				continue
			}
			id := count(t, e, `SELECT id FROM members WHERE email = $1`, r.email)
			if p, err := loadDirectoryProfile(fmt.Sprintf("m-%d", id), s); err != nil || p != nil {
				t.Errorf("grace %d: %s has no current plan but its profile shows (%v)", grace, r.email, err)
			}
		}
	}
}

// TestDirectoryStatesPg: only listed listings show, an edit keeps a listing
// listed, a raised consent version does not unlist, a first listing waits.
func TestDirectoryStatesPg(t *testing.T) {
	e := openPG(t)
	useClock(t, clock0)
	seed(t, e, `INSERT INTO members (email, status, source, added_by, plan_status, tier_slug) `+
		`SELECT 'p' || g || '@example.com', 'active', '', 'form', 'active', 'gold' FROM generate_series(1, 3) g`)
	ids := map[string]int64{}
	for _, n := range []string{"p1", "p2", "p3"} {
		ids[n] = count(t, e, `SELECT id FROM members WHERE email = $1`, n+"@example.com")
	}
	s := settings{DirectoryEnabled: true}
	list := func() []string {
		page, err := loadDirectoryPage(dirQuery{}, normaliseFields(nil), s)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, r := range page.Rows {
			names = append(names, r.Name)
		}
		return names
	}
	// A first listing waits while approval is on.
	if err := saveListing(ids["p1"], "Oak", nil, true, s); err != nil {
		t.Fatal(err)
	}
	if got := list(); len(got) != 0 {
		t.Fatalf("pending listing shows: %v", got)
	}
	if err := approveListing(ids["p1"], "Oak", clock0); err != nil {
		t.Fatal(err)
	}
	if got := list(); !slices.Equal(got, []string{"Oak"}) {
		t.Fatalf("approved listing: %v", got)
	}
	// An edit stays listed and stamps changed_at.
	later := clock0.Add(time.Hour)
	useClock(t, later)
	if err := saveListing(ids["p1"], "Oak Co", []listingValue{{Key: "town", Value: "Leeds"}}, false, s); err != nil {
		t.Fatal(err)
	}
	if got := list(); !slices.Equal(got, []string{"Oak Co"}) {
		t.Fatalf("edited listing: %v", got)
	}
	if n := count(t, e, `SELECT count(*) FROM listings WHERE member_id = $1 AND changed_at = $2`, ids["p1"], later); n != 1 {
		t.Errorf("changed_at not set: %d", n)
	}
	// A raised wording version asks again and does not unlist.
	s.DirectoryConsentVersion = 2
	if err := saveListing(ids["p1"], "Oak Co", nil, false, s); err == nil {
		t.Error("a raised consent version should ask again")
	}
	if got := list(); !slices.Equal(got, []string{"Oak Co"}) {
		t.Errorf("a raised version unlisted: %v", got)
	}
	if err := saveListing(ids["p1"], "Oak Co", nil, true, s); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM listing_consents WHERE member_id = $1`, ids["p1"]); n != 2 {
		t.Errorf("consents %d, want 2", n)
	}
	// Office hide, then back; a hidden listing keeps its slug.
	seed(t, e, `UPDATE listings SET state = 'hidden' WHERE member_id = $1`, ids["p1"])
	if got := list(); len(got) != 0 {
		t.Errorf("hidden listing shows: %v", got)
	}
	seed(t, e, `UPDATE listings SET state = 'listed' WHERE member_id = $1`, ids["p1"])
	// Withdrawal deletes the listing and values, keeps the consents stamped.
	if err := withdrawListing(ids["p1"]); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT (SELECT count(*) FROM listings) + (SELECT count(*) FROM listing_values)`); n != 0 {
		t.Errorf("withdraw left %d rows", n)
	}
	if n := count(t, e, `SELECT count(*) FROM listing_consents WHERE withdrawn_at IS NOT NULL`); n != 2 {
		t.Errorf("withdrawn consents %d, want 2", n)
	}
}

// TestDirectoryHideSurvivesWithdrawPg: with approval off, a listing the office
// hid stays hidden after remove and add, and cannot be unhidden without consent.
func TestDirectoryHideSurvivesWithdrawPg(t *testing.T) {
	e := openPG(t)
	useClock(t, clock0)
	seed(t, e, `INSERT INTO members (email, status, source, added_by, plan_status, tier_slug) VALUES ('h@example.com', 'active', '', 'form', 'active', 'gold')`)
	id := count(t, e, `SELECT id FROM members WHERE email = 'h@example.com'`)
	off := false
	s := settings{DirectoryEnabled: true, DirectoryApproval: &off}
	if err := saveListing(id, "Hid", nil, true, s); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE listings SET state = 'hidden'`)
	if err := withdrawListing(id); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM listing_values`); n != 0 {
		t.Errorf("withdraw left %d values", n)
	}
	if err := dbExec(sqlListingUnhide, id); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM listings WHERE state = 'hidden'`); n != 1 {
		t.Error("the office could unhide a listing nobody consents to")
	}
	if err := saveListing(id, "Hid", nil, true, s); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM listings WHERE state = 'hidden'`); n != 1 {
		t.Errorf("a hidden listing went live by remove and add")
	}
}

// TestDirectoryExpiredCompTierPg: the tier badge and the type filter follow the
// paid tier once a comp has lapsed, and the comp tier while it is live.
func TestDirectoryExpiredCompTierPg(t *testing.T) {
	e := openPG(t)
	useClock(t, clock0)
	seed(t, e, `INSERT INTO members (email, status, source, added_by, plan_status, tier_slug, comp_tier, comp_until) VALUES `+
		`('old@example.com', 'active', '', 'form', 'active', 'silver', 'gold', $1), `+
		`('live@example.com', 'active', '', 'form', 'active', 'silver', 'gold', $2)`, clock0.Add(-24*time.Hour), clock0.Add(24*time.Hour))
	s := settings{DirectoryEnabled: true}
	for _, n := range []string{"old", "live"} {
		id := count(t, e, `SELECT id FROM members WHERE email = $1`, n+"@example.com")
		if err := saveListing(id, n, nil, true, settings{DirectoryEnabled: true, DirectoryApproval: new(bool)}); err != nil {
			t.Fatal(err)
		}
	}
	tiers := func(typ string) map[string]string {
		page, err := loadDirectoryPage(dirQuery{Type: typ}, normaliseFields(nil), s)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, r := range page.Rows {
			out[r.Name] = r.Tier
		}
		return out
	}
	if got := tiers(""); got["old"] != "silver" || got["live"] != "gold" {
		t.Errorf("tiers %v", got)
	}
	if got := tiers("gold"); len(got) != 1 || got["live"] != "gold" {
		t.Errorf("type=gold %v", got)
	}
	if got := tiers("silver"); len(got) != 1 || got["old"] != "silver" {
		t.Errorf("type=silver %v", got)
	}
}

// TestDirectoryAdminListOrderPg: the 200-row cap keeps the oldest waiting
// listings, and the other views the first names.
func TestDirectoryAdminListOrderPg(t *testing.T) {
	e := openPG(t)
	useClock(t, clock0)
	seed(t, e, `INSERT INTO members (email, status, source, added_by) SELECT 'a' || g || '@example.com', 'active', '', 'form' FROM generate_series(1, 250) g`)
	// The newest listing has the first name; the oldest has the last.
	seed(t, e, `INSERT INTO listings (member_id, name, state, created_at) SELECT id, 'n' || lpad((251 - row_number() OVER (ORDER BY id))::text, 3, '0'), 'pending', $1::timestamptz + id * interval '1 minute' FROM members`, clock0)
	oldest := count(t, e, `SELECT min(member_id) FROM listings`)
	var out struct {
		Rows []struct {
			MemberID int64 `json:"member_id"`
		} `json:"rows"`
	}
	if err := dbJSON(sqlAdminDirectory, &out, "waiting"); err != nil {
		t.Fatal(err)
	}
	if len(out.Rows) != 200 || out.Rows[0].MemberID != oldest {
		t.Fatalf("%d rows, first %d, want the oldest %d", len(out.Rows), out.Rows[0].MemberID, oldest)
	}
	seed(t, e, `UPDATE listings SET state = 'listed'`)
	if err := dbJSON(sqlAdminDirectory, &out, "listed"); err != nil {
		t.Fatal(err)
	}
	last := count(t, e, `SELECT member_id FROM listings WHERE name = 'n200'`)
	if !slices.ContainsFunc(out.Rows, func(r struct {
		MemberID int64 `json:"member_id"`
	}) bool {
		return r.MemberID == last
	}) {
		t.Error("the listed view must keep the first 200 names")
	}
	if n := count(t, e, `SELECT member_id FROM listings WHERE name = 'n201'`); slices.ContainsFunc(out.Rows, func(r struct {
		MemberID int64 `json:"member_id"`
	}) bool {
		return r.MemberID == n
	}) {
		t.Error("the listed view kept a name past the cap")
	}
}

// TestDirectoryLeakPg: members-only values never reach an anonymous, free or
// lapsed viewer, on the real statements; a current member sees them.
func TestDirectoryLeakPg(t *testing.T) {
	e := openPG(t)
	useClock(t, clock0)
	const secret = "https://secret.example/only-for-members"
	seed(t, e, `INSERT INTO members (email, status, source, added_by, plan_status, tier_slug) VALUES ('a@example.com', 'active', '', 'form', 'active', 'gold')`)
	listAll(t, e)
	seed(t, e, `INSERT INTO listing_values (member_id, field_key, value) SELECT member_id, 'town', 'Leeds' FROM listings`)
	seed(t, e, `INSERT INTO listing_values (member_id, field_key, value) SELECT member_id, 'secret', $1 FROM listings`, secret)
	d := normaliseFields([]directoryField{
		{Key: "town", Label: "Town", Kind: "text", Visibility: "public"},
		{Key: "secret", Label: "Secret", Kind: "url", Visibility: "members"},
	})
	s := settings{DirectoryEnabled: true}
	slug := fmt.Sprintf("m-%d", count(t, e, `SELECT member_id FROM listings`))
	for name, v := range map[string]dirViewer{
		"anonymous": {Anonymous: true}, "free": {MemberID: 5}, "lapsed": {MemberID: 6}, "current": {MemberID: 7, Current: true},
	} {
		seen := mustJSON(directoryContent(dirQuery{Q: "secret.example"}, v, d, s)) + mustJSON(profileContent(slug, v, d, s))
		if has := strings.Contains(seen, secret); has != v.Current {
			t.Errorf("%s: secret visible = %v", name, has)
		}
		if !strings.Contains(seen, "Leeds") {
			t.Errorf("%s: the public value is missing", name)
		}
	}
	// The search reads public values only: a members-only value finds nothing.
	page, err := loadDirectoryPage(dirQuery{Q: "only-for-members"}, d, s)
	if err != nil || page.Count != 0 {
		t.Errorf("search matched a members-only value: %d %v", page.Count, err)
	}
	if page, err = loadDirectoryPage(dirQuery{Q: "leeds"}, d, s); err != nil || page.Count != 1 {
		t.Errorf("search missed a public value: %d %v", page.Count, err)
	}
}

// TestDirectoryQueryBudgetPg: 500 listings, a page with a search and a filter
// answers in under 150 ms at the 95th percentile, and an index can serve it.
func TestDirectoryQueryBudgetPg(t *testing.T) {
	e := openPG(t)
	useClock(t, clock0)
	seed(t, e, `INSERT INTO members (email, status, source, added_by, plan_status, tier_slug) `+
		`SELECT 'b' || g || '@example.com', 'active', '', 'form', 'active', 'gold' FROM generate_series(1, 500) g`)
	seed(t, e, `INSERT INTO listings (member_id, slug, name, state, approved_at) SELECT id, 'm-' || id, 'Member ' || id, 'listed', now() FROM members`)
	seed(t, e, `INSERT INTO listing_values (member_id, field_key, value) SELECT member_id, 'sector', CASE WHEN member_id % 2 = 0 THEN 'maker' ELSE 'merchant' END FROM listings`)
	seed(t, e, `INSERT INTO listing_values (member_id, field_key, value) SELECT member_id, 'town', 'Town ' || (member_id % 50) FROM listings`)
	seed(t, e, `ANALYZE`)
	d := normaliseFields([]directoryField{
		{Key: "sector", Label: "Sector", Kind: "select", Options: []string{"maker", "merchant"}, Visibility: "public", Filter: true},
		{Key: "town", Label: "Town", Kind: "text", Visibility: "public"},
	})
	s := settings{DirectoryEnabled: true}
	q := dirQuery{Q: "town 4", F1: "maker"}
	var took []time.Duration
	for range 20 {
		start := time.Now()
		page, err := loadDirectoryPage(q, d, s)
		took = append(took, time.Since(start))
		if err != nil || page.Count == 0 {
			t.Fatalf("page: %d %v", page.Count, err)
		}
	}
	slices.Sort(took)
	if p95 := took[18]; p95 > 150*time.Millisecond {
		t.Errorf("p95 %v, want under 150ms", p95)
	}

	// With so few rows the planner may prefer a scan: forbid it to show an index can serve the page.
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, stmt := range []string{"SET LOCAL search_path = " + e.schema, "SET LOCAL enable_seqscan = off"} {
		if _, err := tx.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := tx.Query(ctx, "EXPLAIN "+sqlDirectoryPage, timeArg(clock0), 7, "%town 4%", `["sector","town"]`, "", "", "sector", "maker", "", "", 24, 0)
	if err != nil {
		t.Fatal(err)
	}
	var plan []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, line)
	}
	rows.Close()
	if text := strings.Join(plan, "\n"); !strings.Contains(strings.ToLower(text), "index") {
		t.Errorf("no index in the plan:\n%s", text)
	}
}

// TestDirectoryErasePg: deleting the member removes the listing, its values
// and its consents.
func TestDirectoryErasePg(t *testing.T) {
	e := openPG(t)
	useClock(t, clock0)
	seed(t, e, `INSERT INTO members (email, status, source, added_by, plan_status) VALUES ('gone@example.com', 'active', '', 'form', 'active')`)
	listAll(t, e)
	seed(t, e, `INSERT INTO listing_values (member_id, field_key, value) SELECT member_id, 'town', 'Leeds' FROM listings`)
	seed(t, e, `INSERT INTO listing_consents (member_id, version) SELECT member_id, 1 FROM listings`)
	id := count(t, e, `SELECT id FROM members`)
	if err := dbExec(sqlEraseMember, id); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT (SELECT count(*) FROM listings) + (SELECT count(*) FROM listing_values) + (SELECT count(*) FROM listing_consents)`); n != 0 {
		t.Errorf("erase left %d directory rows", n)
	}
}
