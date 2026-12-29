package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var (
	asOwner  = &sdk.HTTPUser{ID: "u-owner", Role: "owner"}
	asEditor = &sdk.HTTPUser{ID: "u-editor", Role: "editor"}
	asViewer = &sdk.HTTPUser{ID: "u-viewer", Role: "viewer"}
)

func adminCall(t *testing.T, method, pattern string, pv map[string]string, user *sdk.HTTPUser, query map[string][]string, body string) (int, map[string]any) {
	t.Helper()
	res, err := serve(sdk.HTTPRequest{Method: method, Path: pattern, Pattern: pattern, PathValues: pv, User: user, Query: query, Body: body, Headers: map[string]string{"content-type": "application/json; charset=utf-8"}})
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Body), &out); err != nil {
		t.Fatalf("%s %s: body %q: %v", method, pattern, res.Body, err)
	}
	return res.Status, out
}

func adminGet(t *testing.T, pattern string, user *sdk.HTTPUser, query map[string][]string) (int, map[string]any) {
	return adminCall(t, http.MethodGet, pattern, nil, user, query, "")
}

func adminPost(t *testing.T, pattern string, pv map[string]string, user *sdk.HTTPUser, body string) (int, map[string]any) {
	return adminCall(t, http.MethodPost, pattern, pv, user, nil, body)
}

func TestAdminRoles(t *testing.T) {
	site(t)
	if code, _ := adminGet(t, "/admin/members", asEditor, nil); code != 200 {
		t.Errorf("editor: %d", code)
	}
	if code, _ := adminGet(t, "/admin/members", asOwner, nil); code != 200 {
		t.Errorf("owner: %d", code)
	}
	for _, u := range []*sdk.HTTPUser{nil, asViewer} {
		for _, route := range []string{"/admin/me", "/admin/members"} {
			if code, _ := adminGet(t, route, u, nil); code != 403 {
				t.Errorf("%s as %v: %d", route, u, code)
			}
		}
		if code, _ := adminPost(t, "/admin/members", nil, u, `{"email":"a@example.com"}`); code != 403 {
			t.Errorf("add as %v: %d", u, code)
		}
		if code, _ := adminPost(t, "/admin/members/{id}/comp", map[string]string{"id": "1"}, u, `{"until":""}`); code != 403 {
			t.Errorf("comp as %v: %d", u, code)
		}
	}
	// The role helper behind both route families.
	if allow(asEditor, ownerOnly) || !allow(asOwner, ownerOnly) || allow(nil, ownerOnly) || !allow(asEditor, memberRoles) {
		t.Error("allow")
	}
}

func TestAdminMe(t *testing.T) {
	site(t)
	code, body := adminGet(t, "/admin/me", asEditor, nil)
	if code != 200 || body["ok"] != true || body["role"] != "editor" || !slices.Equal(toStrings(body["tabs"]), []string{"members", "people", "directory", "deliveries", "emails", "podcast"}) {
		t.Fatalf("%d %v", code, body)
	}
	if _, body := adminGet(t, "/admin/me", asOwner, nil); body["role"] != "owner" || !slices.Equal(toStrings(body["tabs"]), []string{"dashboard", "members", "people", "directory", "deliveries", "emails", "podcast", "tiers", "renewals", "import"}) {
		t.Fatalf("%v", body)
	}
	if code, _ := adminGet(t, "/admin/me", nil, nil); code != 403 {
		t.Fatalf("nil user: %d", code)
	}
}

func TestAdminMeReportsSignIn(t *testing.T) {
	h, _ := site(t)
	for settings, want := range map[string]bool{`{}`: true, `{"sign_in_enabled":false}`: false, `{"sign_in_enabled":true}`: true} {
		h.settings = settings
		if _, body := adminGet(t, "/admin/me", asOwner, nil); body["sign_in"] != want {
			t.Errorf("%s: sign_in %v, want %v", settings, body["sign_in"], want)
		}
	}
	delete(h.hostErr, sdk.FnSettingsGet)
	h.hostErr[sdk.FnSettingsGet] = errors.New("down")
	if _, body := adminGet(t, "/admin/me", asOwner, nil); body["sign_in"] != true {
		t.Errorf("settings error: sign_in %v", body["sign_in"])
	}
}

