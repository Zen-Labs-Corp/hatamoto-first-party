package main

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"testing"
)

// createForm posts a form and returns its id as a string.
func createForm(t *testing.T, title string) string {
	t.Helper()
	code, body := adminSend(t, http.MethodPost, "/admin/forms", "", asOwner, `{"title":"`+title+`"}`)
	if code != http.StatusCreated {
		t.Fatalf("POST forms = %d %v", code, body)
	}
	return strconv.FormatInt(int64(body["id"].(float64)), 10)
}

// putBodyFor builds a PUT body around a definition.
func putBodyFor(t *testing.T, slug string, retention string, d definition) string {
	t.Helper()
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return `{"title":"Edited","slug":"` + slug + `","retention_months":` + retention +
		`,"valid_months":6,"short_form":true,"site_start":true,"definition":` + string(raw) + `}`
}

// draftOf decodes the draft of a GET forms/{id} answer.
func draftOf(t *testing.T, body map[string]any) definition {
	t.Helper()
	raw, err := json.Marshal(body["draft"])
	if err != nil {
		t.Fatal(err)
	}
	d, err := decodeDefinition(raw)
	if err != nil {
		t.Fatalf("draft does not decode: %v: %s", err, raw)
	}
	return d
}

func TestPGBuilderRoundTrip(t *testing.T) {
	e := openPG(t)
	id := createForm(t, "Intake form")
	if n := count(t, e, `SELECT count(*) FROM pti_form_versions WHERE form = $1 AND version = 1 AND published_at IS NULL`, id); n != 1 {
		t.Fatalf("%d draft rows after create, want 1", n)
	}
	if code, body := adminSend(t, http.MethodPost, "/admin/forms", "", asOwner, `{"title":"Intake form"}`); code != http.StatusConflict {
		t.Errorf("same address twice = %d %v, want 409", code, body)
	}

	want := everyTypeDefinition()
	code, body := adminSend(t, http.MethodPut, "/admin/forms/{id}", id, asOwner, putBodyFor(t, "edited", "null", want))
	if code != http.StatusOK {
		t.Fatalf("PUT = %d %v", code, body)
	}
	code, body = adminSend(t, http.MethodGet, "/admin/forms/{id}", id, asEditor, "")
	if code != http.StatusOK {
		t.Fatalf("GET = %d %v", code, body)
	}
	if got := draftOf(t, body); !reflect.DeepEqual(got, want) {
		t.Errorf("draft differs from what was sent:\n got %+v\nwant %+v", got, want)
	}
	if body["title"] != "Edited" || body["slug"] != "edited" || body["retention_months"] != nil ||
		body["valid_months"] != float64(6) || body["short_form"] != true || body["site_start"] != true ||
		body["draft"] == nil || body["live"] != nil || body["current_version"] != float64(0) {
		t.Errorf("form row: %v", body)
	}

	// A second save keeps one draft row.
	want.Steps[0].Title = "Renamed"
	if code, body := adminSend(t, http.MethodPut, "/admin/forms/{id}", id, asOwner, putBodyFor(t, "edited", "96", want)); code != http.StatusOK {
		t.Fatalf("second PUT = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_form_versions WHERE form = $1`, id); n != 1 {
		t.Errorf("%d version rows after two saves, want 1", n)
	}
	_, body = adminSend(t, http.MethodGet, "/admin/forms/{id}", id, asOwner, "")
	if got := draftOf(t, body); !reflect.DeepEqual(got, want) || body["retention_months"] != float64(96) {
		t.Errorf("second save not read back: %v", body)
	}
}

func TestPGFormListAndErrors(t *testing.T) {
	e := openPG(t)
	first := createForm(t, "First form")
	createForm(t, "Second form")
	seed(t, e, `UPDATE pti_forms SET updated_at = now() + interval '1 hour' WHERE id = $1`, first)

	code, body := adminGet(t, "/admin/forms", asEditor)
	if code != http.StatusOK {
		t.Fatalf("GET forms = %d %v", code, body)
	}
	forms, _ := body["forms"].([]any)
	starters, _ := body["starters"].([]any)
	if len(forms) != 2 || len(starters) != 6 {
		t.Fatalf("%d forms, %d starters; want 2 and 6", len(forms), len(starters))
	}
	if top := forms[0].(map[string]any); top["title"] != "First form" || top["draft_version"] != float64(1) {
		t.Errorf("first listed form: %v", top)
	}

	// Slug taken, starter and unknown id.
	other := createForm(t, "Third form")
	taken := putBodyFor(t, "first-form", "12", okDefinition())
	if code, _ := adminSend(t, http.MethodPut, "/admin/forms/{id}", other, asOwner, taken); code != http.StatusConflict {
		t.Errorf("taken address = %d, want 409", code)
	}
	starterID := strconv.FormatInt(int64(starters[0].(map[string]any)["id"].(float64)), 10)
	if code, body := adminSend(t, http.MethodPut, "/admin/forms/{id}", starterID, asOwner, putBodyFor(t, "x", "12", okDefinition())); code != http.StatusConflict || body["error"] != msgStarterReadOnly {
		t.Errorf("PUT starter = %d %v", code, body)
	}
	if code, _ := adminSend(t, http.MethodGet, "/admin/forms/{id}", "99999", asOwner, ""); code != http.StatusNotFound {
		t.Errorf("GET unknown = %d, want 404", code)
	}
	if code, _ := adminSend(t, http.MethodPut, "/admin/forms/{id}", "99999", asOwner, putBodyFor(t, "x", "12", okDefinition())); code != http.StatusNotFound {
		t.Errorf("PUT unknown = %d, want 404", code)
	}
}
