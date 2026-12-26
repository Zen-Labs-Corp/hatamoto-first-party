package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const adminSecrets = `{"postal_address":"1 Main St","email_provider":"site","postmark_token":"pm-token-secret","postmark_webhook_secret":"pm-hook-secret",` +
	`"ses_access_key_id":"ses-key-id","ses_secret_key":"ses-secret","mailgun_key":"mg-key","mailgun_webhook_signing_key":"mg-sign-secret"}`

// adminNL calls a newsletter admin route and returns the status and raw body.
func adminNL(method, pattern string, pv map[string]string, user *sdk.HTTPUser, query map[string][]string, body string) (int, string) {
	res := serveNewsletterAdmin(sdk.HTTPRequest{
		Method: method, Pattern: pattern, PathValues: pv, User: user, Query: query, Body: body,
		Headers: map[string]string{"content-type": "application/json; charset=utf-8"},
	})
	return res.Status, res.Body
}

// adminFixture is the plan fixture with secrets in the settings, the post list
// and the issue list answered.
func adminFixture(t *testing.T) (*nlHost, *imodel) {
	t.Helper()
	h, m := planFixture(t, "published")
	h.settings = adminSecrets
	h.entities = append(h.entities, map[string]any{"id": "s", "path": "/signin", "url": "https://example.org/signin"})
	base := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesList {
			var a struct{ Status string }
			b, _ := json.Marshal(args)
			_ = json.Unmarshal(b, &a)
			items := []any{}
			if a.Status == "published" {
				items = append(items, map[string]any{"id": "e1", "name": "A title", "status": "published"})
			}
			return jsonInto(mustJSON(map[string]any{"items": items, "next_cursor": nil}), out)
		}
		return base(fn, args, out)
	}
	interceptDB(t,
		sqlRule{"FROM issues i LEFT JOIN sends s", okCell(`[{"id":4,"entity_id":"e1","title":"A title","audience":{"kind":"everyone"},"mode":"now","state":"sending","total":8,"settled":5,"sent":4,"opened":2,"unknown":1}]`)},
		sqlRule{"FROM segments g WHERE g.kind IN", okCell(`[{"kind":"list","slug":"weekly","name":"Weekly","count":7},{"kind":"label","slug":"vip","name":"VIP","count":2}]`)},
		sqlRule{"FROM email_segments ORDER BY name", okCell(`[{"id":1,"name":"Readers","filter":{"kind":"source","value":"/posts/a"}}]`)},
		sqlRule{"INSERT INTO email_segments", okCell("")},
		sqlRule{"FROM podcast_show", func([]any) (string, int64, error) { return "", 0, errors.New("no show") }},
		sqlRule{"WHERE id = $1::bigint AND state = 'planned'", func([]any) (string, int64, error) { return "", 0, nil }},
		sqlRule{"UPDATE issues SET state = CASE", func([]any) (string, int64, error) { return "", 0, nil }},
		sqlRule{"WHERE id = $1::bigint AND state = 'cancelled' AND finished_at", func([]any) (string, int64, error) { return "", 0, nil }}, // stop recheck: no sends
		sqlRule{"SELECT state FROM issues WHERE id", okCell(`""`)},
	)
	return h, m
}

