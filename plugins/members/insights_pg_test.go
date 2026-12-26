package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// Real-Postgres checks of the aggregate SQL behind the dashboard and the
// import. Every expected number is worked out by hand in the comment beside
// it. They skip when MEMBERS_TEST_DATABASE_URL is unset (newsletter_pg_test.go).

const insightsTiers = `INSERT INTO tiers (slug, name, currency, monthly_amount, annual_amount) VALUES ` +
	`('plus', 'Plus', 'EUR', 900, 9600), ('usd', 'Dollar', 'USD', 500, NULL)`

// pgMember inserts one member. A non-empty tier gives it a plan with the status
// and interval; created is the member's created_at.
func pgMember(t *testing.T, e *pgEnv, email, status, source, addedBy, created, tier, plan, interval string) {
	t.Helper()
	seed(t, e, `INSERT INTO members (email, status, source, added_by, created_at, tier_slug, plan_status, plan_interval) `+
		`VALUES ($1, $2, $3, $4, $5::timestamptz, nullif($6, ''), nullif($7, ''), nullif($8, ''))`,
		email, status, source, addedBy, created, tier, plan, interval)
}

func pgSnapshot(t *testing.T, e *pgEnv, day string) (members, paid, free, comp, mrr, churned, newPaid int64, currency string, estimated bool) {
	t.Helper()
	var out struct {
		Members, Paid, Free, Comp, MRR, Churned, NewPaid int64
		Currency                                         string
		Estimated                                        bool
	}
	err := dbJSON(`SELECT to_jsonb(s) FROM (SELECT members AS "Members", paid AS "Paid", free AS "Free", comp AS "Comp", mrr_minor AS "MRR", `+
		`churned AS "Churned", new_paid AS "NewPaid", currency AS "Currency", mrr_estimated AS "Estimated" FROM snapshots WHERE day = $1::date) s`, &out, day)
	if err != nil {
		t.Fatalf("snapshot %s: %v", day, err)
	}
	return out.Members, out.Paid, out.Free, out.Comp, out.MRR, out.Churned, out.NewPaid, out.Currency, out.Estimated
}

