package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// createBody is a valid create body; tests change one field of the map.
func createBody(over map[string]any) string {
	m := map[string]any{
		"title": "Spring session", "client_name": "Sam Client", "client_email": "sam@example.com",
		"date": "2026-04-01", "sets": []string{"Spring One", "Spring Two"}, "cover_media_id": "m0",
		"access": "password", "password": "correct horse", "downloads": "all", "pin": "1234",
		"pick_limit": 30, "closes_on": "2027-04-01", "message": "Welcome",
	}
	for k, v := range over {
		m[k] = v
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// galleryHost is a fake host with two private folders and a working insert.
func galleryHost(t *testing.T) *fakeHost {
	h := newFakeHost(t)
	h.media = map[string][]map[string]any{"spring one": privateFiles(3), "spring two": privateFiles(2)}
	h.answer = func(c call) (string, error) {
		assertGuardWords(t, c.sql)
		if strings.HasPrefix(c.sql, "WITH g AS") {
			return "5", nil
		}
		return "null", nil
	}
	return h
}

// dbSQL returns the db calls whose statement starts with prefix.
func dbSQL(h *fakeHost, prefix string) []call {
	var out []call
	for _, c := range h.calls {
		if (c.fn == sdk.FnDBQuery || c.fn == sdk.FnDBExec) && strings.HasPrefix(c.sql, prefix) {
			out = append(out, c)
		}
	}
	return out
}

// TestGalleryCreateHappy checks the call order, the 201 body and that no secret goes to the database in clear.
func TestGalleryCreateHappy(t *testing.T) {
	h := galleryHost(t)
	code, body := adminPost(t, "/admin/galleries", nil, asOwner, createBody(nil))
	if code != http.StatusCreated || body["ok"] != true || body["id"] != float64(5) || !strings.HasPrefix(body["path"].(string), "/g/") {
		t.Fatalf("%d %v", code, body)
	}
	var order []string
	for _, c := range h.calls {
		switch {
		case c.fn == sdk.FnMediaList, strings.HasPrefix(c.fn, "entities."):
			order = append(order, c.fn)
		case strings.HasPrefix(c.sql, "WITH g AS"):
			order = append(order, "insert")
		case strings.HasPrefix(c.sql, "INSERT INTO cg_files"):
			order = append(order, "files")
		case strings.HasPrefix(c.sql, "UPDATE cg_galleries SET entry_id"):
			order = append(order, "link")
		case strings.HasPrefix(c.sql, "UPDATE cg_galleries SET entry_url"):
			order = append(order, "url")
		}
	}
	want := "media.list media.list insert files files entities.create link entities.update url"
	if strings.Join(order, " ") != want {
		t.Fatalf("order %v", order)
	}
	ins := dbSQL(h, "WITH g AS")[0]
	flat, _ := json.Marshal(ins.args)
	if strings.Contains(string(flat), "correct horse") || strings.Contains(string(flat), `"1234"`) {
		t.Errorf("clear secret in %s", flat)
	}
	if !strings.HasPrefix(ins.args[6].(string), "$argon2id$") || !strings.HasPrefix(ins.args[8].(string), "$argon2id$") {
		t.Errorf("hashes: %v %v", ins.args[6], ins.args[8])
	}
	sets := ins.args[13].(string)
	if !strings.Contains(sets, `"set_key":"spring-one"`) || !strings.Contains(sets, `"folder_key":"spring two"`) {
		t.Errorf("sets %s", sets)
	}
	create, _ := json.Marshal(h.fnCalls(sdk.FnEntitiesCreate)[0].raw)
	for _, s := range []string{"Spring session", "Sam Client", "sam@example.com", "Welcome"} {
		if strings.Contains(string(create), s) {
			t.Errorf("entities.create holds %q", s)
		}
	}
}

// TestGalleryCreateEditor checks an editor can create.
func TestGalleryCreateEditor(t *testing.T) {
	galleryHost(t)
	if code, _ := adminPost(t, "/admin/galleries", nil, asEditor, createBody(nil)); code != http.StatusCreated {
		t.Fatalf("%d", code)
	}
}

// TestGalleryCreateURLPattern checks a wrong path leaves nothing behind.
func TestGalleryCreateURLPattern(t *testing.T) {
	h := galleryHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		slug, _ := a["slug"].(string)
		return `{"id":"e-1","slug":"` + slug + `","path":"/` + slug + `","status":"draft"}`, nil
	}
	code, body := adminPost(t, "/admin/galleries", nil, asOwner, createBody(nil))
	if code != 422 || body["error"] != urlPatternMsg {
		t.Fatalf("%d %v", code, body)
	}
	if len(h.fnCalls(sdk.FnEntitiesDelete)) != 1 || len(dbSQL(h, "DELETE FROM cg_galleries")) != 1 || len(h.fnCalls(sdk.FnEntitiesUpdate)) != 0 {
		t.Errorf("calls: %+v", h.calls)
	}
}

// TestGalleryCreateSlugTaken checks a taken slug retries once with a new code.
func TestGalleryCreateSlugTaken(t *testing.T) {
	h := galleryHost(t)
	first := true
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesCreate && first {
			first = false
			return `{"id":"e-1","slug":"taken-2","path":"/g/taken-2","status":"draft"}`, nil
		}
		return h.defaultEntities(fn, a)
	}
	code, _ := adminPost(t, "/admin/galleries", nil, asOwner, createBody(nil))
	if code != http.StatusCreated || len(dbSQL(h, "WITH g AS")) != 2 || len(dbSQL(h, "DELETE FROM cg_galleries")) != 1 {
		t.Fatalf("%d, %d inserts", code, len(dbSQL(h, "WITH g AS")))
	}
	a, b := dbSQL(h, "WITH g AS")[0].args[0], dbSQL(h, "WITH g AS")[1].args[0]
	if a == b {
		t.Error("same code twice")
	}
}