func TestAdminRolesEmails(t *testing.T) {
	plan := `{"entity_id":"e1","mode":"now","audience":{"kind":"everyone"}}`
	for _, tc := range []struct {
		name, method, pattern, body string
		pv                          map[string]string
	}{
		{"emails", "GET", "/admin/emails", "", nil},
		{"plan", "POST", "/admin/emails/plan", plan, nil},
		{"test", "POST", "/admin/emails/test", `{"entity_id":"e1","to":"me@example.com","variant":"full"}`, nil},
		{"cancel", "POST", "/admin/emails/{id}/cancel", `{}`, map[string]string{"id": "1"}},
		{"stop", "POST", "/admin/emails/{id}/stop", `{}`, map[string]string{"id": "1"}},
		{"segments", "GET", "/admin/segments", "", nil},
		{"save segment", "POST", "/admin/segments", `{"name":"Fans","filter":{"kind":"label","value":"vip"}}`, nil},
	} {
		for _, u := range []*sdk.HTTPUser{asEditor, asOwner} {
			h, _ := adminFixture(t)
			code, body := adminNL(tc.method, tc.pattern, tc.pv, u, nil, tc.body)
			// The cancel and the stop find no issue; every other route works.
			want := http.StatusOK
			if tc.name == "cancel" || tc.name == "stop" {
				want = http.StatusNotFound
			}
			if (tc.name == "cancel" || tc.name == "stop") && code == http.StatusServiceUnavailable {
				t.Fatalf("%s/%s: unavailable %v", tc.name, u.Role, h.logs)
			}
			if code != want {
				t.Errorf("%s as %s: %d %s", tc.name, u.Role, code, body)
			}
			for _, secret := range []string{"pm-token-secret", "pm-hook-secret", "ses-key-id", "ses-secret", "mg-key", "mg-sign-secret", "1 Main St"} {
				if strings.Contains(body, secret) {
					t.Errorf("%s as %s: body holds %q", tc.name, u.Role, secret)
				}
			}
		}
		for _, u := range []*sdk.HTTPUser{nil, asViewer} {
			adminFixture(t)
			if code, _ := adminNL(tc.method, tc.pattern, tc.pv, u, nil, tc.body); code != http.StatusForbidden {
				t.Errorf("%s as %v: %d, want 403", tc.name, u, code)
			}
		}
	}
}

