package main

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const testManageTok = "cdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcdcd"

func manageReq(tok string, q url.Values) sdk.HTTPRequest {
	r := confirmReq(tok, q)
	r.Pattern = "/r/manage/{token}"
	return r
}

// manageHost answers the lookup with a published review and the delete with
// its entry; dash is the page path entities.get knows ("" = none).
func manageHost(t *testing.T, dash string) *mailHost {
	h := reviewHost(t)
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH d AS") {
			return `{"entity_id":"e1"}`, nil
		}
		return `{"id":7,"stars":4,"body":"Lovely visit.","status":"published","entry":"Cedar Hall","path":"/places/cedar-hall"}`, nil
	}
	h.entities = func(fn string, args map[string]any) (string, error) {
		if p, _ := args["path"].(string); p != "" && p == dash {
			return `{"id":"p9","url":"https://shop.example` + dash + `"}`, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound}
	}
	if dash != "" {
		h.kv[keyReviewDash] = []byte(`"` + dash + `"`)
	}
	return h
}

func TestFillDashboardRemembersThePathOnce(t *testing.T) {
	h := newFakeHost(t)
	hmacSecret() // the signing key is stored on first use; keep it out of the count
	h.kvSets = nil
	blocks := []sdk.Block{dashBlock("")}
	p := dashCtx("", false, blocks[0])
	fillDashboard(p, blocks, defaultSettings())
	fillDashboard(p, blocks, defaultSettings())
	if len(h.kvSets) != 1 || h.kvSets[0] != keyReviewDash {
		t.Errorf("kv sets = %v, want one %s", h.kvSets, keyReviewDash)
	}
	if string(h.kv[keyReviewDash]) != `"/account"` {
		t.Errorf("stored %s", h.kv[keyReviewDash])
	}
	p.Path = "/me"
	fillDashboard(p, blocks, defaultSettings())
	if len(h.kvSets) != 2 || string(h.kv[keyReviewDash]) != `"/me"` {
		t.Errorf("a changed path is not stored: %v %s", h.kvSets, h.kv[keyReviewDash])
	}
}

func TestFillDashboardIgnoresHiddenBlockAndBadPath(t *testing.T) {
	h := newFakeHost(t)
	hmacSecret()
	h.kvSets = nil
	b := dashBlock("")
	b.Hidden = true
	fillDashboard(dashCtx("", false, b), []sdk.Block{b}, defaultSettings())
	b.Hidden = false
	p := dashCtx("", false, b)
	p.Path = "/a//b"
	fillDashboard(p, []sdk.Block{b}, defaultSettings())
	if len(h.kvSets) != 0 {
		t.Errorf("kv sets = %v", h.kvSets)
	}
}

func TestReviewManageRedirectsWithASignedViewNotTheToken(t *testing.T) {
	manageHost(t, "/account")
	key, _ := hmacSecret()
	r := serveReviewManage(manageReq(testManageTok, nil))
	loc := location(t, r)
	if strings.Contains(loc, testManageTok) {
		t.Errorf("the raw token is in the Location: %q", loc)
	}
	path, v := viewOf(t, key, loc)
	if path != "/account" || v.K != "rmanage" || v.L != "7" {
		t.Errorf("path %q view %+v", path, v)
	}
	if v.X-now().Unix() != 30*60 {
		t.Errorf("view lives %ds", v.X-now().Unix())
	}
}

func TestReviewManageFallbackShowsReviewAndDeleteLink(t *testing.T) {
	h := manageHost(t, "")
	r := serveReviewManage(manageReq(testManageTok, nil))
	if r.Status != 200 || !strings.Contains(r.Body, "Lovely visit.") || !strings.Contains(r.Body, "Delete my review") || !strings.Contains(r.Body, "Status: published.") {
		t.Fatalf("status %d body %q", r.Status, r.Body)
	}
	if !strings.Contains(r.Body, `<form method="post" action="/p/listings/r/manage/`+testManageTok+`"`) || strings.Contains(r.Body, "?go=") {
		t.Error("no delete form")
	}
	if countStmts(h, "DELETE") != 0 {
		t.Error("a GET without go deleted")
	}
}

func TestReviewManageDeleteNeedsAValidGo(t *testing.T) {
	h := manageHost(t, "")
	key, _ := hmacSecret()
	later := now().Add(60e9).Unix()
	for name, g := range map[string]string{
		"junk":     "junk",
		"expired":  signView(key, view{K: "rdelete", L: "7", X: now().Unix() - 1}),
		"kind":     signView(key, view{K: "rmanage", L: "7", X: later}),
		"other id": signView(key, view{K: "rdelete", L: "8", X: later}),
	} {
		if r := serveReviewManagePost(managePost(testManageTok, url.Values{"go": {g}})); r.Status != 410 {
			t.Errorf("%s: status %d", name, r.Status)
		}
	}
	if countStmts(h, "DELETE") != 0 {
		t.Fatal("a bad go deleted")
	}
	g := signView(key, view{K: "rdelete", L: "7", X: later})
	if r := serveReviewManage(manageReq(testManageTok, url.Values{"go": {g}})); countStmts(h, "DELETE") != 0 || r.Status != 200 {
		t.Fatalf("a GET with go deleted: status %d", r.Status)
	}
	r := serveReviewManagePost(managePost(testManageTok, url.Values{"go": {g}}))
	if r.Status != 200 || !strings.Contains(r.Body, "Your review was deleted.") {
		t.Fatalf("status %d body %q", r.Status, r.Body)
	}
	if countStmts(h, "DELETE FROM lst_reviews") != 1 || countStmts(h, "UPDATE lst_entries") != 1 {
		t.Errorf("deletes %d, rating syncs %d", countStmts(h, "DELETE FROM lst_reviews"), countStmts(h, "UPDATE lst_entries"))
	}
}

func TestReviewManageRemovedOrUnknownIs410(t *testing.T) {
	reviewHost(t)
	// A query without a row: the fake answers a null cell, so make the host say no rows.
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBQuery {
			return jsonInto(`{"rows":[]}`, out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	if r := serveReviewManage(manageReq(testManageTok, nil)); r.Status != 410 {
		t.Errorf("status %d", r.Status)
	}
	if r := serveReviewManage(manageReq("nope", nil)); r.Status != 410 {
		t.Errorf("malformed: status %d", r.Status)
	}
}

func TestDashPathNeedsAPageStillThere(t *testing.T) {
	manageHost(t, "/account")
	_ = kvSet(keyReviewDash, "/gone")
	if p := dashPath(); p != "" {
		t.Errorf("dashPath = %q for a page that is gone", p)
	}
	_ = kvSet(keyReviewDash, "/account")
	if p := dashPath(); p != "/account" {
		t.Errorf("dashPath = %q", p)
	}
}
