package main

import (
	"net/url"
	"strings"
	"testing"
)

// listsSite is a site with a default list (newsletter) and one the owner left off (weekly).
func listsSite(t *testing.T) (*fakeHost, *model) {
	t.Helper()
	h, m := site(t)
	m.segments = []*segmentRow{
		{ID: 1, Kind: "list", Slug: "newsletter", Name: "Newsletter", DefaultOn: true},
		{ID: 2, Kind: "list", Slug: "weekly", Name: "Weekly"},
	}
	return h, m
}

// onLists returns the slugs of the lists a member is on.
func onLists(m *model, id int64) string {
	var out []string
	for _, g := range m.segmentsOf(id, "list") {
		out = append(out, g.Slug)
	}
	return strings.Join(out, ",")
}

func TestConfirmJoinsDefaultLists(t *testing.T) {
	h, m := listsSite(t)
	post("/signup", url.Values{"email": {"ada@example.com"}, "page": {"/posts/a"}}, nil)
	if got := onLists(m, 1); got != "" {
		t.Fatalf("pending member on lists %q", got)
	}
	res := post("/verify", url.Values{"t": {lastToken(t, h)}}, nil)
	if got := onLists(m, 1); got != "newsletter" {
		t.Fatalf("confirmed member on lists %q, want newsletter", got)
	}
	out, _ := pageFilter(pageAt("/welcome", nil, map[string]string{res.SetCookies[0].Name: res.SetCookies[0].Value}))
	html := renderSection(t, "members_welcome", blockOf(t, out, "members_welcome").Content)
	for _, want := range []string{"What should we send you?", `<input type="checkbox" name="list" value="newsletter" aria-labelledby="hm-ln-newsletter" aria-describedby="hm-ld-newsletter" checked>`, `<input type="checkbox" name="list" value="weekly" aria-labelledby="hm-ln-weekly" aria-describedby="hm-ld-weekly">`} {
		if !strings.Contains(html, want) {
			t.Errorf("welcome lacks %q:\n%s", want, html)
		}
	}
}

func TestDoubleOptInOffJoinsDefaultLists(t *testing.T) {
	h, m := listsSite(t)
	h.settings = `{"double_opt_in":false}`
	post("/signup", url.Values{"email": {"ada@example.com"}, "page": {"/"}}, nil)
	if got := onLists(m, 1); got != "newsletter" {
		t.Fatalf("member on lists %q, want newsletter", got)
	}
}

func TestAdminAddJoinsDefaultLists(t *testing.T) {
	_, m := listsSite(t)
	if code, _ := adminPost(t, "/admin/members", nil, asOwner, `{"email":"ada@example.com"}`); code != 200 && code != 201 {
		t.Fatalf("add: %d", code)
	}
	if len(m.members) != 1 || onLists(m, m.members[0].ID) != "newsletter" {
		t.Fatalf("members %+v lists %q", m.members, onLists(m, 1))
	}
}

// ISC-A-3: a member who is already active and unticked a list stays off it.
func TestActiveMemberNotRejoined(t *testing.T) {
	h, m := listsSite(t)
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active", Created: t0, LastActive: t0})
	m.nextID = 1
	post("/signin", url.Values{"email": {"ada@example.com"}}, nil)
	verifyPost(t, lastToken(t, h))
	if got := onLists(m, 1); got != "" {
		t.Fatalf("sign-in joined lists %q", got)
	}
	// a claim link for an active member does not re-join either
	r := newClaimRig(t, "active")
	r.m.segments = m.segments
	r.checkout(t)
	verifyPost(t, r.claimToken(t))
	if got := onLists(r.m, 5); got != "" {
		t.Fatalf("claim joined lists %q", got)
	}
}

// The fake model mirrors the SQL; this pins that every statement that makes a
// member active carries the join (a real-Postgres check lives in the PG tests).
func TestActivationStatementsJoinDefaultLists(t *testing.T) {
	for name, q := range map[string]string{"confirm": sqlConfirmMember, "pending": sqlInsertPending, "admin": sqlInsertAdminMember} {
		if !strings.Contains(q, "INSERT INTO member_segments") || !strings.Contains(q, "g.kind = 'list' AND g.default_on") {
			t.Errorf("%s statement does not join the default lists", name)
		}
	}
	if !strings.Contains(sqlInsertPending, "i.status = 'active'") || !strings.Contains(sqlInsertAdminMember, "i.status = 'active'") {
		t.Error("insert statements join non-active members")
	}
}