// TestGalleryCreateRateLimited checks the 429 message and the cleanup.
func TestGalleryCreateRateLimited(t *testing.T) {
	h := galleryHost(t)
	h.entities = func(string, map[string]any) (string, error) { return "", &sdk.HostError{Code: sdk.ErrRateLimited} }
	code, body := adminPost(t, "/admin/galleries", nil, asOwner, createBody(nil))
	if code != 429 || !strings.HasPrefix(body["error"].(string), "Too many galleries") || len(dbSQL(h, "DELETE FROM cg_galleries")) != 1 {
		t.Fatalf("%d %v", code, body)
	}
}

// TestGalleryCreateFolderRefusals checks a public folder and a folder of another gallery.
func TestGalleryCreateFolderRefusals(t *testing.T) {
	h := galleryHost(t)
	h.media["spring two"] = []map[string]any{{"id": "p", "filename": "p.jpg", "public_url": "/m/p.jpg"}}
	code, body := adminPost(t, "/admin/galleries", nil, asOwner, createBody(nil))
	if code != 422 || !strings.Contains(body["error"].(string), "is public") || len(dbSQL(h, "WITH g AS")) != 0 || len(h.fnCalls(sdk.FnEntitiesCreate)) != 0 {
		t.Fatalf("%d %v", code, body)
	}

	h2 := galleryHost(t)
	h2.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "s.folder_key = $1") {
			return `{"id":9,"title":"Older"}`, nil
		}
		return "null", nil
	}
	code, body = adminPost(t, "/admin/galleries", nil, asOwner, createBody(nil))
	if code != 422 || !strings.Contains(body["error"].(string), `already in "Older"`) || len(h2.fnCalls(sdk.FnEntitiesCreate)) != 0 {
		t.Fatalf("%d %v", code, body)
	}
}

// TestGalleryCreateInvalid checks bad input is refused before any host call.
func TestGalleryCreateInvalid(t *testing.T) {
	cases := map[string]map[string]any{
		"title":    {"title": "  "},
		"email":    {"client_email": "a@@b"},
		"pin":      {"pin": "12a4"},
		"pin-none": {"downloads": "none"},
		"mode":     {"downloads": "bogus", "pin": ""},
		"password": {"password": "short"},
		"nopass":   {"password": ""},
		"access":   {"access": "open"},
		"date":     {"date": "04/01/2026"},
		"closes":   {"closes_on": "2026-01-01"},
		"limit":    {"pick_limit": 10001},
		"message":  {"message": "bad\x07"},
		"dupe":     {"sets": []string{"A", "/a"}},
		"nosets":   {"sets": []string{}},
	}
	for name, over := range cases {
		h := newFakeHost(t)
		code, body := adminPost(t, "/admin/galleries", nil, asOwner, createBody(over))
		if code != 400 || body["ok"] != false {
			t.Errorf("%s: %d %v", name, code, body)
		}
		h.noCalls()
	}
	h := newFakeHost(t)
	if code, _ := adminPost(t, "/admin/galleries", nil, asOwner, `{"title":"x","extra":1}`); code != 400 {
		t.Errorf("unknown key: %d", code)
	}
	code, body := adminPost(t, "/admin/galleries", nil, asOwner, createBody(map[string]any{"sets": []string{"a/b"}}))
	if code != 422 || body["ok"] != false {
		t.Errorf("bad folder: %d %v", code, body)
	}
	h.noCalls()
}