func TestAdminEmailsPayload(t *testing.T) {
	adminFixture(t)
	code, body := adminNL("GET", "/admin/emails", nil, asEditor, nil, "")
	var got struct {
		Ready     bool   `json:"ready"`
		Block     string `json:"block"`
		Provider  string `json:"provider"`
		PostalSet bool   `json:"postal_set"`
		Posts     []struct {
			ID, Status string
		} `json:"posts"`
		Issues []map[string]any `json:"issues"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || code != 200 {
		t.Fatalf("%d %s %v", code, body, err)
	}
	if !got.Ready || got.Block != "" || got.Provider != "site" || !got.PostalSet || len(got.Posts) != 1 || got.Posts[0].ID != "e1" {
		t.Errorf("payload %+v", got)
	}
	if len(got.Issues) != 1 || got.Issues[0]["progress_pct"] != float64(62) || got.Issues[0]["opens_pct"] != float64(50) || got.Issues[0]["unknown"] != float64(1) {
		t.Errorf("issues %v", got.Issues)
	}

	// No postal address: the panel says why, with no setting value.
	h, _ := adminFixture(t)
	h.settings = `{"email_provider":"site"}`
	_, body = adminNL("GET", "/admin/emails", nil, asEditor, nil, "")
	if !strings.Contains(body, `"ready":false`) || !strings.Contains(body, "Set a postal address in Settings first.") || !strings.Contains(body, `"postal_set":false`) {
		t.Errorf("blocked payload %s", body)
	}
}

func TestAdminSegmentsAndBodies(t *testing.T) {
	adminFixture(t)
	code, body := adminNL("GET", "/admin/segments", nil, asEditor, nil, "")
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	var got struct {
		Segments []segmentView `json:"segments"`
	}
	_ = json.Unmarshal([]byte(body), &got)
	var names []string
	for _, s := range got.Segments {
		names = append(names, s.Group+":"+s.Name)
	}
	want := "built-in:Everyone built-in:Free members built-in:Paid members list:Weekly label:VIP saved:Readers"
	if strings.Join(names, " ") != want {
		t.Errorf("segments %v", names)
	}
	for _, bad := range []string{
		`{"name":"","filter":{"kind":"everyone"}}`,
		`{"name":"x","filter":{"kind":"nope"}}`,
		`{"name":"x","filter":{"kind":"list","value":"No Slug"}}`,
		`{"name":"x","filter":{"kind":"everyone"},"extra":1}`,
	} {
		if code, _ := adminNL("POST", "/admin/segments", nil, asEditor, nil, bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, _ := adminNL("POST", "/admin/emails/{id}/cancel", map[string]string{"id": "1x"}, asEditor, nil, ""); code != 400 {
		t.Errorf("bad id: %d", code)
	}
	res := serveNewsletterAdmin(sdk.HTTPRequest{Method: "POST", Pattern: "/admin/emails/plan", User: asEditor, Body: plan0, Headers: map[string]string{"content-type": "text/plain"}})
	if res.Status != http.StatusUnsupportedMediaType {
		t.Errorf("content type: %d", res.Status)
	}
	if code, _ := adminNL("POST", "/admin/emails/plan", nil, asEditor, nil, `{"entity_id":"e1","mode":"now","audience":{"kind":"everyone"},"settings":{}}`); code != 400 {
		t.Errorf("unknown key: %d", code)
	}
}

const plan0 = `{"entity_id":"e1","mode":"now","audience":{"kind":"everyone"}}`

// TestAdminManifestRoles: the Emails routes are for the owner and the editor;
// no route reads or writes settings, so provider keys stay with the owner's
// Settings tab.
func TestAdminManifestRoles(t *testing.T) {
	n := 0
	for _, r := range loadManifest(t).Routes {
		if strings.HasPrefix(r.Path, "/admin/emails") || strings.HasPrefix(r.Path, "/admin/segments") {
			n++
			if got := strings.Join(r.Roles, ","); got != "owner,editor" || r.Public {
				t.Errorf("%s %s: roles %q public %v", r.Method, r.Path, got, r.Public)
			}
		}
		if strings.Contains(r.Path, "settings") {
			t.Errorf("route %s touches settings", r.Path)
		}
	}
	if n != 7 {
		t.Errorf("%d Emails routes, want 7", n)
	}
}

// TestAdminSQLPG runs the Emails and segments statements on real Postgres.
func TestAdminSQLPG(t *testing.T) {
	e := openPG(t)
	e.settings = `{"postal_address":"1 Main St","email_provider":"site"}`
	seed(t, e, `INSERT INTO members (email, status, added_by) VALUES ('a@example.com', 'active', 'form'), ('b@example.com', 'active', 'form')`)
	seed(t, e, `INSERT INTO segments (kind, slug, name) VALUES ('list', 'weekly', 'Weekly'), ('label', 'vip', 'VIP')`)
	seed(t, e, `INSERT INTO member_segments (member_id, segment_id) SELECT m.id, g.id FROM members m, segments g WHERE m.email = 'a@example.com'`)
	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider) VALUES ('e1', 'Hello', '{"kind":"everyone"}', 'now', 'sending', 'site')`)
	seed(t, e, `INSERT INTO sends (issue_id, member_id, code, variant, state, opened_at) SELECT (SELECT id FROM issues), id, md5(email) || md5(email || 'x'), 'full', 'sent', now() FROM members`)
	if code, body := adminNL("POST", "/admin/segments", nil, asEditor, nil, `{"name":"Fans","filter":{"kind":"label","value":"vip"}}`); code != 200 {
		t.Fatalf("save: %d %s", code, body)
	}
	if code, _ := adminNL("POST", "/admin/segments", nil, asEditor, nil, `{"name":"Fans","filter":{"kind":"free"}}`); code != 409 {
		t.Errorf("duplicate name: %d", code)
	}
	code, body := adminNL("GET", "/admin/segments", nil, asEditor, nil, "")
	var got struct {
		Segments []segmentView `json:"segments"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil || code != 200 || len(got.Segments) != 6 {
		t.Fatalf("segments: %d %s", code, body)
	}
	// The site has a list, so only members on it are recipients (D28).
	if c := got.Segments[0].Count; c == nil || *c != 1 {
		t.Errorf("everyone count %v", c)
	}
	code, body = adminNL("GET", "/admin/emails", nil, asEditor, nil, "")
	if code != 200 || !strings.Contains(body, `"progress_pct":100`) || !strings.Contains(body, `"opens_pct":100`) {
		t.Errorf("emails: %d %s", code, body)
	}
}

// A provider account problem found while sending shows in the tab's state like
// a missing postal address.
func TestAdminEmailsShowsSendBlock(t *testing.T) {
	adminFixture(t)
	interceptDB(t, sqlRule{"FROM issues i LEFT JOIN sends s", okCell(`[{"id":4,"entity_id":"e1","title":"A title","audience":{"kind":"everyone"},"mode":"now","state":"sending","total":8,"settled":0,"sent":0,"opened":0,"unknown":0,"blocked_reason":"` + senderUnverified + `"}]`)})
	_, body := adminNL("GET", "/admin/emails", nil, asEditor, nil, "")
	if !strings.Contains(body, `"block":"`+senderUnverified+`"`) {
		t.Errorf("payload %s", body)
	}
}

// A pause of one issue (its post was withdrawn) is shown on that issue's row;
// only an account problem blocks the tab, so Save stays on for other posts.
func TestAdminEmailsPauseDoesNotBlockTab(t *testing.T) {
	adminFixture(t)
	interceptDB(t, sqlRule{"FROM issues i LEFT JOIN sends s", okCell(`[{"id":4,"entity_id":"e1","title":"A title","audience":{"kind":"everyone"},"mode":"now","state":"sending","total":8,"settled":0,"sent":0,"opened":0,"unknown":0,"blocked_reason":"` + pausedReason + `"}]`)})
	_, body := adminNL("GET", "/admin/emails", nil, asEditor, nil, "")
	var got struct {
		Ready  bool   `json:"ready"`
		Block  string `json:"block"`
		Issues []struct {
			Paused string `json:"paused_reason"`
		} `json:"issues"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Ready || got.Block != "" || len(got.Issues) != 1 || got.Issues[0].Paused != pausedReason {
		t.Errorf("payload %s", body)
	}
}

// TestAdminStopStates: stop answers by what the issue turned into.
func TestAdminStopStates(t *testing.T) {
	for _, tc := range []struct {
		state string
		want  int
	}{{"stopped", 200}, {"cancelled", 200}, {"planned", 409}, {"done", 409}, {"", 404}} {
		adminFixture(t)
		interceptDB(t, sqlRule{"SELECT state FROM issues WHERE id", okCell(`"` + tc.state + `"`)})
		if code, body := adminNL("POST", "/admin/emails/{id}/stop", map[string]string{"id": "4"}, asOwner, nil, ""); code != tc.want {
			t.Errorf("state %q: %d %s", tc.state, code, body)
		}
	}
	adminFixture(t)
	if code, _ := adminNL("POST", "/admin/emails/{id}/stop", map[string]string{"id": "x"}, asEditor, nil, ""); code != 400 {
		t.Errorf("bad id: %d", code)
	}
}

// entitiesListCalls records the arguments of every entities.list call.
func entitiesListCalls(t *testing.T) *[]map[string]any {
	t.Helper()
	var calls []map[string]any
	base := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesList {
			var a map[string]any
			b, _ := json.Marshal(args)
			_ = json.Unmarshal(b, &a)
			calls = append(calls, a)
		}
		return base(fn, args, out)
	}
	return &calls
}