func TestSnapshotCronPG(t *testing.T) {
	e := openPG(t)
	day := time.Date(2027, 3, 15, 0, 0, 0, 0, time.UTC)
	clock := useClock(t, day.Add(12*time.Hour))
	seed(t, e, insightsTiers)
	created := "2027-01-10T00:00:00Z"
	pgMember(t, e, "m1@example.com", "active", "/a", "form", created, "plus", "active", "month")   // paid, 900 a month
	pgMember(t, e, "m2@example.com", "active", "/a", "form", created, "plus", "active", "month")   // paid, 900
	pgMember(t, e, "m3@example.com", "active", "/a", "form", created, "plus", "active", "year")    // paid, 9600 / 12 = 800
	pgMember(t, e, "m4@example.com", "active", "/a", "form", created, "plus", "trialing", "month") // trial: not paid
	pgMember(t, e, "m5@example.com", "active", "/a", "form", created, "", "", "")                  // comp below
	pgMember(t, e, "m6@example.com", "active", "/a", "form", created, "usd", "active", "month")    // paid, 500 USD
	pgMember(t, e, "m8@example.com", "active", "/a", "form", created, "plus", "active", "month")   // paid and comped: counts, adds no MRR
	pgMember(t, e, "wait@example.com", "pending", "/a", "form", created, "", "", "")               // pending: not a member yet
	seed(t, e, `UPDATE members SET comp_tier = 'plus' WHERE email IN ('m5@example.com', 'm8@example.com')`)
	// An import created today with a plan that had already ended: it did not churn here.
	pgMember(t, e, "c@example.com", "active", "", "import", "2027-03-15T08:00:00Z", "plus", "canceled", "month")
	seed(t, e, `UPDATE members SET plan_event_at = '2027-03-15T08:00:00Z' WHERE email = 'c@example.com'`)

	// Run 1: members = m1..m6, m8, c = 8; paid = m1, m2, m3, m6, m8 = 5; comp = m5 = 1
	// (m8 is paid); free = 8 - 5 - 1 = 2 (m4, c). MRR: EUR 900 + 900 + 800 = 2600, USD 500.
	if err := snapshotOnce(*clock); err != nil {
		t.Fatal(err)
	}
	if err := snapshotOnce(*clock); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM snapshots`); n != 1 {
		t.Fatalf("%d rows after two runs the same day", n)
	}
	mem, paid, free, comp, mrr, churned, newPaid, cur, est := pgSnapshot(t, e, "2027-03-15")
	if mem != 8 || paid != 5 || free != 2 || comp != 1 || mrr != 2600 || cur != "EUR" || est || churned != 0 || newPaid != 0 {
		t.Fatalf("run 1: members %d paid %d free %d comp %d mrr %d %s est %v churned %d new %d", mem, paid, free, comp, mrr, cur, est, churned, newPaid)
	}

	// m2 cancels at 09:00. Yesterday had 3 paid. paid = 4, churned = 1 (c is an import, not counted),
	// new_paid = max(0, 4 - 3 + 1) = 2. MRR EUR = 900 + 800 = 1700.
	seed(t, e, `INSERT INTO snapshots (day, members, paid, updated_at) VALUES ('2027-03-14', 8, 3, now())`)
	seed(t, e, `UPDATE members SET plan_status = 'canceled', plan_event_at = '2027-03-15T09:00:00Z' WHERE email = 'm2@example.com'`)
	if err := snapshotOnce(*clock); err != nil {
		t.Fatal(err)
	}
	mem, paid, free, comp, mrr, churned, newPaid, _, _ = pgSnapshot(t, e, "2027-03-15")
	if mem != 8 || paid != 4 || free != 3 || comp != 1 || mrr != 1700 || churned != 1 || newPaid != 2 {
		t.Fatalf("run 2: members %d paid %d free %d comp %d mrr %d churned %d new %d", mem, paid, free, comp, mrr, churned, newPaid)
	}

	// A renewal moves plan_event_at of a live plan: neither churned nor new_paid change.
	seed(t, e, `UPDATE members SET plan_event_at = '2027-03-15T10:00:00Z' WHERE email = 'm1@example.com'`)
	if err := snapshotOnce(*clock); err != nil {
		t.Fatal(err)
	}
	_, paid, _, _, _, churned, newPaid, _, _ = pgSnapshot(t, e, "2027-03-15")
	if paid != 4 || churned != 1 || newPaid != 2 {
		t.Fatalf("renewal: paid %d churned %d new %d", paid, churned, newPaid)
	}

	// Next day, 00:00:01: a new row; yesterday is finalised. A paid member with no interval
	// is priced by the tier's monthly amount and flagged: EUR 900 + 800 + 900 = 2600, estimated.
	// paid = m1, m3, m6, m8, m7 = 5; members 9; comp 1; free = 9 - 5 - 1 = 3 (m4, m2, c);
	// churned 0 (m2 left yesterday); new_paid = 5 - 4 + 0 = 1.
	pgMember(t, e, "m7@example.com", "active", "/a", "form", created, "plus", "active", "")
	*clock = day.AddDate(0, 0, 1).Add(time.Second)
	if err := snapshotOnce(*clock); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM snapshots`); n != 3 {
		t.Fatalf("%d rows on the second day", n)
	}
	mem, paid, free, comp, mrr, churned, newPaid, cur, est = pgSnapshot(t, e, "2027-03-16")
	if mem != 9 || paid != 5 || free != 3 || comp != 1 || mrr != 2600 || cur != "EUR" || !est || churned != 0 || newPaid != 1 {
		t.Fatalf("day 2: members %d paid %d free %d comp %d mrr %d %s est %v churned %d new %d", mem, paid, free, comp, mrr, cur, est, churned, newPaid)
	}
	// Yesterday, finalised: churned 1, new_paid = 4 - 3 + 1 = 2.
	_, paid, _, _, _, churned, newPaid, _, _ = pgSnapshot(t, e, "2027-03-15")
	if paid != 4 || churned != 1 || newPaid != 2 {
		t.Fatalf("finalised: paid %d churned %d new %d", paid, churned, newPaid)
	}
}

