package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// idRequest builds a request for a route with an id.
func idRequest(method, pattern, id string, user *sdk.HTTPUser) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: method, Path: pattern, Pattern: pattern, PathValues: map[string]string{"id": id}, User: user}
}

// TestGalleryList checks the reply shape, the defaults and the status SQL.
func TestGalleryList(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"default_access":"email","default_pick_limit":12}`
	h.answer = func(c call) (string, error) {
		assertGuardWords(t, c.sql)
		return `[{"id":2,"title":"B","files":5,"sets":2,"status":"closed","closes_on":"2020-01-01","picks_in":1,"downloads":0},
		  {"id":1,"title":"A","files":0,"sets":1,"status":"setting_up","closes_on":null,"picks_in":0,"downloads":0}]`, nil
	}
	code, body := adminGet(t, "/admin/galleries", asEditor, nil)
	list, _ := body["galleries"].([]any)
	def, _ := body["defaults"].(map[string]any)
	if code != 200 || body["role"] != "editor" || len(list) != 2 || def["access"] != "email" || def["pick_limit"] != float64(12) || def["pin_full"] != true {
		t.Fatalf("%d %v", code, body)
	}
	sql := dbSQL(h, "SELECT COALESCE(jsonb_agg")[0].sql
	for _, want := range []string{"q.closed_at IS NOT NULL", "q.closes_on < $1::date", "q.entry_id IS NULL", "'setting_up'", "d.bundle", "LIMIT 500", "ORDER BY q.created_at DESC"} {
		if !strings.Contains(sql, want) {
			t.Errorf("list SQL lacks %q", want)
		}
	}
	if args := dbSQL(h, "SELECT COALESCE(jsonb_agg")[0].args; args[0] != today() {
		t.Errorf("today arg %v", args)
	}
}

// TestGalleryDeleteOrder checks the entry goes first, then the row; not_found is fine.
func TestGalleryDeleteOrder(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"code":"abc1234567","entry_id":"e-4","password_version":1}`, nil
	}
	h.entities = func(string, map[string]any) (string, error) { return "", &sdk.HostError{Code: sdk.ErrNotFound} }
	code, body := adminRequest(t, idRequest(http.MethodPost, "/admin/galleries/{id}/delete", "3", asEditor))
	if code != 200 || body["ok"] != true {
		t.Fatalf("%d %v", code, body)
	}
	var order []string
	for _, c := range h.calls {
		if c.fn == sdk.FnEntitiesDelete {
			order = append(order, "entry:"+c.raw["id"].(string))
		} else if strings.HasPrefix(c.sql, "DELETE FROM cg_galleries") {
			order = append(order, "row")
		}
	}
	if strings.Join(order, ",") != "entry:e-4,row" {
		t.Errorf("order %v", order)
	}
}

