package main

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func signedManage(t *testing.T, key []byte, id string, ttl int64) string {
	t.Helper()
	return signView(key, view{K: "rmanage", L: id, X: now().Unix() + ttl})
}

func managePost(token string, v url.Values) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Pattern: "/r/manage/{token}", PathValues: map[string]string{"token": token}, Body: v.Encode(),
		Headers: map[string]string{"origin": "https://shop.example"}}
}

func editForm(action string) url.Values {
	v := goodReview()
	v.Set("action", action)
	v.Set("stars", "2")
	v.Set("text", strings.Repeat("Changed my mind a little. ", 3))
	return v
}

// postHost is a host that knows the dashboard page "/account" and answers the
// review lookups.
func postHost(t *testing.T) *mailHost {
	h := manageHost(t, "/account")
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH d AS"):
			return `{"entity_id":"e1"}`, nil
		case strings.Contains(c.sql, "'email', email"):
			return `{"entity_id":"e1","email":"sam@example.com","month":"2026-11"}`, nil
		}
		return "null", nil
	}
	return h
}

func TestReviewManagePostRefusesRawTokenAndBadViews(t *testing.T) {
	h := postHost(t)
	key, _ := hmacSecret()
	for name, tok := range map[string]string{
		"expired":    signedManage(t, key, "7", -1),
		"other kind": signView(key, view{K: "rdelete", L: "7", X: now().Unix() + 60}),
		"flipped":    signedManage(t, key, "7", 60)[:20] + "x",
	} {
		if r := serveReviewManagePost(managePost(tok, editForm("save"))); r.Status != 403 {
			t.Errorf("%s: status %d", name, r.Status)
		}
	}
	// The raw mail token only deletes, with the signed field of the fallback page.
	if r := serveReviewManagePost(managePost(testManageTok, editForm("save"))); r.Status != 410 {
		t.Errorf("raw mail token: status %d", r.Status)
	}
	if countStmts(h, "UPDATE lst_reviews")+countStmts(h, "DELETE") != 0 {
		t.Error("a refused post wrote")
	}
}

func TestReviewManagePostIsSameSiteOnly(t *testing.T) {
	h := postHost(t)
	key, _ := hmacSecret()
	req := managePost(signedManage(t, key, "7", 60), editForm("save"))
	req.Headers = map[string]string{"origin": "https://evil.example"}
	if r := serveReviewManagePost(req); r.Status != 403 {
		t.Errorf("status %d", r.Status)
	}
	if countStmts(h, "UPDATE lst_reviews") != 0 {
		t.Error("a cross-site post wrote")
	}
}

func TestReviewManagePostSaveValidationErrors(t *testing.T) {
	cases := map[string]func(v url.Values){
		"stars":   func(v url.Values) { v.Set("stars", "9") },
		"short":   func(v url.Values) { v.Set("text", "Short.") },
		"link":    func(v url.Values) { v.Set("text", strings.Repeat("go to www.example.com ", 4)) },
		"name":    func(v url.Values) { v.Set("name", "") },
		"month":   func(v url.Values) { v.Set("month", "1990-01") },
		"missing": func(v url.Values) { v.Del("text") },
	}
	for name, set := range cases {
		h := postHost(t)
		key, _ := hmacSecret()
		v := editForm("save")
		set(v)
		r := serveReviewManagePost(managePost(signedManage(t, key, "7", 60), v))
		_, got := viewOf(t, key, location(t, r))
		if got.K != "msg" || got.M != "review_invalid" {
			t.Errorf("%s: view %+v", name, got)
		}
		if countStmts(h, "UPDATE lst_reviews") != 0 {
			t.Errorf("%s: wrote", name)
		}
	}
}

func TestReviewManagePostSaveUpdatesOneRowAndComesBack(t *testing.T) {
	h := postHost(t)
	h.settings = `{"review_hold":"all"}`
	key, _ := hmacSecret()
	v := editForm("save")
	v.Set("month", "2026-11") // within the window
	r := serveReviewManagePost(managePost(signedManage(t, key, "7", 60), v))
	path, got := viewOf(t, key, location(t, r))
	if path != "/account" || got.K != "msg" || got.M != "review_saved" {
		t.Fatalf("path %q view %+v", path, got)
	}
	var up *call
	for i, c := range h.dbCalls() {
		if strings.HasPrefix(c.sql, "UPDATE lst_reviews") {
			up = &h.dbCalls()[i]
		}
	}
	if up == nil {
		t.Fatal("no update")
	}
	assertGuardWords(t, up.sql)
	if !strings.Contains(up.sql, "edited_at = now()") || !strings.Contains(up.sql, "CASE WHEN status = 'published' AND $6 = 'all' THEN 'held'") {
		t.Errorf("update: %s", up.sql)
	}
	if up.args[5] != "all" || up.args[2] != 2 {
		t.Errorf("args %v", up.args)
	}
	for _, a := range up.args {
		if a == "sam@example.com" {
			t.Error("the address is a parameter of the update: it must come from the row only")
		}
	}
	if countStmts(h, "UPDATE lst_entries") != 1 {
		t.Error("rating not re-derived")
	}
}