func TestRecentPostsAsksForPosts(t *testing.T) {
	adminFixture(t)
	calls := entitiesListCalls(t)
	recentPosts()
	var statuses []string
	for _, c := range *calls {
		if c["schema_slug"] != "post" && c["schema_slug"] != "episode" {
			t.Errorf("entities.list without the post schema: %v", c)
		}
		statuses = append(statuses, c["status"].(string))
	}
	if strings.Join(statuses, ",") != "scheduled,published" {
		t.Errorf("statuses %v, want scheduled,published", statuses)
	}
}

// The panel lists the show's episodes next to posts; a show that cannot be
// read leaves the posts alone.
func TestRecentPostsListsEpisodes(t *testing.T) {
	adminFixture(t)
	base := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesList {
			var a struct {
				Schema string `json:"schema_slug"`
				Status string `json:"status"`
			}
			b, _ := json.Marshal(args)
			_ = json.Unmarshal(b, &a)
			items := []any{}
			if a.Status == "published" {
				items = append(items, map[string]any{"id": a.Schema + "1", "name": "A " + a.Schema, "status": "published"})
			}
			return jsonInto(mustJSON(map[string]any{"items": items, "next_cursor": nil}), out)
		}
		return base(fn, args, out)
	}
	titles := func() string {
		var got []string
		for _, p := range recentPosts() {
			got = append(got, p.Title)
		}
		return strings.Join(got, ",")
	}
	interceptDB(t, sqlRule{"FROM podcast_show", okCell(`{"content_type":"episode"}`)})
	if got := titles(); got != "A post,A episode" {
		t.Errorf("with a show: %q", got)
	}
	interceptDB(t, sqlRule{"FROM podcast_show", func([]any) (string, int64, error) { return "", 0, errors.New("down") }})
	if got := titles(); got != "A post" {
		t.Errorf("show unreadable: %q", got)
	}
}

