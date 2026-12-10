package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	sdk "hatamoto.dev/sdk"
)

func listsCall(t *testing.T, method, pattern string, pv map[string]string, user *sdk.HTTPUser, body string) (int, map[string]any) {
	t.Helper()
	return adminCall(t, method, pattern, pv, user, nil, body)
}

func TestListsOwnerCreateRenameDelete(t *testing.T) {
	site(t)
	seen := interceptDB(t,
		sqlRule{"FROM segments g WHERE g.kind = 'list'", okCell(`[{"id":1,"slug":"newsletter","name":"Newsletter","default_on":true,"count":3}]`)},
		sqlRule{"INSERT INTO segments (kind, slug, name, default_on)", okCell("")},
		sqlRule{"UPDATE segments SET name", okCell("")},
		sqlRule{"DELETE FROM segments g WHERE g.id", okCell("")},
	)
	if code, out := listsCall(t, "GET", "/admin/lists", nil, asOwner, ""); code != 200 || len(out["lists"].([]any)) != 1 {
		t.Fatalf("list: %d %v", code, out)
	}
	if code, out := listsCall(t, "POST", "/admin/lists", nil, asOwner, `{"name":"  Weekly   digest ","default_on":true}`); code != 200 {
		t.Fatalf("create: %d %v", code, out)
	}
	if c := (*seen)[len(*seen)-1]; len(c.args) != 3 || c.args[0] != "weekly-digest" || c.args[1] != "Weekly digest" || c.args[2] != true {
		t.Fatalf("create args %v", c.args)
	}
	if code, out := listsCall(t, "POST", "/admin/lists/{id}", map[string]string{"id": "7"}, asOwner, `{"name":"Digest","default_on":false}`); code != 200 {
		t.Fatalf("rename: %d %v", code, out)
	}
	c := (*seen)[len(*seen)-1]
	if len(c.args) != 3 || c.args[1] != "Digest" || c.args[2] != false || strings.Contains(c.sql, "slug") {
		t.Fatalf("rename keeps the slug: %q %v", c.sql, c.args)
	}
	if code, out := listsCall(t, "POST", "/admin/lists/{id}/delete", map[string]string{"id": "7"}, asOwner, `{}`); code != 200 {
		t.Fatalf("delete: %d %v", code, out)
	}
}

func TestListsEditorRefused(t *testing.T) {
	site(t)
	interceptDB(t, sqlRule{"segments", okCell("[]")})
	for _, tc := range []struct{ method, pattern, body string }{
		{"GET", "/admin/lists", ""},
		{"POST", "/admin/lists", `{"name":"A"}`},
		{"POST", "/admin/lists/{id}", `{"name":"A"}`},
		{"POST", "/admin/lists/{id}/delete", `{}`},
	} {
		for _, u := range []*sdk.HTTPUser{asEditor, asViewer, nil} {
			if code, _ := listsCall(t, tc.method, tc.pattern, map[string]string{"id": "1"}, u, tc.body); code != http.StatusForbidden {
				t.Errorf("%s %s as %v: %d, want 403", tc.method, tc.pattern, u, code)
			}
		}
	}
}

func TestListsBadInput(t *testing.T) {
	site(t)
	interceptDB(t, sqlRule{"segments", okCell("")})
	long := strings.Repeat("a", 101)
	for _, tc := range []struct{ pattern, body string }{
		{"/admin/lists", `not json`},
		{"/admin/lists", `{"name":"A","extra":1}`},
		{"/admin/lists", `{"name":"  "}`},
		{"/admin/lists", `{"name":"` + long + `"}`},
		{"/admin/lists", `{"name":"!!!"}`}, // no letter or digit: no slug
		{"/admin/lists/{id}", `{"name":""}`},
	} {
		if code, _ := listsCall(t, "POST", tc.pattern, map[string]string{"id": "1"}, asOwner, tc.body); code != http.StatusBadRequest {
			t.Errorf("%s %q: %d, want 400", tc.pattern, tc.body, code)
		}
	}
	if code, _ := listsCall(t, "POST", "/admin/lists/{id}", map[string]string{"id": "x"}, asOwner, `{"name":"A"}`); code != http.StatusBadRequest {
		t.Errorf("bad id: %d", code)
	}
}

func TestListsConflictAndMissing(t *testing.T) {
	site(t)
	none := func([]any) (string, int64, error) { return "", 0, nil }
	interceptDB(t,
		sqlRule{"INSERT INTO segments (kind, slug, name, default_on)", none},
		sqlRule{"UPDATE segments SET name", none},
		sqlRule{"DELETE FROM segments g WHERE g.id", none},
		sqlRule{"'found', EXISTS", okCell(`{"found":false,"last":false}`)},
	)
	if code, _ := listsCall(t, "POST", "/admin/lists", nil, asOwner, `{"name":"News"}`); code != http.StatusConflict {
		t.Errorf("duplicate: %d, want 409", code)
	}
	if code, _ := listsCall(t, "POST", "/admin/lists/{id}", map[string]string{"id": "9"}, asOwner, `{"name":"News"}`); code != http.StatusNotFound {
		t.Errorf("rename missing: %d, want 404", code)
	}
	if code, _ := listsCall(t, "POST", "/admin/lists/{id}/delete", map[string]string{"id": "9"}, asOwner, `{}`); code != http.StatusNotFound {
		t.Errorf("delete missing: %d, want 404", code)
	}
}