// pgPaths answers entities.get by path for the posts route, as the host does
// for published entities; any other path is not found.
func pgPaths(t *testing.T, known map[string]string) {
	t.Helper()
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if m, ok := args.(map[string]string); ok && fn == sdk.FnEntitiesGet && m["path"] != "" {
			id, ok := known[m["path"]]
			if !ok {
				return &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such entry"}
			}
			return json.Unmarshal([]byte(fmt.Sprintf(`{"id":%q,"name":"Post %s","path":%q}`, id, id, m["path"])), out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
}

func TestInsightsPG(t *testing.T) {
	e := openPG(t)
	// Now is 2027-03-15 12:00 UTC: the 30 day window opens 2027-02-13, the 90 day one 2026-12-15.
	useClock(t, time.Date(2027, 3, 15, 12, 0, 0, 0, time.UTC))
	pgPaths(t, map[string]string{"/a": "e1"})
	seed(t, e, insightsTiers)
	recent := "2027-03-05T00:00:00Z"                                                            // 10 days ago
	pgMember(t, e, "a1@example.com", "active", "/a", "form", recent, "plus", "active", "month") // paid, EUR 900
	pgMember(t, e, "a2@example.com", "active", "/a", "form", recent, "", "", "")
	pgMember(t, e, "a3@example.com", "active", "/a", "form", recent, "", "", "")
	pgMember(t, e, "b1@example.com", "active", "/b", "form", recent, "", "", "")
	pgMember(t, e, "i1@example.com", "active", "", "import", recent, "", "", "")
	pgMember(t, e, "i2@example.com", "unsubscribed", "", "import", recent, "", "", "")
	pgMember(t, e, "ad@example.com", "active", "", "admin", recent, "", "", "")
	pgMember(t, e, "co@example.com", "active", "checkout", "form", recent, "plus", "active", "year") // paid, EUR 9600 / 12 = 800
	pgMember(t, e, "wait@example.com", "pending", "/a", "form", recent, "", "", "")                  // not confirmed: no signup
	pgMember(t, e, "old@example.com", "active", "/old", "form", "2026-12-01T00:00:00Z", "", "", "")  // 104 days ago: outside both windows

	// 31 snapshots, 2027-02-13 .. 2027-03-15: 100 paid, MRR 2000 EUR; 2 members left on three days.
	seed(t, e, `INSERT INTO snapshots (day, members, paid, free, comp, mrr_minor, currency, churned, updated_at) `+
		`SELECT d::date, 500, 100, 400, 0, 2000, 'EUR', CASE WHEN d::date IN ('2027-02-20', '2027-03-01', '2027-03-10') THEN 2 ELSE 0 END, now() `+
		`FROM generate_series('2027-02-13'::date, '2027-03-15'::date, '1 day') d`)
	if n := count(t, e, `SELECT count(*) FROM snapshots`); n != 31 {
		t.Fatalf("%d snapshots seeded", n)
	}

	code, got := adminGet(t, "/admin/insights", asOwner, nil)
	if code != 200 {
		t.Fatalf("%d %v", code, got)
	}
	want := map[string]any{
		"members":     9.0,   // a1 a2 a3 b1 i1 i2 ad co old (the pending one is not a member)
		"members_30d": 8.0,   // all but old
		"paid":        2.0,   // a1, co
		"paid_delta":  -98.0, // 2 now - 100 on 2027-02-13
		// Six members left after the base day, 100 paid at the base: 6 / 100.
		"churn_pct": 6.0, "churn_note": "",
		"mrr_change_pct": -15.0, // EUR 900 + 800 = 1700 now against 2000: -300 / 2000
		// Signups of the 90 days that are not imports, checkouts or pending: a1 a2 a3 b1 ad = 5, one paid now (a1): 1 / 5.
		"free_to_paid_pct": 20.0,
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %v, want %v", k, got[k], w)
		}
	}
	mrr, _ := got["mrr"].([]any)
	if len(mrr) != 1 || mrr[0].(map[string]any)["currency"] != "EUR" || mrr[0].(map[string]any)["minor"] != 1700.0 || mrr[0].(map[string]any)["estimated"] != false {
		t.Errorf("mrr %v", got["mrr"])
	}
	// 2027-03-15 is a Monday: ISO week 11 holds only the 15th (500 members, 100 paid).
	weeks, _ := got["weeks"].([]any)
	if len(weeks) == 0 {
		t.Fatal("no weeks")
	}
	if w := weeks[len(weeks)-1].(map[string]any); w["week"] != "2027-W11" || w["members"] != 500.0 || w["paid"] != 100.0 {
		t.Errorf("last week %v", w)
	}

	// Posts: /a has a1 a2 a3 (the pending one is no signup), one paid; /b has b1; /old is outside the window.
	// Issue for e1: 6 sends, 5 sent (3 opened, 1 clicked), 1 still queued: 3 / 5 = 60.0 %.
	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider) VALUES ('e1', 'Issue A', '{"kind":"everyone"}', 'now', 'done', 'site')`)
	seed(t, e, `INSERT INTO sends (issue_id, member_id, code, variant, state, opened_at, clicked_at) `+
		`SELECT (SELECT id FROM issues), id, md5(email) || md5(email || 's'), 'full', CASE WHEN email = 'ad@example.com' THEN 'queued' ELSE 'sent' END, `+
		`CASE WHEN email IN ('a1@example.com', 'a2@example.com', 'b1@example.com') THEN now() END, CASE WHEN email = 'a1@example.com' THEN now() END `+
		`FROM members WHERE email IN ('a1@example.com', 'a2@example.com', 'a3@example.com', 'b1@example.com', 'i1@example.com', 'ad@example.com')`)
	code, got = adminGet(t, "/admin/insights", asOwner, map[string][]string{"view": {"posts"}})
	if code != 200 {
		t.Fatalf("%d %v", code, got)
	}
	posts, _ := got["posts"].([]any)
	if len(posts) != 2 {
		t.Fatalf("posts %v", posts)
	}
	if p := posts[0].(map[string]any); p["path"] != "/a" || p["title"] != "Post e1" || p["signups"] != 3.0 || p["paid"] != 1.0 || p["opens_pct"] != 60.0 {
		t.Errorf("/a %v", p)
	}
	if p := posts[1].(map[string]any); p["path"] != "/b" || p["title"] != "/b" || p["signups"] != 1.0 || p["paid"] != 0.0 || p["opens_pct"] != nil {
		t.Errorf("/b %v", p)
	}
	issues, _ := got["issues"].([]any)
	if len(issues) != 1 {
		t.Fatalf("issues %v", issues)
	}
	if i := issues[0].(map[string]any); i["title"] != "Issue A" || i["sent"] != 5.0 || i["opened"] != 3.0 || i["clicked"] != 1.0 {
		t.Errorf("issue %v", i)
	}

	// Sources, no arrival label yet: the stored split of the 8 members of the window:
	// on-site a1 a2 a3 b1 = 4, import 2, added 1, checkout 1.
	check := func(mode string, total float64, want map[string]float64) {
		t.Helper()
		code, got := adminGet(t, "/admin/insights", asOwner, map[string][]string{"view": {"sources"}})
		if code != 200 || got["mode"] != mode || got["total"] != total {
			t.Fatalf("sources %d %v", code, got)
		}
		rows, _ := got["sources"].([]any)
		if len(rows) != len(want) {
			t.Fatalf("sources %v, want %v", rows, want)
		}
		for _, r := range rows {
			m := r.(map[string]any)
			if want[m["key"].(string)] != m["n"] {
				t.Errorf("%s = %v, want %v (%v)", m["key"], m["n"], want[m["key"].(string)], rows)
			}
		}
	}
	check("stored", 8, map[string]float64{"on-site": 4, "import": 2, "added": 1, "checkout": 1})

	// Labels: the first signup event counts (a1's later "direct" does not); an unknown ref
	// and a member with no event fall into other; imports and admin adds keep their own bucket.
	ev := func(email, ref, at string) {
		seed(t, e, `INSERT INTO events (member_id, kind, ref, created_at) SELECT id, 'signup', $2, $3::timestamptz FROM members WHERE email = $1`, email, ref, at)
	}
	ev("a1@example.com", "search", "2027-03-05T00:00:00Z")
	ev("a1@example.com", "direct", "2027-03-06T00:00:00Z")
	ev("a2@example.com", "search", "2027-03-05T00:00:00Z")
	ev("a3@example.com", "search", "2027-03-05T00:00:00Z")
	ev("b1@example.com", "social", "2027-03-05T00:00:00Z")
	ev("co@example.com", "x", "2027-03-05T00:00:00Z")
	// search 3, social 1, import 2, added 1, other 1 (the checkout member's unknown ref) = 8.
	check("labels", 8, map[string]float64{"search": 3, "social": 1, "import": 2, "added": 1, "other": 1})
}

func TestDryRunWritesNothingPG(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	e.settings = `{"reconcile_mode":"off"}`
	seed(t, e, `INSERT INTO members (email, status, added_by, source) VALUES ('active1@example.com', 'active', 'form', '/signup')`)
	tables := []string{"members", "consents", "events", "suppressions", "segments", "member_segments", "welcomes", "sends"}
	before := map[string]int64{}
	for _, tb := range tables {
		before[tb] = count(t, e, "SELECT count(*) FROM "+tb)
	}
	genericMap := mapping{"email": "Mail", "name": "Full name", "note": "Remark", "status": "State", "stripe_customer_id": "Customer",
		"comp_until": "Until", "labels": "Tags", "tier": "Level"}
	for _, c := range fixtureChunks(t, "generic.csv", presetGeneric, genericMap, 2) {
		if code, out := send(t, c); code != 200 {
			t.Fatalf("stage: %d %v", code, out)
		}
	}
	var counts map[string]any
	for i := 0; i < 5 && counts == nil; i++ {
		code, out := adminPost(t, "/admin/import/dry-run", nil, asOwner, `{"run":"`+testRun+`"}`)
		if code != 200 {
			t.Fatalf("dry run: %d %v", code, out)
		}
		if out["done"] == true {
			counts, _ = out["counts"].(map[string]any)
		}
	}
	if counts == nil {
		t.Fatal("dry run did not finish")
	}
	// The 13 rows of generic.csv: free1, subscribed1, comp2 (a gift with no tier or end) = 3 free;
	// active1 exists = 1; paid1, paid2, idonly = 3 paid and not checked (no Stripe lookup);
	// comp1 = 1 comp; off1 and bounce1 = 2 unsubscribed; weird1 (unknown status) and broken@ = 2 invalid;
	// FREE1 repeats free1 = 1 duplicate. 3 + 1 + 3 + 1 + 2 + 2 + 1 = 13.
	by, _ := counts["by_outcome"].(map[string]any)
	wantBy := map[string]float64{"free": 3, "existing": 1, "paid_unchecked": 3, "comp": 1, "unsubscribed": 2, "invalid": 2, "duplicate": 1}
	if len(by) != len(wantBy) {
		t.Errorf("by_outcome %v, want %v", by, wantBy)
	}
	for k, w := range wantBy {
		if by[k] != w {
			t.Errorf("%s = %v, want %v", k, by[k], w)
		}
	}
	// checks: 3 unchecked + 2 invalid + comp2's "comp without tier or end date" = 6
	if counts["checks"] != 6.0 {
		t.Errorf("checks = %v, want 6", counts["checks"])
	}
	// comp2 is the one gift that is imported as free, and the dry run says so.
	if counts["comp_as_free"] != 1.0 {
		t.Errorf("comp_as_free = %v, want 1", counts["comp_as_free"])
	}
	if n := count(t, e, `SELECT count(*) FROM import_rows`); n != 13 {
		t.Errorf("%d staged rows", n)
	}
	for _, tb := range tables {
		if n := count(t, e, "SELECT count(*) FROM "+tb); n != before[tb] {
			t.Errorf("%s: %d rows, was %d: a dry run wrote it", tb, n, before[tb])
		}
	}
}

func TestEraseMemberPG(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	pgMember(t, e, "ada@example.com", "active", "/a", "form", "2027-01-10T00:00:00Z", "", "", "")
	pgMember(t, e, "bob@example.com", "active", "/a", "form", "2027-01-10T00:00:00Z", "", "", "")
	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider) VALUES ('e1', 'Hello', '{"kind":"everyone"}', 'now', 'done', 'site')`)
	seed(t, e, `INSERT INTO segments (kind, slug, name) VALUES ('label', 'vip', 'VIP')`)
	seed(t, e, `INSERT INTO import_runs (id, file_name, preset, header_hash, chunks, state, created_at, updated_at) VALUES ($1, 'f.csv', 'generic', repeat('a', 64), 1, 'checked', now(), now())`, commitRunID)
	// One row in every table keyed to a member, for both members.
	seed(t, e, `INSERT INTO consents (member_id, kind, text_version, how) SELECT id, 'signup', 'v1', 'form' FROM members`)
	seed(t, e, `INSERT INTO sign_in_tokens (token_hash, member_id, purpose, created_at) SELECT md5(email) || md5(email || 't'), id, 'signin', now() FROM members`)
	seed(t, e, `INSERT INTO sessions (id_hash, member_id, csrf, created_at, expires_at, slid_at) SELECT md5(email) || md5(email || 's'), id, 'c', now(), now() + interval '1 day', now() FROM members`)
	seed(t, e, `INSERT INTO member_segments (member_id, segment_id) SELECT id, (SELECT id FROM segments) FROM members`)
	seed(t, e, `INSERT INTO saved (member_id, entity_id) SELECT id, 'e1' FROM members`)
	seed(t, e, `INSERT INTO events (member_id, kind, ref) SELECT id, 'signup', 'search' FROM members`)
	seed(t, e, `INSERT INTO sends (issue_id, member_id, code, variant, state) SELECT (SELECT id FROM issues), id, md5(email) || md5(email || 'x'), 'full', 'sent' FROM members`)
	seed(t, e, `INSERT INTO welcomes (member_id, code, state) SELECT id, md5(email) || md5(email || 'w'), 'sent' FROM members`)
	seed(t, e, `INSERT INTO pending_claims (session_hash, member_id, tier_slug, plan_status, created_at) SELECT md5(email), id, 'plus', 'canceled', now() FROM members`)
	seed(t, e, `INSERT INTO import_rows (run_id, chunk, line, addr_hash, email, kind, created_at) SELECT $1, 0, id, md5(email) || md5(email || 'h'), email, 'free', now() FROM members`, commitRunID)
	seed(t, e, `INSERT INTO suppressions (hash, reason) VALUES (repeat('a', 64), 'bounce')`)
	children := []string{"consents", "sign_in_tokens", "sessions", "member_segments", "saved", "events", "sends", "welcomes", "pending_claims"}
	rowsOf := func(email string) (n int64) {
		for _, tb := range children {
			n += count(t, e, "SELECT count(*) FROM "+tb+" c JOIN members m ON m.id = c.member_id WHERE m.email = $1", email)
		}
		return n + count(t, e, `SELECT count(*) FROM import_rows WHERE email = $1`, email)
	}
	if n := rowsOf("ada@example.com"); n != 10 { // nine child tables and one staged row
		t.Fatalf("seeded %d rows for ada, want 10", n)
	}
	erase := func(email string) int {
		id := count(t, e, `SELECT id FROM members WHERE email = $1`, email)
		code, _ := adminPost(t, "/admin/members/{id}/delete", map[string]string{"id": fmt.Sprint(id)}, asOwner, `{"confirm":true}`)
		return code
	}

	if code := erase("ada@example.com"); code != 200 {
		t.Fatalf("erase: %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM members WHERE email = 'ada@example.com'`); n != 0 {
		t.Error("ada is still a member")
	}
	for _, tb := range children {
		if n := count(t, e, "SELECT count(*) FROM "+tb); n != 1 {
			t.Errorf("%s: %d rows, want only bob's 1", tb, n)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM import_rows`); n != 1 {
		t.Errorf("%d staged rows, want bob's 1", n)
	}
	if n := rowsOf("bob@example.com"); n != 10 {
		t.Errorf("bob has %d rows, want 10", n)
	}
	if n := count(t, e, `SELECT count(*) FROM suppressions`); n != 1 {
		t.Errorf("%d suppressions, want 1", n)
	}

	// A live subscription is refused and nothing goes.
	seed(t, e, `UPDATE members SET tier_slug = 'plus', plan_status = 'active' WHERE email = 'bob@example.com'`)
	if code := erase("bob@example.com"); code != 409 {
		t.Fatalf("live subscription: %d", code)
	}
	if n := rowsOf("bob@example.com"); n != 10 {
		t.Errorf("a refused erase deleted rows: %d left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM members WHERE email = 'bob@example.com'`); n != 1 {
		t.Error("bob was deleted")
	}
}

func TestCommitImportPG(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	e.settings = `{"reconcile_mode":"off"}`
	genericMap := mapping{"email": "Mail", "name": "Full name", "note": "Remark", "status": "State", "stripe_customer_id": "Customer",
		"comp_until": "Until", "labels": "Tags", "tier": "Level"}
	stage := func(run string) {
		t.Helper()
		for _, c := range fixtureChunks(t, "generic.csv", presetGeneric, genericMap, 2) {
			c.Run = run
			if code, out := send(t, c); code != 200 {
				t.Fatalf("stage: %d %v", code, out)
			}
		}
		for i := 0; ; i++ {
			code, out := adminPost(t, "/admin/import/dry-run", nil, asOwner, `{"run":"`+run+`"}`)
			if code != 200 || i > 5 {
				t.Fatalf("dry run: %d %v", code, out)
			}
			if out["done"] == true {
				return
			}
		}
	}
	stage(commitRunID)
	// The address on the suppression list as a complaint keeps its stronger reason.
	key, err := nlKey()
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO suppressions (hash, reason, created_at) VALUES ($1, 'complaint', '2020-01-01T00:00:00Z')`, suppressHash(key, "off1@example.com"))
	stage2 := "fedcba9876543210fedcba9876543210"

	runCommit(t, commitRunID)
	// 13 rows: 2 invalid and 1 duplicate are not imported; the other 10 become members
	// (free1, active1, subscribed1, comp2, comp1, paid1, paid2, idonly, off1, bounce1).
	if n := count(t, e, `SELECT count(*) FROM members WHERE added_by = 'import'`); n != 10 {
		t.Fatalf("%d imported members, want 10", n)
	}
	if n := count(t, e, `SELECT count(*) FROM consents WHERE how = 'import' AND page = 'generic.csv'`); n != 10 {
		t.Errorf("%d consents, want 10", n)
	}
	// off1 (complaint kept) and bounce1 (bounce) = 2.
	if n := count(t, e, `SELECT count(*) FROM suppressions`); n != 2 {
		t.Errorf("%d suppressions, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM suppressions WHERE hash = $1 AND reason = 'complaint' AND created_at = '2020-01-01T00:00:00Z'`, suppressHash(key, "off1@example.com")); n != 1 {
		t.Error("the complaint was weakened")
	}
	if n := count(t, e, `SELECT count(*) FROM suppressions WHERE hash = $1 AND reason = 'bounce'`, suppressHash(key, "bounce1@example.com")); n != 1 {
		t.Error("bounce1 not suppressed by its hash")
	}
	if n := count(t, e, `SELECT count(*) FROM suppressions WHERE hash ~ '@'`); n != 0 {
		t.Error("a plain address in suppressions")
	}
	if n := count(t, e, `SELECT count(*) FROM members WHERE email IN ('off1@example.com', 'bounce1@example.com') AND status = 'unsubscribed'`); n != 2 {
		t.Error("suppressed members are not unsubscribed")
	}
	if n := count(t, e, `SELECT count(*) FROM members WHERE email = 'comp1@example.com' AND comp_until = '2027-06-30T00:00:00Z'::timestamptz`); n != 1 {
		t.Error("comp end date not written")
	}
	if n := count(t, e, `SELECT count(*) FROM welcomes`); n != 0 {
		t.Errorf("%d welcomes", n)
	}
	if n := count(t, e, `SELECT count(*) FROM import_rows WHERE run_id = $1`, commitRunID); n != 0 {
		t.Errorf("%d staged rows left", n)
	}
	before := commitTotals(t, e)

	// The same file again: every address is a member now; nothing is added.
	stage(stage2)
	runCommit(t, stage2)
	if after := commitTotals(t, e); after != before {
		t.Fatalf("a second run changed the books\nbefore %s\n after %s", before, after)
	}
	if n := count(t, e, `SELECT count(*) FROM import_rows`); n != 0 {
		t.Errorf("%d staged rows left after the second run", n)
	}
	if n := count(t, e, `SELECT count(*) FROM import_runs WHERE state = 'done'`); n != 2 {
		t.Errorf("%d runs done, want 2", n)
	}
	if strings.Contains(before, "members=0") {
		t.Fatalf("empty books: %s", before)
	}
}