func TestReviewManagePostKeepsAnAgedMonthOfTheStoredReview(t *testing.T) {
	h := postHost(t)
	key, _ := hmacSecret()
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "'email', email") {
			return `{"entity_id":"e1","email":"sam@example.com","month":"2023-01"}`, nil
		}
		return "null", nil
	}
	v := editForm("save")
	v.Set("month", "2023-01")
	r := serveReviewManagePost(managePost(signedManage(t, key, "7", 60), v))
	if _, got := viewOf(t, key, location(t, r)); got.M != "review_saved" {
		t.Errorf("view %+v", got)
	}
}

func TestReviewManagePostDelete(t *testing.T) {
	h := postHost(t)
	key, _ := hmacSecret()
	r := serveReviewManagePost(managePost(signedManage(t, key, "7", 60), url.Values{"action": {"delete"}}))
	_, got := viewOf(t, key, location(t, r))
	if got.M != "review_deleted" {
		t.Errorf("view %+v", got)
	}
	if countStmts(h, "DELETE FROM lst_reviews") != 1 || countStmts(h, "UPDATE lst_entries") != 1 {
		t.Error("delete or rating sync missing")
	}
	if r := serveReviewManagePost(managePost(signedManage(t, key, "7", 60), url.Values{"action": {"nope"}})); r.Status != 400 {
		t.Errorf("unknown action: status %d", r.Status)
	}
}

func TestDashboardShowsTheReviewBoxForAManageView(t *testing.T) {
	_, key := dashHost(t, false, "[]", "null", nil)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if a, _ := args.(map[string]any); fn == sdk.FnDBQuery && strings.Contains(a["sql"].(string), "FROM lst_reviews x") {
			return jsonInto(`{"rows":[[{"stars":4,"body":"Lovely visit, quiet rooms.","month":"2026-11","name":"Sam","status":"held","entry":"Cedar Hall"}]]}`, out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	tok := signedManage(t, key, "7", 600)
	out, _ := searchPage(dashCtx(tok, false, dashBlock("")))
	l := dashLst(t, out)
	box, _ := l["review"].(map[string]any)
	if box == nil {
		t.Fatalf("no review box: %v", l)
	}
	html := renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
	for _, want := range []string{
		`action="/p/listings/r/manage/` + tok + `"`, `<fieldset class="lst-dash-stars"><legend>Your rating</legend>`,
		`<input type="radio" name="stars" value="4" checked>`, `<input type="radio" name="stars" value="1">`, `<input type="radio" name="stars" value="5">`,
		`<input type="text" name="text" required minlength="50" maxlength="2000" value="Lovely visit, quiet rooms.">`,
		`<option value="2026-11" selected>Nov 2026</option>`, `name="name"`, `value="Sam"`,
		`name="action" value="save"`, `name="action" value="delete"`, "Status: waiting for a check by a person",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, "<textarea") || strings.Count(html, `type="radio" name="stars"`) != 5 {
		t.Error("star radios or text field wrong")
	}
}

func TestDashboardReviewBoxGoneShowsTheMessage(t *testing.T) {
	_, key := dashHost(t, false, "[]", "null", nil)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if a, _ := args.(map[string]any); fn == sdk.FnDBQuery && strings.Contains(a["sql"].(string), "FROM lst_reviews x") {
			return jsonInto(`{"rows":[]}`, out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	out, _ := searchPage(dashCtx(signedManage(t, key, "7", 600), false, dashBlock("")))
	html := renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
	if !strings.Contains(html, "This review is no longer here.") || strings.Contains(html, `name="stars"`) {
		t.Errorf("html: %s", html)
	}
}

func TestDashboardWordsCoverTheReviewMessages(t *testing.T) {
	for _, k := range []string{"review_saved", "review_deleted", "review_gone", "report_sent", "reply_saved", "reply_invalid", "not_allowed"} {
		if dashText[k] == "" {
			t.Errorf("no word for %s", k)
		}
	}
}
