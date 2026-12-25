package main

import (
	"strings"
	"testing"
)

func TestAdminDirectoryList(t *testing.T) {
	h, _ := site(t)
	var view any
	h.db[sqlAdminDirectory] = func(a []any) (string, int64, error) {
		view = a[0]
		return `{"waiting":1,"rows":[{"member_id":7,"name":"Oak Co","state":"pending"}]}`, 0, nil
	}
	code, body := adminGet(t, "/admin/members", asEditor, map[string][]string{"view": {"directory"}})
	if code != 200 || view != "waiting" || body["waiting"] != float64(1) || len(body["rows"].([]any)) != 1 {
		t.Fatalf("%d %v %v", code, view, body)
	}
	if code, _ := adminGet(t, "/admin/members", asEditor, map[string][]string{"view": {"directory"}, "state": {"nope"}}); code != 400 {
		t.Errorf("bad state: %d", code)
	}
}

func TestAdminDirectoryApprove(t *testing.T) {
	h, _ := site(t)
	h.db[sqlAdminListing] = func([]any) (string, int64, error) {
		return `{"name":"Oak Co","state":"pending","email":"oak@example.com"}`, 0, nil
	}
	h.db[sqlSlugTaken] = func([]any) (string, int64, error) { return "false", 0, nil }
	var approved []any
	h.db[sqlListingApprove] = func(a []any) (string, int64, error) { approved = a; return "", 1, nil }
	h.db[sqlListingOwn] = func([]any) (string, int64, error) {
		return `{"name":"Oak Co","state":"listed","slug":"oak-co"}`, 0, nil
	}
	code, body := adminPost(t, "/admin/members", nil, asEditor, `{"action":"approve","member_id":7}`)
	if code != 200 || body["ok"] != true || len(approved) != 3 || approved[1] != "oak-co" {
		t.Fatalf("%d %v %v", code, body, approved)
	}
	if len(h.mails) != 1 || !strings.Contains(mustJSON(h.mails[0]), "https://site.example.com/directory?member=oak-co") {
		t.Fatalf("mail %v", h.mails)
	}
	// A mail failure keeps the approval.
	h.mailErr = func(map[string]any) error { return errNoBase }
	if code, _ := adminPost(t, "/admin/members", nil, asEditor, `{"action":"approve","member_id":7}`); code != 200 {
		t.Errorf("mail failure: %d", code)
	}
}

func TestAdminDirectoryRefusals(t *testing.T) {
	h, _ := site(t)
	h.db[sqlAdminListing] = func([]any) (string, int64, error) {
		return `{"name":"Oak","state":"listed","email":"o@example.com"}`, 0, nil
	}
	for name, body := range map[string]string{
		"unknown key": `{"action":"hide","member_id":7,"extra":1}`,
		"bad action":  `{"action":"explode","member_id":7}`,
		"no member":   `{"action":"hide"}`,
		"bad year":    `{"action":"since","member_id":7,"year":12}`,
		"bad slug":    `{"action":"slug","member_id":7,"slug":"Not Ok"}`,
	} {
		if code, _ := adminPost(t, "/admin/members", nil, asEditor, body); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
	if code, _ := adminPost(t, "/admin/members", nil, asViewer, `{"action":"hide","member_id":7}`); code != 403 {
		t.Errorf("viewer: %d", code)
	}
	// Approving a listing that is not waiting changes nothing.
	if code, _ := adminPost(t, "/admin/members", nil, asEditor, `{"action":"approve","member_id":7}`); code != 409 {
		t.Errorf("approve listed: %d", code)
	}
}

func TestAdminDirectoryFieldsOwnerOnly(t *testing.T) {
	h, _ := site(t)
	h.settings = `{"directory_fields":[{"key":"Bad Key","kind":"text"},{"key":"site","kind":"url"}]}`
	q := map[string][]string{"view": {"directory_fields"}}
	if code, _ := adminGet(t, "/admin/members", asEditor, q); code != 403 {
		t.Fatalf("editor: %d", code)
	}
	code, body := adminGet(t, "/admin/members", asOwner, q)
	if code != 200 || len(body["fields"].([]any)) != 1 || len(body["problems"].([]any)) != 1 || len(body["suggested"].([]any)) == 0 {
		t.Fatalf("%d %v", code, body)
	}
}