func TestPruneImportPG(t *testing.T) {
	e := openPG(t)
	useClock(t, time.Date(2027, 6, 15, 12, 0, 0, 0, time.UTC))
	mk := func(id, created string) {
		seed(t, e, `INSERT INTO import_runs (id, file_name, preset, header_hash, chunks, created_at, updated_at) VALUES ($1, 'f.csv', 'generic', repeat('a', 64), 1, $2::timestamptz, $2::timestamptz)`, id, created)
	}
	// Runs: 13 months before 2027-06-15 12:00 is 2026-05-15 12:00.
	mk(commitRunID, "2026-05-15T11:59:59Z") // just over 13 months: goes
	mk(strings.Repeat("b", 32), "2026-05-15T12:00:01Z")
	mk(strings.Repeat("c", 32), "2027-06-01T00:00:00Z")
	// Rows: 7 days before is 2027-06-08 12:00.
	seed(t, e, `INSERT INTO import_rows (run_id, chunk, line, addr_hash, email, kind, created_at) VALUES `+
		`($1, 0, 1, repeat('a', 64), 'a@example.com', 'free', '2027-06-08T11:59:59Z'), `+
		`($2, 0, 1, repeat('b', 64), 'b@example.com', 'free', '2027-06-08T12:00:01Z')`, strings.Repeat("b", 32), strings.Repeat("c", 32))
	// Snapshots: 36 months before is 2024-06-15; a day before that goes, the cutoff day stays.
	seed(t, e, `INSERT INTO snapshots (day, updated_at) VALUES ('2024-06-14', now()), ('2024-06-15', now()), ('2027-06-14', now())`)
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM import_runs`); n != 2 || count(t, e, `SELECT count(*) FROM import_runs WHERE id = $1`, commitRunID) != 0 {
		t.Errorf("%d runs left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM import_rows`); n != 1 || count(t, e, `SELECT count(*) FROM import_rows WHERE email = 'b@example.com'`) != 1 {
		t.Errorf("%d staged rows left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM snapshots`); n != 2 || count(t, e, `SELECT count(*) FROM snapshots WHERE day = '2024-06-14'`) != 0 {
		t.Errorf("%d snapshots left", n)
	}
}

