package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const storedGallery = `{"id":7,"code":"abc1234567","title":"Spring session","client_name":"Sam Client","client_email":"sam@example.com",
"date":"2026-04-01","cover_media_id":"m0","access":"password","downloads":"all","pick_limit":30,"closes_on":"2027-04-01",
"message":"Welcome","has_password":true,"has_pin":true,"status":"open",
"sets":[{"folder":"Spring One","label":"Spring One","set_key":"spring-one","position":1,"file_count":3}]}`

// editHost is a fake host with a stored gallery 7 that owns the folder "Spring One".
func editHost(t *testing.T) *fakeHost {
	h := newFakeHost(t)
	h.media = map[string][]map[string]any{"spring one": privateFiles(3), "spring two": privateFiles(2)}
	h.answer = func(c call) (string, error) {
		assertGuardWords(t, c.sql)
		switch {
		case strings.Contains(c.sql, "FROM cg_galleries g WHERE g.id = $1"):
			if c.args[0] == float64(7) {
				return storedGallery, nil
			}
			return "null", nil
		case strings.Contains(c.sql, "s.folder_key = $1"):
			switch c.args[0] {
			case "spring one":
				return `{"id":7,"title":"Spring session"}`, nil
			case "spring two":
				return `{"id":8,"title":"Other gallery"}`, nil
			}
		}
		return "null", nil
	}
	return h
}