// TestDefaultListJoinPG runs every statement that makes a member active against
// Postgres: the member joins the default_on list and not the other one, and a
// member who is not active joins nothing.
func TestDefaultListJoinPG(t *testing.T) {
	e := openPGBare(t)
	e.migrateFresh(t)
	seed(t, e, `INSERT INTO segments (kind, slug, name) VALUES ('list', 'weekly', 'Weekly')`)
	lists := func(email string) string {
		var out []string
		for _, slug := range []string{"newsletter", "weekly"} {
			if count(t, e, `SELECT count(*) FROM member_segments ms JOIN segments g ON g.id = ms.segment_id JOIN members m ON m.id = ms.member_id WHERE m.email = $1 AND g.slug = $2`, email, slug) == 1 {
				out = append(out, slug)
			}
		}
		return strings.Join(out, ",")
	}
	check := func(what, email, want string) {
		t.Helper()
		if got := lists(email); got != want {
			t.Errorf("%s: on lists %q, want %q", what, got, want)
		}
	}

	// A pending insert joins nothing; confirming joins, and a second confirm adds nothing.
	p, err := insertPending("pending@x.test", "/s", false, "")
	if err != nil || p == nil {
		t.Fatalf("insert pending: %v %v", p, err)
	}
	check("pending insert", "pending@x.test", "")
	if err := confirmMember(p.ID); err != nil {
		t.Fatal(err)
	}
	check("confirm", "pending@x.test", "newsletter")
	seed(t, e, `DELETE FROM member_segments`)
	if err := confirmMember(p.ID); err != nil {
		t.Fatal(err)
	}
	check("confirm of an active member", "pending@x.test", "")

	// An active insert (checkout) joins.
	if a, err := insertPending("active@x.test", "/s", true, "cs_1"); err != nil || a == nil {
		t.Fatalf("insert active: %v %v", a, err)
	}
	check("active insert", "active@x.test", "newsletter")

	// Admin add.
	if code, out := adminCall(t, "POST", "/admin/members", nil, asOwner, nil, `{"email":"admin@x.test"}`); code != 200 && code != 201 {
		t.Fatalf("admin add: %d %v", code, out)
	}
	check("admin add", "admin@x.test", "newsletter")

	// Import commit: a new, not suppressed row joins; a suppressed row and an existing member do not.
	const run = "0123456789abcdef0123456789abcdef"
	seed(t, e, `INSERT INTO import_runs (id, file_name, preset, header_hash, chunks, state, created_at, updated_at) VALUES ($1, 'f.csv', 'generic', repeat('a', 64), 1, 'importing', now(), now())`, run)
	seed(t, e, `INSERT INTO members (email, status) VALUES ('new@x.test', 'active'), ('sup@x.test', 'active'), ('old@x.test', 'active')`)
	for i, r := range []struct {
		email, suppress string
		isNew           bool
	}{{"new@x.test", "", true}, {"sup@x.test", "unsubscribe", true}, {"old@x.test", "", false}} {
		seed(t, e, `INSERT INTO import_rows (run_id, chunk, line, addr_hash, email, kind, suppress, outcome, member_id, is_new, created_at) `+
			`SELECT $1, 0, $2::int, repeat($3, 64), $4, 'free', $5, 'free', id, $6::boolean, now() FROM members WHERE email = $4`, run, i, string(rune('a'+i)), r.email, r.suppress, r.isNew)
	}
	step := -1
	for i, s := range commitSteps {
		if s.name == "default lists" {
			step = i
		}
	}
	if err := runCommitStep(step, run, commitPos{Chunk: -1, Line: -1}, commitPos{Chunk: 0, Line: 9}, timeArg(now())); err != nil {
		t.Fatal(err)
	}
	check("import new row", "new@x.test", "newsletter")
	check("import suppressed row", "sup@x.test", "")
	check("import existing member", "old@x.test", "")
}