// The dry run holds a paid row of a member without a plan for Stripe, and leaves one whose
// member has a plan merged (here Stripe is off, so the held row ends merged with a check line).
func TestDryRunExistingPaidPG(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	e.settings = `{"reconcile_mode":"off"}`
	seed(t, e, `INSERT INTO members (email, status, added_by, source) VALUES ('bare@example.com', 'active', 'form', '/signup')`)
	seed(t, e, `INSERT INTO members (email, status, added_by, source, tier_slug, plan_status, stripe_subscription_id) VALUES ('planned@example.com', 'active', 'form', '/signup', 'x', 'active', 'sub_x')`)
	body := chunkBody{Run: testRun, Chunk: 0, Chunks: 1, File: "l.csv", Preset: presetGeneric, Mapping: mapping{"email": "e", "stripe_customer_id": "c"},
		Header: []string{"e", "c"}, Rows: [][]string{{"bare@example.com", "cus_Bare1"}, {"planned@example.com", "cus_Plan1"}}, FirstLine: 2}
	if code, out := send(t, body); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	for i := 0; i < 5; i++ {
		code, out := adminPost(t, "/admin/import/dry-run", nil, asOwner, `{"run":"`+testRun+`"}`)
		if code != 200 {
			t.Fatalf("dry run: %d %v", code, out)
		}
		if out["done"] == true {
			break
		}
	}
	if n := count(t, e, `SELECT count(*) FROM import_rows WHERE email = 'bare@example.com' AND outcome = 'existing' AND check_reason = 'Stripe not checked: plan not imported'`); n != 1 {
		t.Error("row of the member without a plan")
	}
	if n := count(t, e, `SELECT count(*) FROM import_rows WHERE email = 'planned@example.com' AND outcome = 'existing' AND check_reason = ''`); n != 1 {
		t.Error("row of the member with a plan")
	}
}

