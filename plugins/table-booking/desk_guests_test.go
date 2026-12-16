package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func guestHost(t *testing.T, doc string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Lisbon"}`
	h.answer = func(c call) (string, error) { return doc, nil }
	return h
}

func TestGuestSearchRules(t *testing.T) {
	h := guestHost(t, `[{"id":1,"name":"Anna","email":"anna@example.com","visits":3}]`)
	for _, q := range []string{"a", strings.Repeat("x", 81)} {
		if code, _ := adminGet(t, "/admin/guests", asEditor, map[string][]string{"q": {q}}); code != http.StatusBadRequest {
			t.Errorf("q %.5q got %d", q, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for refused queries", len(h.calls))
	}
	code, body := adminGet(t, "/admin/guests", asEditor, map[string][]string{"q": {"50%_a\\"}})
	if code != http.StatusOK || len(body["guests"].([]any)) != 1 {
		t.Fatalf("%d %v", code, body)
	}
	if got := h.calls[0].args[0]; got != `50\%\_a\\` {
		t.Errorf("escaped %q", got)
	}
	if code, _ := adminGet(t, "/admin/guests", &sdk.HTTPUser{ID: "v", Role: "viewer"}, nil); code != http.StatusForbidden {
		t.Errorf("viewer got %d", code)
	}
	if code, _ := adminGet(t, "/admin/guests", asEditor, nil); code != http.StatusOK {
		t.Errorf("empty q got %d", code)
	}
}

func guestDetail(t *testing.T, id string) (int, map[string]any) {
	t.Helper()
	return adminRequest(t, sdk.HTTPRequest{Method: http.MethodGet, Path: "/admin/guests/" + id, Pattern: "/admin/guests/{id}",
		PathValues: map[string]string{"id": id}, User: asEditor})
}

func TestGuestDetailOpensNote(t *testing.T) {
	h := guestHost(t, `{"guest":{"id":9,"email":"a@example.com","note_sealed":"S(guest:9):likes the corner"},"bookings":[]}`)
	code, body := guestDetail(t, "9")
	g, _ := body["guest"].(map[string]any)
	if code != http.StatusOK || g["note"] != "likes the corner" || g["note_error"] != nil || g["note_sealed"] != nil {
		t.Fatalf("%d %v", code, body)
	}
	h.sealOff = true
	_, body = guestDetail(t, "9")
	g, _ = body["guest"].(map[string]any)
	if g["note_error"] != true || g["note"] != nil {
		t.Errorf("sealOff: %v", g)
	}
	if code, _ := guestDetail(t, "0"); code != http.StatusBadRequest {
		t.Errorf("id 0 got %d", code)
	}
}

func TestGuestDetailMissingIs404(t *testing.T) {
	guestHost(t, `{"guest":null,"bookings":[]}`)
	if code, _ := guestDetail(t, "4"); code != http.StatusNotFound {
		t.Errorf("got %d", code)
	}
}

func TestGuestNoteSealsAndClears(t *testing.T) {
	h := guestHost(t, `{"updated":1}`)
	if code, _ := adminPost(t, "/admin/guests/{id}/note", map[string]string{"id": "9"}, asEditor, `{"note":"no nuts"}`); code != http.StatusOK {
		t.Fatalf("got %d", code)
	}
	if len(h.seals) != 1 || h.seals[0].Context != "guest:9" || h.calls[0].args[1] != "S(guest:9):no nuts" {
		t.Errorf("seals %v args %v", h.seals, h.calls[0].args)
	}
	if code, _ := adminPost(t, "/admin/guests/{id}/note", map[string]string{"id": "9"}, asEditor, `{"note":""}`); code != http.StatusOK {
		t.Fatalf("clear got %d", code)
	}
	if h.calls[1].args[1] != nil {
		t.Errorf("clear stored %v", h.calls[1].args[1])
	}
	if code, _ := adminPost(t, "/admin/guests/{id}/note", map[string]string{"id": "9"}, asEditor, `{"note":"`+strings.Repeat("x", 501)+`"}`); code != http.StatusBadRequest {
		t.Errorf("long note got %d", code)
	}
	n := len(h.calls)
	h.sealOff = true
	if code, _ := adminPost(t, "/admin/guests/{id}/note", map[string]string{"id": "9"}, asEditor, `{"note":"x"}`); code != http.StatusServiceUnavailable {
		t.Errorf("sealOff got %d", code)
	}
	if len(h.calls) != n {
		t.Error("a note was kept without sealing")
	}
}
