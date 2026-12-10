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
	for _, want := range []string{"What should we send you?", `<input type="checkbox" name="list" value="newsletter" checked>`, `<input type="checkbox" name="list" value="weekly">`} {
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