// An unsubscribed paid row is not in the "unsubscribed" outcome, but the commit puts it on the
// suppression list; the dry run counts it apart so the page can add it to the line.
func TestDryRunPaidSuppressedPG(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	e.settings = `{"reconcile_mode":"off"}`
	body := chunkBody{Run: testRun, Chunk: 0, Chunks: 1, File: "l.csv", Preset: presetG, Header: []string{"email", "subscribed_to_emails", "stripe_customer_id"},
		FirstLine: 2, Rows: [][]string{{"off@example.com", "false", ""}, {"paidoff@example.com", "false", "cus_Off1"}, {"paid@example.com", "true", "cus_On1"}}}
	if code, out := send(t, body); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	var counts map[string]any
	for i := 0; i < 5 && counts == nil; i++ {
		code, out := adminPost(t, "/admin/import/dry-run", nil, asOwner, `{"run":"`+testRun+`"}`)
		if code != 200 {
			t.Fatalf("dry run: %d %v", code, out)
		}
		if out["done"] == true {
			counts, _ = out["counts"].(map[string]any)
		}
	}
	if counts == nil {
		t.Fatal("dry run did not finish")
	}
	by, _ := counts["by_outcome"].(map[string]any)
	if by["unsubscribed"] != 1.0 || counts["paid_suppressed"] != 1.0 {
		t.Errorf("unsubscribed %v, paid_suppressed %v, want 1 and 1 (counts %v)", by["unsubscribed"], counts["paid_suppressed"], counts)
	}
}