// updateBody is a valid update body for gallery 7.
func updateBody(over map[string]any) string {
	m := map[string]any{}
	var base map[string]any
	_ = json.Unmarshal([]byte(createBody(nil)), &base)
	for k, v := range base {
		m[k] = v
	}
	m["sets"], m["password"], m["pin"] = []string{"Spring One"}, "", ""
	for k, v := range over {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// postUpdate posts an update for id.
func postUpdate(t *testing.T, id string, user *sdk.HTTPUser, body string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/galleries/{id}", map[string]string{"id": id}, user, body)
}

// TestGalleryRead checks the editor fields and that no hash is in the body.
func TestGalleryRead(t *testing.T) {
	editHost(t)
	code, body := adminRequest(t, sdk.HTTPRequest{Method: http.MethodGet, Pattern: "/admin/galleries/{id}", PathValues: map[string]string{"id": "7"}, User: asEditor})
	if code != 200 || body["has_password"] != true || body["path"] != "/g/abc1234567" || body["ok"] != true {
		t.Fatalf("%d %v", code, body)
	}
	b, _ := json.Marshal(body)
	if strings.Contains(string(b), "argon2id") || strings.Contains(string(b), "password_hash") {
		t.Errorf("hash in %s", b)
	}
	if code, _ := adminRequest(t, sdk.HTTPRequest{Method: http.MethodGet, Pattern: "/admin/galleries/{id}", PathValues: map[string]string{"id": "99"}, User: asOwner}); code != 404 {
		t.Errorf("unknown id: %d", code)
	}
}

// TestGalleryUpdateKeepsBlankSecrets checks a blank password and PIN send no hash.
func TestGalleryUpdateKeepsBlankSecrets(t *testing.T) {
	h := editHost(t)
	if code, body := postUpdate(t, "7", asOwner, updateBody(nil)); code != 200 {
		t.Fatalf("%d %v", code, body)
	}
	up := dbSQL(h, "WITH u AS")
	if len(up) != 1 || up[0].args[6] != nil || up[0].args[8] != nil {
		t.Fatalf("update args: %+v", up)
	}
	del := dbSQL(h, "DELETE FROM cg_sets")
	if len(del) != 1 || len(h.fnCalls(sdk.FnEntitiesUpdate))+len(h.fnCalls(sdk.FnEntitiesCreate))+len(h.fnCalls(sdk.FnEntitiesDelete)) != 0 {
		t.Errorf("calls: %+v", h.calls)
	}
}

// TestGalleryUpdateNewPassword checks a new password is hashed once.
func TestGalleryUpdateNewPassword(t *testing.T) {
	h := editHost(t)
	if code, body := postUpdate(t, "7", asEditor, updateBody(map[string]any{"password": "a new secret"})); code != 200 {
		t.Fatalf("%d %v", code, body)
	}
	up := dbSQL(h, "WITH u AS")[0]
	if s, _ := up.args[6].(string); !strings.HasPrefix(s, "$argon2id$") || up.args[8] != nil {
		t.Errorf("args %v", up.args)
	}
	flat, _ := json.Marshal(up.args)
	if strings.Contains(string(flat), "a new secret") {
		t.Error("clear password in args")
	}
}

// TestGalleryUpdateLinkDoor checks door link sends no hash and the statement clears it.
func TestGalleryUpdateLinkDoor(t *testing.T) {
	h := editHost(t)
	if code, _ := postUpdate(t, "7", asOwner, updateBody(map[string]any{"access": "link", "password": "ignored pass"})); code != 200 {
		t.Fatal(code)
	}
	up := dbSQL(h, "WITH u AS")[0]
	if up.args[5] != "link" || up.args[6] != nil || !strings.Contains(up.sql, "IN ('link', 'email') THEN NULL") {
		t.Errorf("%v", up.args)
	}
}

// TestGalleryUpdateFolders checks a gallery may keep its own folder and may not take another gallery's.
func TestGalleryUpdateFolders(t *testing.T) {
	editHost(t)
	code, body := postUpdate(t, "7", asOwner, updateBody(map[string]any{"sets": []string{"/spring one"}}))
	if code != 200 {
		t.Fatalf("own folder: %d %v", code, body)
	}
	code, body = postUpdate(t, "7", asOwner, updateBody(map[string]any{"sets": []string{"Spring One", "Spring Two"}}))
	if code != 422 || !strings.Contains(body["error"].(string), `already in "Other gallery"`) {
		t.Fatalf("other folder: %d %v", code, body)
	}
}

// TestGalleryUpdateRestoresSets checks the old sets come back when the update fails.
func TestGalleryUpdateRestoresSets(t *testing.T) {
	h := editHost(t)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH u AS") {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return inner(c)
	}
	code, _ := postUpdate(t, "7", asOwner, updateBody(nil))
	if code != 503 || len(dbSQL(h, "INSERT INTO cg_sets")) != 1 {
		t.Fatalf("%d, restores %d", code, len(dbSQL(h, "INSERT INTO cg_sets")))
	}
}

// TestGalleryUpdateRefusals checks unknown id, bad id and nil user.
func TestGalleryUpdateRefusals(t *testing.T) {
	h := editHost(t)
	if code, _ := postUpdate(t, "99", asOwner, updateBody(nil)); code != 404 {
		t.Errorf("unknown id: %d", code)
	}
	h.calls = nil
	if code, _ := postUpdate(t, "abc", asOwner, updateBody(nil)); code != 404 {
		t.Errorf("bad id: %d", code)
	}
	h.noCalls()
	if code, _ := postUpdate(t, "7", nil, updateBody(nil)); code != 403 {
		t.Errorf("nil user: %d", code)
	}
	h.noCalls()
}

// TestGalleryUpdateRefreshesRelativeEntryURL checks a save re-derives an entry address that is not absolute.
func TestGalleryUpdateRefreshesRelativeEntryURL(t *testing.T) {
	h := editHost(t)
	base := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlGalleryEntryRef {
			return `{"entry_id":"e1","entry_url":null}`, nil
		}
		return base(c)
	}
	if code, body := postUpdate(t, "7", asOwner, updateBody(nil)); code != 200 {
		t.Fatalf("%d %v", code, body)
	}
	if len(h.fnCalls(sdk.FnEntitiesUpdate)) != 1 || len(dbSQL(h, "UPDATE cg_galleries SET entry_url")) != 1 {
		t.Errorf("calls: %+v", h.calls)
	}
}