// 50 posts must not push the episode out of the picker.
func TestRecentPostsKeepsEpisodesBehindManyPosts(t *testing.T) {
	adminFixture(t)
	base := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesList {
			var a struct {
				Schema string `json:"schema_slug"`
				Status string `json:"status"`
			}
			b, _ := json.Marshal(args)
			_ = json.Unmarshal(b, &a)
			items := []any{}
			if a.Status == "published" && a.Schema == "post" {
				for i := 0; i < 50; i++ {
					items = append(items, map[string]any{"id": "p" + strconv.Itoa(i), "name": "Post", "status": "published"})
				}
			}
			if a.Status == "published" && a.Schema == "episode" {
				items = append(items, map[string]any{"id": "e1", "name": "Episode", "status": "published"})
			}
			return jsonInto(mustJSON(map[string]any{"items": items, "next_cursor": nil}), out)
		}
		return base(fn, args, out)
	}
	interceptDB(t, sqlRule{"FROM podcast_show", okCell(`{"content_type":"episode"}`)})
	posts, episodes := 0, 0
	for _, p := range recentPosts() {
		if p.Title == "Episode" {
			episodes++
		} else {
			posts++
		}
	}
	if posts != 50 || episodes != 1 {
		t.Errorf("%d posts, %d episodes; want 50 and 1", posts, episodes)
	}
}

func TestEmailsTestToPrefill(t *testing.T) {
	testTo := func(u *sdk.HTTPUser) string {
		t.Helper()
		code, body := adminNL("GET", "/admin/emails", nil, u, nil, "")
		var got struct {
			TestTo string `json:"test_to"`
		}
		if code != 200 || json.Unmarshal([]byte(body), &got) != nil {
			t.Fatalf("emails: %d %s", code, body)
		}
		return got.TestTo
	}
	h, _ := adminFixture(t)
	h.settings = `{"postal_address":"1 Main St","email_provider":"site","sender_email":"news@example.com"}`
	if got := testTo(asOwner); got != "news@example.com" {
		t.Errorf("owner, sender only: %q", got)
	}
	h.settings = `{"postal_address":"1 Main St","email_provider":"site","sender_email":"news@example.com","reply_to":"reply@example.com"}`
	if got := testTo(asOwner); got != "reply@example.com" {
		t.Errorf("owner, reply-to: %q", got)
	}
	if got := testTo(asEditor); got != "" {
		t.Errorf("editor sees a setting: %q", got)
	}
	if code, body := adminNL("POST", "/admin/emails/test", nil, asEditor, nil, `{"entity_id":"e1","to":"me@example.com","variant":"full"}`); code != 200 {
		t.Fatalf("test send: %d %s", code, body)
	}
	if got := testTo(asEditor); got != "me@example.com" {
		t.Errorf("editor after a test send: %q", got)
	}
	if got := testTo(asOwner); got != "reply@example.com" {
		t.Errorf("owner's address changed by the editor's test: %q", got)
	}
}