// A paid row that comes after a free row of the same address is the one kept: the free
// row is the duplicate, so the plan is not lost. Equal kinds keep the first.
func TestDryRunDuplicateKeepsPaidPG(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	e.settings = `{"reconcile_mode":"off"}`
	body := chunkBody{Run: testRun, Chunk: 0, Chunks: 1, File: "l.csv", Preset: presetGeneric, Mapping: mapping{"email": "e", "stripe_customer_id": "c"},
		Header: []string{"e", "c"}, FirstLine: 2, Rows: [][]string{
			{"a@example.com", ""}, {"a@example.com", "cus_A1"}, {"b@example.com", ""}, {"b@example.com", ""}}}
	if code, out := send(t, body); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	for i := 0; i < 5; i++ {
		code, out := adminPost(t, "/admin/import/dry-run", nil, asOwner, `{"run":"`+testRun+`"}`)
		if code != 200 {
			t.Fatalf("dry run: %d %v", code, out)
		}
		if out["done"] == true {
			break
		}
	}
	want := map[int]string{2: "duplicate", 3: "paid_unchecked", 4: "free", 5: "duplicate"}
	for line, outcome := range want {
		if n := count(t, e, `SELECT count(*) FROM import_rows WHERE line = $1 AND outcome = $2`, line, outcome); n != 1 {
			t.Errorf("line %d is not %s", line, outcome)
		}
	}
}

