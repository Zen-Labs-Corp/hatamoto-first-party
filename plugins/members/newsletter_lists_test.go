package main

import (
	"net/http"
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
		sqlRule{"FROM issues i JOIN segments g", okCell("0")},
		sqlRule{"DELETE FROM segments WHERE id", okCell("")},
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
		sqlRule{"FROM issues i JOIN segments g", okCell("0")},
		sqlRule{"DELETE FROM segments WHERE id", none},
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

func TestListsDeleteRefusedWhileInUse(t *testing.T) {
	site(t)
	seen := interceptDB(t,
		sqlRule{"FROM issues i JOIN segments g", okCell("2")},
		sqlRule{"DELETE FROM segments WHERE id", okCell("")},
	)
	if code, _ := listsCall(t, "POST", "/admin/lists/{id}/delete", map[string]string{"id": "1"}, asOwner, `{}`); code != http.StatusConflict {
		t.Fatalf("in use: %d, want 409", code)
	}
	for _, c := range *seen {
		if strings.HasPrefix(c.sql, "DELETE") {
			t.Fatal("deleted a list an email still goes to")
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