// TestGalleryDeleteEntryFails checks a host failure keeps the gallery.
func TestGalleryDeleteEntryFails(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"code":"abc1234567","entry_id":"e-4","password_version":1}`, nil
	}
	h.entities = func(string, map[string]any) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	code, _ := adminRequest(t, idRequest(http.MethodPost, "/admin/galleries/{id}/delete", "3", asOwner))
	if code != 503 || len(dbSQL(h, "DELETE FROM cg_galleries")) != 0 {
		t.Fatalf("%d", code)
	}
}

// TestGalleryDeleteUnknown checks an unknown gallery is 404.
func TestGalleryDeleteUnknown(t *testing.T) {
	newFakeHost(t)
	if code, _ := adminRequest(t, idRequest(http.MethodPost, "/admin/galleries/{id}/delete", "3", asOwner)); code != 404 {
		t.Fatalf("%d", code)
	}
}

// TestGalleryPreview checks the session row and that the raw token is only in the body.
func TestGalleryPreview(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT") {
			return `{"code":"abc1234567","entry_id":"e-4","password_version":3}`, nil
		}
		return "null", nil
	}
	code, body := adminRequest(t, idRequest(http.MethodGet, "/admin/galleries/{id}/preview", "3", asOwner))
	token, _ := body["token"].(string)
	if code != 200 || len(token) != 64 || body["path"] != "/g/abc1234567" || body["ready"] != false {
		t.Fatalf("%d %v", code, body)
	}
	ins := dbSQL(h, "INSERT INTO cg_sessions")
	if len(ins) != 1 || !strings.Contains(ins[0].sql, "NULL, true") || strings.Contains(ins[0].sql, "cg_visitors") {
		t.Fatalf("insert: %+v", ins)
	}
	sum := sha256.Sum256([]byte(token))
	flat, _ := json.Marshal(ins[0].args)
	if ins[0].args[0] != hex.EncodeToString(sum[:]) || strings.Contains(string(flat), token) || ins[0].args[2] != float64(3) {
		t.Errorf("args %v", ins[0].args)
	}
}

// TestGalleryPreviewNeedsEntry checks a gallery still being set up has no preview.
func TestGalleryPreviewNeedsEntry(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"code":"abc1234567","entry_id":null,"password_version":1}`, nil }
	if code, _ := adminRequest(t, idRequest(http.MethodGet, "/admin/galleries/{id}/preview", "3", asOwner)); code != 404 {
		t.Fatalf("%d", code)
	}
	if len(dbSQL(h, "INSERT")) != 0 {
		t.Error("session stored")
	}
}

// TestAdminRoutesRefuseAnonymous checks every admin route refuses a request without a user before any host call, and lets owner and editor in.
func TestAdminRoutesRefuseAnonymous(t *testing.T) {
	routes := []struct{ method, pattern string }{
		{"GET", "/admin/galleries"}, {"POST", "/admin/galleries"},
		{"GET", "/admin/galleries/{id}"}, {"POST", "/admin/galleries/{id}"},
		{"POST", "/admin/galleries/{id}/delete"}, {"GET", "/admin/folders"},
		{"GET", "/admin/galleries/{id}/preview"},
	}
	for _, rt := range routes {
		for _, user := range []*sdk.HTTPUser{nil, asEditor, asOwner} {
			h := newFakeHost(t)
			req := sdk.HTTPRequest{Method: rt.method, Path: rt.pattern, Pattern: rt.pattern, PathValues: map[string]string{"id": "1"}, User: user, Body: "{}"}
			res, err := serve(req)
			if err != nil {
				t.Fatal(err)
			}
			if user == nil {
				if res.Status != http.StatusForbidden {
					t.Errorf("%s %s: anonymous status %d", rt.method, rt.pattern, res.Status)
				}
				h.noCalls()
			} else if res.Status == http.StatusForbidden || res.Status == http.StatusNotFound && res.Headers["Content-Type"] != "application/json; charset=utf-8" {
				t.Errorf("%s %s: %s got %d", rt.method, rt.pattern, user.Role, res.Status)
			}
		}
	}
}

// TestGalleryDeleteEntryRefused checks a gallery whose entry core will never delete
// (archived or scheduled, or no longer the plugin's) can still be deleted.
func TestGalleryDeleteEntryRefused(t *testing.T) {
	for _, hostErr := range []string{sdk.ErrNotOwned, sdk.ErrInvalidArgument} {
		h := newFakeHost(t)
		h.answer = func(c call) (string, error) {
			return `{"code":"abc1234567","entry_id":"e-4","password_version":1}`, nil
		}
		h.entities = func(string, map[string]any) (string, error) { return "", &sdk.HostError{Code: hostErr} }
		code, body := adminRequest(t, idRequest(http.MethodPost, "/admin/galleries/{id}/delete", "3", asOwner))
		if code != 200 || body["ok"] != true || len(dbSQL(h, "DELETE FROM cg_galleries")) != 1 {
			t.Errorf("%s: %d %v", hostErr, code, body)
		}
	}
}