// Churn is the terminal canceled status in the day: unpaid (not yet canceled) and incomplete_expired
// are not counted, a plan canceled in the day is counted once, and a lapsed plan
// an import wrote never, whatever UTC day the commit ran on (the plan carries the dry run's read
// time, at or before the member's creation); a cancellation after the commit counts.
func TestChurnPG(t *testing.T) {
	e := openPG(t)
	day := time.Date(2027, 3, 15, 0, 0, 0, 0, time.UTC)
	clock := useClock(t, day.Add(12*time.Hour))
	seed(t, e, insightsTiers)
	old := "2027-01-10T00:00:00Z"
	pgMember(t, e, "unpaid@example.com", "active", "/a", "form", old, "plus", "unpaid", "month")              // unpaid: not churn
	pgMember(t, e, "unpaid-only@example.com", "active", "/a", "form", old, "plus", "unpaid", "month")         // unpaid on the 15th: not churn
	pgMember(t, e, "expired@example.com", "active", "/a", "form", old, "plus", "incomplete_expired", "month") // never paid
	pgMember(t, e, "canceled@example.com", "active", "/a", "form", old, "plus", "canceled", "month")
	// Imported: the dry run read on the 14th at 22:00, the commit ran on the 15th at 08:00.
	pgMember(t, e, "lapsed@example.com", "active", "", "import", "2027-03-15T08:00:00Z", "plus", "canceled", "month")
	// Imported live, canceled by Stripe on the 15th after the commit.
	pgMember(t, e, "later@example.com", "active", "", "import", "2027-03-14T08:00:00Z", "plus", "canceled", "month")
	seed(t, e, `UPDATE members SET plan_event_at = '2027-03-15T09:00:00Z' WHERE email IN ('unpaid@example.com', 'canceled@example.com', 'later@example.com')`)
	seed(t, e, `UPDATE members SET plan_event_at = '2027-03-15T10:00:00Z' WHERE email = 'unpaid-only@example.com'`)
	seed(t, e, `UPDATE members SET plan_event_at = '2027-03-15T11:00:00Z' WHERE email = 'expired@example.com'`)
	seed(t, e, `UPDATE members SET plan_event_at = '2027-03-14T22:00:00Z' WHERE email = 'lapsed@example.com'`)
	for _, d := range []time.Time{day.AddDate(0, 0, -1).Add(23 * time.Hour), *clock, day.AddDate(0, 0, 1).Add(time.Second)} {
		*clock = d
		if err := snapshotOnce(d); err != nil {
			t.Fatal(err)
		}
	}
	// 15th: canceled@ and later@ = 2; the unpaid, unpaid-only and incomplete_expired members are not.
	if _, _, _, _, _, churned, _, _, _ := pgSnapshot(t, e, "2027-03-15"); churned != 2 {
		t.Errorf("churned on the 15th = %d, want 2 (canceled@, later@)", churned)
	}
	// 14th: the lapsed import's read time is on this day and it is not counted.
	if _, _, _, _, _, churned, _, _, _ := pgSnapshot(t, e, "2027-03-14"); churned != 0 {
		t.Errorf("churned on the 14th = %d, want 0", churned)
	}
}
