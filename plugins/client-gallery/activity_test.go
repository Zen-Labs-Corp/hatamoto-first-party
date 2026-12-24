package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestActivitySQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlActivity, sqlVisit, sqlSessionUpsert} {
		assertGuardWords(t, q)
	}
}

func activityReq(user *sdk.HTTPUser, id string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: http.MethodGet, Path: "/admin/galleries/{id}/activity", Pattern: "/admin/galleries/{id}/activity",
		PathValues: map[string]string{"id": id}, User: user}
}

// TestActivityAuth checks no user and a bad id make no host call, and an unknown gallery answers 404 after one query.
func TestActivityAuth(t *testing.T) {
	h := newFakeHost(t)
	if res, _ := serve(activityReq(nil, "1")); res.Status != http.StatusForbidden {
		t.Errorf("no user = %d", res.Status)
	}
	if res, _ := serve(activityReq(asOwner, "x")); res.Status != http.StatusNotFound {
		t.Errorf("bad id = %d", res.Status)
	}
	h.noCalls()
	if res, _ := serve(activityReq(asEditor, "9")); res.Status != http.StatusNotFound {
		t.Errorf("unknown = %d", res.Status)
	}
	if n := len(h.fnCalls(sdk.FnDBQuery)); n != 1 {
		t.Errorf("%d queries, want 1", n)
	}
}

// TestActivityReply checks the reply adds the retention months and the deletion day to a closed gallery, and none to an open one.
func TestActivityReply(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"retention_months":6}`
	row := `{"closed_at":"2026-05-31T09:00:00Z","events":[{"kind":"mail"}],"visitors":[]}`
	h.answer = func(c call) (string, error) { return row, nil }
	code, body := adminRequest(t, activityReq(asOwner, "3"))
	if code != 200 || body["retention_months"] != float64(6) || body["delete_after"] != "2026-11-30" || body["closed_at"] != "2026-05-31T09:00:00Z" {
		t.Errorf("closed = %d %v", code, body)
	}
	if ev, _ := body["events"].([]any); len(ev) != 1 {
		t.Errorf("events = %v", body["events"])
	}
	row = `{"closed_at":null,"events":[],"visitors":[]}`
	if _, body = adminRequest(t, activityReq(asOwner, "3")); body["delete_after"] != nil || body["closed_at"] != nil {
		t.Errorf("open = %v", body)
	}
}

// TestSaveSessionRecordsToday checks the session write carries today (UTC) from the clock.
func TestSaveSessionRecordsToday(t *testing.T) {
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 5, 2, 23, 30, 0, 0, time.UTC) }
	h := newFakeHost(t)
	if err := saveSession(strings.Repeat("a", 64), 4, "a@example.com", now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if a := h.calls[0].args; len(a) != 5 || a[4] != "2026-05-02" {
		t.Errorf("args = %v", a)
	}
}
