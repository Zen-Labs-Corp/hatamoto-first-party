package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestAdminReviewsOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"rows":[],"total":0}`, nil }
	for _, p := range []string{"/admin/reviews"} {
		if code, _ := enqGet(t, p, editor, nil); code != http.StatusForbidden {
			t.Errorf("editor GET %s = %d, want 403", p, code)
		}
		if code, _ := enqGet(t, p, nil, nil); code != http.StatusForbidden {
			t.Errorf("no user GET %s = %d, want 403", p, code)
		}
	}
	for _, action := range []string{"publish", "remove"} {
		pv := map[string]string{"id": "4", "action": action}
		if code, _ := enqPost(t, "/admin/reviews/{id}/{action}", pv, editor, `{"reasons":"not a real visit"}`); code != http.StatusForbidden {
			t.Errorf("editor %s = %d, want 403", action, code)
		}
		if code, _ := enqPost(t, "/admin/reviews/{id}/{action}", pv, nil, `{"reasons":"not a real visit"}`); code != http.StatusForbidden {
			t.Errorf("no user %s = %d, want 403", action, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("a refused request reached the database: %d calls", len(h.dbCalls()))
	}
	if code, _ := enqGet(t, "/admin/reviews", owner, map[string][]string{"status": {"published"}}); code != http.StatusBadRequest {
		t.Errorf("status published = %d, want 400", code)
	}
	if code, _ := enqGet(t, "/admin/reviews", owner, map[string][]string{"page": {"0"}}); code != http.StatusBadRequest {
		t.Errorf("page 0 = %d, want 400", code)
	}
	for _, q := range []string{reviewsAdminSQL, publishReviewSQL, removeReviewSQL} {
		assertGuardWords(t, q)
	}
}

func TestAdminReviewsListMasksEmail(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"rows":[{"id":4,"entry":"Cedar Hall","stars":3,"body":"<b>ok</b>","email":"sam@example.com","name":"Sam"}],"total":1}`, nil
	}
	code, body := enqGet(t, "/admin/reviews", owner, nil)
	if code != http.StatusOK {
		t.Fatalf("list = %d", code)
	}
	if strings.Contains(jsonText(body), "sam@example.com") {
		t.Errorf("list leaks the address: %v", body)
	}
	row, _ := body["rows"].([]any)[0].(map[string]any)
	if row["email"] != "s***@example.com" || row["body"] != "<b>ok</b>" {
		t.Errorf("row = %v", row)
	}
	if body["per_page"] != float64(20) {
		t.Errorf("per_page = %v, want 20", body["per_page"])
	}
}

func TestAdminReviewActionBadInputIs404And400(t *testing.T) {
	h := newFakeHost(t)
	for _, id := range []string{"0", "abc", "1; drop", "-1"} {
		if code, _ := enqPost(t, "/admin/reviews/{id}/{action}", map[string]string{"id": id, "action": "publish"}, owner, ""); code != http.StatusNotFound {
			t.Errorf("id %q = %d, want 404", id, code)
		}
	}
	if code, _ := enqPost(t, "/admin/reviews/{id}/{action}", map[string]string{"id": "4", "action": "hide"}, owner, ""); code != http.StatusNotFound {
		t.Errorf("action hide = %d, want 404", code)
	}
	pv := map[string]string{"id": "4", "action": "remove"}
	for name, body := range map[string]string{
		"missing": `{}`, "short": `{"reasons":"too short"}`, "long": `{"reasons":"` + strings.Repeat("x", 2001) + `"}`,
		"unknown key": `{"reasons":"a perfectly good reason","x":1}`, "empty body": "",
	} {
		if code, _ := enqPost(t, "/admin/reviews/{id}/{action}", pv, owner, body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("a refused request reached the database: %d calls", len(h.dbCalls()))
	}
}
