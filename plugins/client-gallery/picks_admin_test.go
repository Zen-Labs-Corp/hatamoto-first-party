package main

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestPicksAdminSQLGuardWords(t *testing.T) {
	assertGuardWords(t, sqlOwnerPicks)
	assertGuardWords(t, sqlReopen)
}

// picksAdminReq is an admin request for a route of gallery id.
func picksAdminReq(method, pattern, id string, user *sdk.HTTPUser) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: method, Path: pattern, Pattern: pattern, PathValues: map[string]string{"id": id}, User: user}
}

var picksAdminRoutes = []struct{ method, pattern string }{
	{"GET", "/admin/galleries/{id}/picks"},
	{"GET", "/admin/galleries/{id}/picks.csv"},
	{"POST", "/admin/galleries/{id}/picks/reopen"},
}

// TestPicksAdminRefusals checks no user is 403 before any host call, a bad id is 404, and a missing gallery is 404.
func TestPicksAdminRefusals(t *testing.T) {
	h := newFakeHost(t)
	for _, rt := range picksAdminRoutes {
		res, err := serve(picksAdminReq(rt.method, rt.pattern, "3", nil))
		if err != nil || res.Status != http.StatusForbidden {
			t.Errorf("%s: no user = %d", rt.pattern, res.Status)
		}
	}
	h.noCalls()
	for _, rt := range picksAdminRoutes {
		for _, id := range []string{"x", "0", "-1", ""} {
			if res, _ := serve(picksAdminReq(rt.method, rt.pattern, id, asOwner)); res.Status != http.StatusNotFound {
				t.Errorf("%s id %q = %d", rt.pattern, id, res.Status)
			}
		}
	}
	h.noCalls()
	h.execRows = 0
	for _, rt := range picksAdminRoutes { // the fake answers null for a query: no such gallery
		if res, _ := serve(picksAdminReq(rt.method, rt.pattern, "3", asEditor)); res.Status != http.StatusNotFound {
			t.Errorf("%s unknown gallery = %d", rt.pattern, res.Status)
		}
	}
}

// TestPicksAdminBodies checks the JSON and CSV answers from a stored list and that errors carry no host text.
func TestPicksAdminBodies(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"title":"Spring","picks_open":false,"pick_limit":5,"sent":{"by":"Hartley Sam","at":"2026-08-02T21:14:00Z","message":"Ours","count":3},
		  "rows":[{"name":"A.jpg","set":"Ceremony","note":""},{"name":"B.v2.CR3","set":"Party","note":"Warmer, please"},{"name":"C","set":"Party","note":""}],
		  "notes":[{"name":"B.v2.CR3","body":"Warmer, please"}]}`, nil
	}
	code, body := adminRequest(t, picksAdminReq("GET", "/admin/galleries/{id}/picks", "3", asOwner))
	if code != 200 || body["ok"] != true || body["filter"] != "A OR B.v2 OR C" || body["names"] != "A.jpg\nB.v2.CR3\nC" || body["title"] != "Spring" || body["picks_open"] != false {
		t.Fatalf("json = %d %v", code, body)
	}
	if sent, _ := body["sent"].(map[string]any); sent["by"] != "Hartley Sam" || sent["count"] != float64(3) {
		t.Errorf("sent = %v", body["sent"])
	}
	res, _ := serve(picksAdminReq("GET", "/admin/galleries/{id}/picks.csv", "3", asEditor))
	if res.Status != 200 || res.Headers["Content-Type"] != "text/csv; charset=utf-8" ||
		res.Headers["Content-Disposition"] != `attachment; filename="picks.csv"` || res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("csv answer = %d %v", res.Status, res.Headers)
	}
	if want := "file,set,note\nA.jpg,Ceremony,\nB.v2.CR3,Party,\"Warmer, please\"\nC,Party,\n"; res.Body != want {
		t.Errorf("csv = %q", res.Body)
	}
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
	}
	res, _ = serve(picksAdminReq("GET", "/admin/galleries/{id}/picks", "3", asOwner))
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "secret") {
		t.Errorf("host error = %d %q", res.Status, res.Body)
	}
}

// TestPicksAdminReopen checks the reopen statement and answer.
func TestPicksAdminReopen(t *testing.T) {
	h := newFakeHost(t)
	res, _ := serve(picksAdminReq("POST", "/admin/galleries/{id}/picks/reopen", "3", asOwner))
	if res.Status != 200 || len(h.calls) != 1 || h.calls[0].sql != sqlReopen || h.calls[0].args[0] != float64(3) {
		t.Errorf("reopen = %d %+v", res.Status, h.calls)
	}
}

// TestPicksAdminHasNoPickEditing checks no admin route takes a file id: the owner only reopens.
func TestPicksAdminHasNoPickEditing(t *testing.T) {
	for _, q := range []string{sqlOwnerPicks, sqlReopen} {
		for _, bad := range []string{"INSERT INTO cg_picks", "DELETE FROM cg_picks", "UPDATE cg_picks"} {
			if strings.Contains(q, bad) {
				t.Errorf("admin statement holds %q", bad)
			}
		}
	}
	for _, rt := range picksAdminRoutes {
		if strings.Contains(rt.pattern, "{file}") || strings.Contains(rt.pattern, "{media}") {
			t.Errorf("route %s names a file", rt.pattern)
		}
	}
}

// TestAdminUILabelsCopyFields checks the copy fields get a real aria-label: a quoted "aria-label" key only sets a script property.
func TestAdminUILabelsCopyFields(t *testing.T) {
	b, err := os.ReadFile("ui/app.js")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"aria-label":`) || strings.Count(string(b), "ariaLabel:") < 2 {
		t.Error("the filter and names fields need ariaLabel")
	}
}