// TestAdminMeReportsSiteAddress: the admin page learns whether the site address
// is known, so it can warn the owner instead of leaving visitors a 503.
func TestAdminMeReportsSiteAddress(t *testing.T) {
	h, _ := site(t)
	if _, body := adminGet(t, "/admin/me", asOwner, nil); body["site_address"] != true {
		t.Errorf("with an address: site_address %v", body["site_address"])
	}
	h.entities = nil
	if _, body := adminGet(t, "/admin/me", asOwner, nil); body["site_address"] != false {
		t.Errorf("without an address: site_address %v", body["site_address"])
	}
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestAdminSearchEscapes(t *testing.T) {
	h, m := site(t)
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Name: "Ada 50%_", Status: "active", Created: t0},
		&memberRow{ID: 2, Email: "bob@example.com", Name: "Bob 500", Status: "active", Created: t0})
	code, body := adminGet(t, "/admin/members", asEditor, map[string][]string{"q": {"50%_"}})
	if code != 200 {
		t.Fatalf("%d", code)
	}
	var got []any
	for _, c := range h.callsOf(sdk.FnDBQuery) {
		if c.sql == sqlAdminMembers {
			got = c.args
		}
	}
	if len(got) != 3 || got[0] != `%50\%\_%` || got[1] != "" || got[2] != float64(0) {
		t.Fatalf("args %v", got)
	}
	if ms := body["members"].([]any); len(ms) != 1 || ms[0].(map[string]any)["email"] != "ada@example.com" {
		t.Fatalf("members %v", ms)
	}
	if code, _ := adminGet(t, "/admin/members", asEditor, map[string][]string{"q": {strings.Repeat("a", 101)}}); code != 400 {
		t.Fatalf("long q: %d", code)
	}
	if code, _ := adminGet(t, "/admin/members", asEditor, map[string][]string{"after": {"x"}}); code != 400 {
		t.Fatalf("bad cursor: %d", code)
	}
}

func TestAdminMembersPaging(t *testing.T) {
	_, m := site(t)
	for i := int64(1); i <= 60; i++ {
		m.members = append(m.members, &memberRow{ID: i, Email: "m" + strconv.FormatInt(i, 10) + "@example.com", Status: "active", Created: t0})
	}
	_, body := adminGet(t, "/admin/members", asEditor, nil)
	ms := body["members"].([]any)
	if len(ms) != 50 || ms[0].(map[string]any)["id"] != float64(60) || body["next"] != float64(11) {
		t.Fatalf("page 1: %d rows, next %v", len(ms), body["next"])
	}
	_, body = adminGet(t, "/admin/members", asEditor, map[string][]string{"after": {"11"}})
	if ms := body["members"].([]any); len(ms) != 10 || body["next"] != nil {
		t.Fatalf("page 2: %d rows, next %v", len(ms), body["next"])
	}
}

func TestAdminAddMember(t *testing.T) {
	h, m := site(t)
	code, body := adminPost(t, "/admin/members", nil, asEditor, `{"email":" Eve@Example.com ","name":"Eve","note":"met at the fair","labels":["VIP","Press Kit","vip"]}`)
	if code != 200 || body["ok"] != true || len(m.members) != 1 {
		t.Fatalf("%d %v", code, body)
	}
	r := m.members[0]
	if r.Email != "eve@example.com" || r.Status != "active" || r.AddedBy != "admin" || r.Name != "Eve" || r.Note != "met at the fair" {
		t.Fatalf("member %+v", r)
	}
	if len(m.consents) != 1 || m.consents[0].How != "admin" || !m.consents[0].Confirmed || m.consents[0].Kind != "signup" {
		t.Fatalf("consents %+v", m.consents)
	}
	if got := m.segmentsOf(r.ID, "label"); len(got) != 2 || got[0].Slug != "vip" || got[1].Slug != "press-kit" {
		t.Fatalf("labels %+v", got)
	}
	if code, body := adminPost(t, "/admin/members", nil, asEditor, `{"email":"eve@example.com"}`); code != 409 || body["error"] != "exists" {
		t.Fatalf("duplicate: %d %v", code, body)
	}
	for _, bad := range []string{`{"email":"nope"}`, `{"email":"a@example.com","labels":["***"]}`, `not json`, `{"email":"a@example.com"} {}`,
		`{"email":"a@example.com","name":"` + strings.Repeat("n", 201) + `"}`} {
		if code, _ := adminPost(t, "/admin/members", nil, asEditor, bad); code != 400 {
			t.Errorf("%.40s: %d", bad, code)
		}
	}
	if len(m.members) != 1 {
		t.Fatalf("a bad request added a member: %d", len(m.members))
	}
	assertNoSecrets(t, h.logs)
}

