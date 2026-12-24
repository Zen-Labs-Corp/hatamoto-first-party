package main

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// noHostCalls makes any host call fail the test.
func noHostCalls(t *testing.T) {
	t.Helper()
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, _, _ any) error {
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
}

// TestRenderPageOtherPathPassesThrough checks a path outside /g/ and /galleries comes back unchanged with no host call.
func TestRenderPageOtherPathPassesThrough(t *testing.T) {
	noHostCalls(t)
	in := sdk.PageContext{Path: "/gallery", Blocks: []sdk.Block{{ID: "b1", Type: "text"}, {ID: "b2", Type: "image"}}}
	raw, _ := json.Marshal(in)
	out, err := guest.Handle(sdk.RenderPage.Export(), raw)
	if err != nil {
		t.Fatal(err)
	}
	var got sdk.PageContext
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Blocks) != 2 || got.Blocks[0].ID != "b1" || got.Blocks[1].ID != "b2" || got.Path != in.Path {
		t.Fatalf("page changed: %+v", got)
	}
}

// TestRetentionCronRuns checks the retention cron export runs the job.
func TestRetentionCronRuns(t *testing.T) {
	h := newFakeHost(t)
	if _, err := guest.Handle(guest.CronExport("retention"), []byte(`{"name":"retention"}`)); err != nil {
		t.Error(err)
	}
	if n := len(h.fnCalls(sdk.FnDBExec)); n == 0 {
		t.Error("the job made no statement")
	}
}

// TestExpiryPurges checks the expiry job runs its four DELETEs and goes on after an error.
func TestExpiryPurges(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "cg_door_fails") {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom"}
		}
		return "null", nil
	}
	if _, err := guest.Handle(guest.CronExport("expiry"), []byte(`{"name":"expiry"}`)); err != nil {
		t.Fatal(err)
	}
	want := []string{"cg_door_fails", "cg_find_limits", "cg_mail_log", "cg_sessions"}
	got := h.fnCalls(sdk.FnDBExec)
	if len(got) != len(want) {
		t.Fatalf("db.exec calls = %d, want 4", len(got))
	}
	for i, c := range got {
		if !strings.HasPrefix(c.sql, "DELETE FROM "+want[i]) {
			t.Errorf("call %d: %q", i, c.sql)
		}
		assertGuardWords(t, c.sql)
	}
}

// TestPublicAndLaterRoutes404 checks routes without a handler answer 404 and call nothing.
func TestPublicAndLaterRoutes404(t *testing.T) {
	noHostCalls(t)
	b, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m sdk.Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	later := map[string]bool{
		"GET /admin/galleries/{id}/picks": true, "GET /admin/galleries/{id}/picks.csv": true,
		"POST /admin/galleries/{id}/picks/reopen": true, "POST /admin/galleries/{id}/invite": true,
		"POST /admin/galleries/{id}/extend": true, "POST /admin/galleries/{id}/close": true,
		"POST /admin/galleries/{id}/reopen": true, "GET /admin/galleries/{id}/activity": true,
		"POST /admin/galleries/{id}/visitors/{visitor}/delete": true, "POST /admin/galleries/{id}/data/delete": true,
	}
	n := 0
	for _, r := range m.Routes {
		if r.Method == "POST" && (r.Path == "/door/{code}" || r.Path == "/find") {
			continue // built: door_test.go, find_test.go
		}
		if r.Path == "/unsubscribe/{token}" {
			continue // built: unsubscribe_test.go
		}
		if !r.Public && !later[r.Method+" "+r.Path] {
			continue
		}
		n++
		var user *sdk.HTTPUser
		if !r.Public {
			user = &sdk.HTTPUser{Role: "owner"}
		}
		res, err := serve(sdk.HTTPRequest{Method: r.Method, Path: r.Path, Pattern: r.Path, User: user})
		if err != nil || res.Status != http.StatusNotFound || !strings.Contains(res.Body, "not found") {
			t.Errorf("%s %s: status %d err %v", r.Method, r.Path, res.Status, err)
		}
	}
	if n != 14 {
		t.Errorf("checked %d routes, want 14", n)
	}
}