// A delete the statement refused is told apart afterwards: the body is constant.
func TestListsDeleteRefused(t *testing.T) {
	for name, tc := range map[string]struct{ why, msg string }{
		"last list": {`{"found":true,"last":true}`, "Keep at least one list."},
		"in use":    {`{"found":true,"last":false}`, "An email that is planned or sending goes to this list."},
	} {
		t.Run(name, func(t *testing.T) {
			site(t)
			interceptDB(t,
				sqlRule{"DELETE FROM segments g WHERE g.id", func([]any) (string, int64, error) { return "", 0, nil }},
				sqlRule{"'found', EXISTS", okCell(tc.why)},
			)
			code, out := listsCall(t, "POST", "/admin/lists/{id}/delete", map[string]string{"id": "1"}, asOwner, `{}`)
			if code != http.StatusConflict || out["error"] != tc.msg {
				t.Fatalf("%d %v, want 409 %q", code, out, tc.msg)
			}
		})
	}
}

// The refusals are part of the delete statement itself, so no other statement
// can land between a check and the delete.
func TestListsDeleteStatementGuards(t *testing.T) {
	for _, want := range []string{"o.kind = 'list' AND o.id <> g.id", "i.state IN ('planned', 'started', 'sending')"} {
		if !strings.Contains(sqlDeleteList, want) {
			t.Errorf("delete statement lacks %q", want)
		}
	}
}

func TestListsHostErrorIsOpaque(t *testing.T) {
	h, _ := site(t)
	interceptDB(t, sqlRule{"INSERT INTO segments (kind, slug, name, default_on)", func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
	}})
	code, out := listsCall(t, "POST", "/admin/lists", nil, asOwner, `{"name":"News"}`)
	if code != http.StatusServiceUnavailable || strings.Contains(strings.ToLower(errString(out)), "secret") {
		t.Fatalf("%d %v", code, out)
	}
	assertNoSecrets(t, h.logs, "secret detail")
}

func errString(out map[string]any) string { s, _ := out["error"].(string); return s }

func TestManifestListRoutesOwnerOnly(t *testing.T) {
	n := 0
	for _, r := range loadManifest(t).Routes {
		if strings.HasPrefix(r.Path, "/admin/lists") {
			n++
			if len(r.Roles) != 0 || r.Public {
				t.Errorf("%s %s: roles %v public %v, want the owner default", r.Method, r.Path, r.Roles, r.Public)
			}
		}
	}
	if n != 4 {
		t.Errorf("%d list routes, want 4", n)
	}
}

// TestListsDeleteGuardsPG runs the delete statement against Postgres: the last
// list stays, so "everyone" does not grow to members who opted out, and a list
// an unsent email goes to stays too.
func TestListsDeleteGuardsPG(t *testing.T) {
	e := openPGBare(t)
	e.migrateFresh(t)
	seed(t, e, `INSERT INTO segments (kind, slug, name) VALUES ('list', 'weekly', 'Weekly')`)
	seed(t, e, `INSERT INTO members (email, status) VALUES ('a@x.test', 'active'), ('b@x.test', 'active')`)
	seed(t, e, `INSERT INTO member_segments (member_id, segment_id) SELECT m.id, g.id FROM members m, segments g WHERE m.email = 'a@x.test' AND g.slug = 'newsletter'`)
	id := func(slug string) string {
		return strconv.FormatInt(count(t, e, `SELECT id FROM segments WHERE slug = '`+slug+`'`), 10)
	}
	del := func(slug string) (int, map[string]any) {
		return listsCall(t, "POST", "/admin/lists/{id}/delete", map[string]string{"id": id(slug)}, asOwner, `{}`)
	}
	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider) VALUES ('e1', 'Hello', '{"kind":"list","value":"weekly"}', 'now', 'planned', 'site')`)
	if code, out := del("weekly"); code != http.StatusConflict || out["error"] != "An email that is planned or sending goes to this list." {
		t.Fatalf("in use: %d %v", code, out)
	}
	seed(t, e, `UPDATE issues SET state = 'done'`)
	if code, out := del("weekly"); code != http.StatusOK {
		t.Fatalf("delete one of two: %d %v", code, out)
	}
	before, _, _, _ := countAudience(audience{"everyone", ""}, postAccess{Level: "public"})
	if code, out := del("newsletter"); code != http.StatusConflict || out["error"] != "Keep at least one list." {
		t.Fatalf("last list: %d %v", code, out)
	}
	if after, _, _, _ := countAudience(audience{"everyone", ""}, postAccess{Level: "public"}); after != before || before != 1 {
		t.Fatalf("everyone: %d then %d, want 1 and unchanged", before, after)
	}
	if code, _ := listsCall(t, "POST", "/admin/lists/{id}/delete", map[string]string{"id": "99999"}, asOwner, `{}`); code != http.StatusNotFound {
		t.Fatalf("missing: %d, want 404", code)
	}
}