// TestGalleryCreateNilUser checks a request without a user is refused with no host call.
func TestGalleryCreateNilUser(t *testing.T) {
	h := newFakeHost(t)
	if code, _ := adminPost(t, "/admin/galleries", nil, nil, createBody(nil)); code != http.StatusForbidden {
		t.Fatalf("%d", code)
	}
	h.noCalls()
}

// TestValidateKeepsBlankSecretsOnUpdate checks validate(false) accepts a blank password.
func TestValidateKeepsBlankSecretsOnUpdate(t *testing.T) {
	in := galleryInput{Title: "T", Sets: []string{"A"}, Access: "password", Downloads: "all"}
	if msg := in.validate(false); msg != "" {
		t.Errorf("update: %q", msg)
	}
	if msg := in.validate(true); msg == "" {
		t.Error("create without password accepted")
	}
}

// TestGalleryCreatePublishFailureKeepsLinkedRow checks the entry is linked before
// it is published, and that a publish failure whose cleanup also fails keeps the
// linked row, so gallery delete can still find the entry.
func TestGalleryCreatePublishFailureKeepsLinkedRow(t *testing.T) {
	h := galleryHost(t)
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesUpdate || fn == sdk.FnEntitiesDelete {
			return "", &sdk.HostError{Code: sdk.ErrRateLimited}
		}
		return h.defaultEntities(fn, a)
	}
	code, _ := adminPost(t, "/admin/galleries", nil, asOwner, createBody(nil))
	if code != http.StatusServiceUnavailable {
		t.Fatalf("%d", code)
	}
	if len(dbSQL(h, "UPDATE cg_galleries")) != 1 {
		t.Error("entry not linked before publish")
	}
	if len(dbSQL(h, "DELETE FROM cg_galleries")) != 0 {
		t.Error("row deleted although the entry is still there")
	}
}

// TestGalleryPinRequiredByDefault checks that with default_pin_full on, a gallery
// with downloads on and no PIN is refused on create and on update without a stored
// PIN, with no write; downloads off, a typed PIN, a stored PIN or the setting off pass.
func TestGalleryPinRequiredByDefault(t *testing.T) {
	h := galleryHost(t)
	code, body := adminPost(t, "/admin/galleries", nil, asOwner, createBody(map[string]any{"pin": ""}))
	if code != http.StatusBadRequest || body["error"] != pinRequiredMsg {
		t.Fatalf("create: %d %v", code, body)
	}
	if len(h.calls) != 0 {
		t.Errorf("host calls before the refusal: %+v", h.calls)
	}
	if code, _ := adminPost(t, "/admin/galleries", nil, asOwner, createBody(map[string]any{"pin": "", "downloads": "none"})); code != http.StatusCreated {
		t.Errorf("downloads none: %d", code)
	}
	if code, body := adminPost(t, "/admin/galleries", nil, asOwner, createBody(map[string]any{"pin": "", "downloads": "favourites"})); code != http.StatusBadRequest || body["error"] != pinRequiredMsg {
		t.Errorf("favourites without PIN: %d %v", code, body)
	}
	if code, _ := adminPost(t, "/admin/galleries", nil, asOwner, createBody(map[string]any{"downloads": "favourites"})); code != http.StatusCreated {
		t.Errorf("favourites with PIN: %d", code)
	}
	if code, _ := adminPost(t, "/admin/galleries", nil, asOwner, createBody(nil)); code != http.StatusCreated {
		t.Errorf("with PIN: %d", code)
	}
	h.settings = `{"default_pin_full":false}`
	if code, _ := adminPost(t, "/admin/galleries", nil, asOwner, createBody(map[string]any{"pin": ""})); code != http.StatusCreated {
		t.Errorf("setting off: %d", code)
	}
}

// TestGalleryUpdatePinRequiredByDefault checks update needs a PIN only when none is stored.
func TestGalleryUpdatePinRequiredByDefault(t *testing.T) {
	h := editHost(t)
	if code, _ := postUpdate(t, "7", asOwner, updateBody(nil)); code != http.StatusOK {
		t.Errorf("stored PIN: %d", code)
	}
	base := h.answer
	h.answer = func(c call) (string, error) {
		cell, err := base(c)
		return strings.Replace(cell, `"has_pin":true`, `"has_pin":false`, 1), err
	}
	code, body := postUpdate(t, "7", asOwner, updateBody(nil))
	if code != http.StatusBadRequest || body["error"] != pinRequiredMsg {
		t.Fatalf("no stored PIN: %d %v", code, body)
	}
	if code, _ := postUpdate(t, "7", asOwner, updateBody(map[string]any{"pin": "4321"})); code != http.StatusOK {
		t.Errorf("new PIN: %d", code)
	}
}