func TestAdminLabelsAndComp(t *testing.T) {
	_, m := site(t)
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active", Created: t0})
	m.segments = []*segmentRow{{ID: 1, Kind: "label", Slug: "old", Name: "Old"}, {ID: 2, Kind: "list", Slug: "weekly", Name: "Weekly"}}
	m.memberSegs[[2]int64{1, 1}] = true
	m.memberSegs[[2]int64{1, 2}] = true
	id := map[string]string{"id": "1"}
	if code, _ := adminPost(t, "/admin/members/{id}/labels", id, asEditor, `{"labels":["Fresh","Old"]}`); code != 200 {
		t.Fatalf("labels: %d", code)
	}
	if got := m.segmentsOf(1, "label"); len(got) != 2 {
		t.Fatalf("labels %+v", got)
	}
	if code, _ := adminPost(t, "/admin/members/{id}/labels", id, asEditor, `{"labels":["Fresh"]}`); code != 200 {
		t.Fatalf("labels: %d", code)
	}
	if got := m.segmentsOf(1, "label"); len(got) != 1 || got[0].Slug != "fresh" || len(m.segmentsOf(1, "list")) != 1 {
		t.Fatalf("labels not replaced, or a list touched: %+v", got)
	}
	if code, _ := adminPost(t, "/admin/members/{id}/labels", map[string]string{"id": "9"}, asEditor, `{"labels":[]}`); code != 404 {
		t.Fatalf("unknown member: %d", code)
	}
	if code, _ := adminPost(t, "/admin/members/{id}/comp", id, asEditor, `{"until":"2027-03-05"}`); code != 200 {
		t.Fatalf("comp: %d", code)
	}
	if c := m.members[0].CompUntil; c == nil || c.Format("2006-01-02") != "2027-03-05" {
		t.Fatalf("comp %v", c)
	}
	for _, bad := range []string{`{"until":"05/03/2027"}`, `{"until":"2027-13-01"}`, `{"until":5}`} {
		if code, _ := adminPost(t, "/admin/members/{id}/comp", id, asEditor, bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, _ := adminPost(t, "/admin/members/{id}/comp", id, asEditor, `{"until":""}`); code != 200 || m.members[0].CompUntil != nil {
		t.Fatalf("clear: %d %v", code, m.members[0].CompUntil)
	}
	if code, _ := adminPost(t, "/admin/members/{id}/comp", map[string]string{"id": "x"}, asEditor, `{"until":""}`); code != 400 {
		t.Fatalf("bad id: %d", code)
	}
}

func TestAdminHidesDBError(t *testing.T) {
	h, _ := site(t)
	h.hostErr[sdk.FnDBQuery] = &sdk.HostError{Code: sdk.ErrInternal, Message: "relation members: secret detail"}
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/members", User: asEditor})
	if res.Status != 503 || strings.Contains(res.Body, "secret") || strings.Contains(res.Body, "relation") {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	assertNoSecrets(t, h.logs)
	for _, l := range h.logs {
		if strings.Contains(l, "secret") {
			t.Errorf("log holds the host message: %q", l)
		}
	}
}

func TestAdminBodyNeedsJSON(t *testing.T) {
	site(t)
	post := func(ct, body string) int {
		h := map[string]string{}
		if ct != "" {
			h["content-type"] = ct
		}
		res, err := serve(sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/admin/members", User: asEditor, Body: body, Headers: h})
		if err != nil {
			t.Fatal(err)
		}
		return res.Status
	}
	const body = `{"email":"eve@example.com"}`
	for _, ct := range []string{"", "text/plain", "application/x-www-form-urlencoded", "application/jsonx", "multipart/form-data; boundary=x"} {
		if code := post(ct, body); code != 415 {
			t.Errorf("content-type %q: %d, want 415", ct, code)
		}
	}
	if code := post("application/json", `{"email":"eve@example.com","admin":true}`); code != 400 {
		t.Errorf("unknown key: %d, want 400", code)
	}
	for i, ct := range []string{"application/json", "Application/JSON; charset=utf-8"} {
		if code := post(ct, fmt.Sprintf(`{"email":"ok%d@example.com"}`, i)); code != 200 {
			t.Errorf("content-type %q: %d, want 200", ct, code)
		}
	}
}

// The People tab asks the server whether this role may open sealed details.
func TestAdminMeSensitive(t *testing.T) {
	h, _ := site(t)
	if _, body := adminGet(t, "/admin/me", asOwner, nil); body["sensitive"] != true {
		t.Errorf("owner: %v", body["sensitive"])
	}
	if _, body := adminGet(t, "/admin/me", asEditor, nil); body["sensitive"] != false {
		t.Errorf("editor: %v", body["sensitive"])
	}
	h.settings = `{"sensitive_roles":["owner","editor"]}`
	if _, body := adminGet(t, "/admin/me", asEditor, nil); body["sensitive"] != true {
		t.Errorf("editor allowed: %v", body["sensitive"])
	}
}
