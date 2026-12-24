package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// starterIDs returns the ids of the seeded starter forms.
func starterIDs(t *testing.T) []string {
	t.Helper()
	code, body := adminGet(t, "/admin/forms", asOwner)
	if code != http.StatusOK {
		t.Fatalf("GET forms = %d %v", code, body)
	}
	var ids []string
	for _, s := range body["starters"].([]any) {
		ids = append(ids, strconv.FormatInt(int64(s.(map[string]any)["id"].(float64)), 10))
	}
	if len(ids) != 6 {
		t.Fatalf("%d starters, want 6", len(ids))
	}
	return ids
}

func cloneForm(t *testing.T, id string) string {
	t.Helper()
	code, body := adminSend(t, http.MethodPost, "/admin/forms/{id}/clone", id, asOwner, "")
	if code != http.StatusCreated {
		t.Fatalf("clone %s = %d %v", id, code, body)
	}
	return strconv.FormatInt(int64(body["id"].(float64)), 10)
}

func setRetention(t *testing.T, id, months string) {
	t.Helper()
	code, body := adminSend(t, http.MethodGet, "/admin/forms/{id}", id, asOwner, "")
	if code != http.StatusOK {
		t.Fatalf("GET form %s = %d", id, code)
	}
	def := body["draft"]
	if def == nil { // saving the live definition starts the next draft
		def = body["live"]
	}
	raw, _ := json.Marshal(def)
	d, err := decodeDefinition(raw)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(stripPins(d)) // a save never carries pinned versions
	put := `{"title":"` + body["title"].(string) + `","slug":"` + body["slug"].(string) + `","retention_months":` + months +
		`,"valid_months":12,"definition":` + string(raw) + `}`
	if code, body := adminSend(t, http.MethodPut, "/admin/forms/{id}", id, asOwner, put); code != http.StatusOK {
		t.Fatalf("PUT form %s = %d %v", id, code, body)
	}
}

func publish(t *testing.T, id string) (int, map[string]any) {
	t.Helper()
	return adminSend(t, http.MethodPost, "/admin/forms/{id}/publish", id, asOwner, "")
}

// fillBlanks fills the starter consent texts in place (versions kept), as an
// owner would before publishing.
func fillBlanks(t *testing.T, e *pgEnvT) {
	t.Helper()
	seed(t, e, `UPDATE pti_consent_texts SET body = translate(body, '[]', '') WHERE position('[' in body) > 0`)
}

func TestPGPublishGuards(t *testing.T) {
	e := openPG(t)
	starter := starterIDs(t)[0]
	if code, body := publish(t, starter); code != http.StatusConflict || !strings.Contains(body["error"].(string), "Copy it first") {
		t.Fatalf("publish starter = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_forms WHERE status = 'live'`); n != 0 {
		t.Fatal("a starter went live")
	}

	copyID := cloneForm(t, starter)
	if n := count(t, e, `SELECT count(*) FROM pti_forms WHERE id = $1 AND NOT starter AND retention_months IS NULL AND status = 'draft'`, copyID); n != 1 {
		t.Fatal("the copy is not a draft without retention")
	}
	if code, body := publish(t, copyID); code != http.StatusConflict || !strings.Contains(body["error"].(string), "how long answers are kept") {
		t.Fatalf("publish without retention = %d %v", code, body)
	}

	setRetention(t, copyID, "96")
	if code, body := publish(t, copyID); code != http.StatusConflict || !strings.Contains(body["error"].(string), "still has blanks") {
		t.Fatalf("publish with blanks = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_forms WHERE status = 'live'`); n != 0 {
		t.Fatal("a form with blank consent texts went live")
	}
	fillBlanks(t, e)
	// A bracket that is not a starter blank, like a citation, does not block.
	seed(t, e, `UPDATE pti_consent_texts SET body = body || ' Data Protection Act 2018 [s. 45].'`)
	code, body := publish(t, copyID)
	if code != http.StatusOK || body["version"] != float64(1) {
		t.Fatalf("publish = %d %v", code, body)
	}
	if w, ok := body["warnings"].([]any); !ok || len(w) != 0 {
		t.Errorf("warnings = %v, want none", body["warnings"])
	}
	if n := count(t, e, `SELECT count(*) FROM pti_forms WHERE id = $1 AND status = 'live' AND current_version = 1 AND retention_months = 96`, copyID); n != 1 {
		t.Error("the form is not live at version 1")
	}
	if code, body := publish(t, copyID); code != http.StatusConflict || body["error"] != msgNothingToPublish {
		t.Errorf("publish again = %d %v", code, body)
	}

	// Edit and publish again: version 2.
	setRetention(t, copyID, "96")
	if code, body := publish(t, copyID); code != http.StatusOK || body["version"] != float64(2) {
		t.Fatalf("second publish = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_form_versions WHERE form = $1 AND published_at IS NOT NULL`, copyID); n != 2 {
		t.Errorf("%d published versions, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_form_versions WHERE form = $1 AND published_at IS NULL`, copyID); n != 0 {
		t.Error("a draft row is left after publishing")
	}
	code, body = adminSend(t, http.MethodGet, "/admin/forms/{id}", copyID, asEditor, "")
	if code != http.StatusOK || body["live"] == nil || body["draft"] != nil || body["current_version"] != float64(2) {
		t.Errorf("GET after publish: %d %v", code, body)
	}
	if v, _ := body["versions"].([]any); len(v) != 2 {
		t.Errorf("versions = %v", body["versions"])
	}

	// A failed publish stamps nothing: the starter draft stays a draft.
	if n := count(t, e, `SELECT count(*) FROM pti_form_versions v JOIN pti_forms f ON f.id = v.form WHERE f.starter AND v.published_at IS NOT NULL`); n != 0 {
		t.Error("a starter version was stamped published")
	}
}

func TestPGPublishPinsConsent(t *testing.T) {
	e := openPG(t)
	copyID := cloneForm(t, starterIDs(t)[0])
	setRetention(t, copyID, "60")
	fillBlanks(t, e)
	if code, body := publish(t, copyID); code != http.StatusOK {
		t.Fatalf("publish = %d %v", code, body)
	}
	pinned := func() int64 {
		return count(t, e, `SELECT count(*) FROM pti_form_versions v, jsonb_array_elements(v.definition->'steps') s,
 jsonb_array_elements(s->'fields') f WHERE v.form = $1 AND v.published_at IS NOT NULL AND f->>'text' = 'privacy' AND (f->>'text_version')::int = 1`, copyID)
	}
	if pinned() != 1 {
		t.Fatal("the live definition does not pin privacy at version 1")
	}
	for i := 0; i < 2; i++ {
		if code, body := adminSend(t, http.MethodPost, "/admin/consent-texts", "", asOwner,
			`{"key":"privacy","title":"New","body":"New wording"}`); code != http.StatusCreated {
			t.Fatalf("POST text = %d %v", code, body)
		}
	}
	if pinned() != 1 {
		t.Error("the live definition changed when the text did")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_consent_texts WHERE key = 'privacy' AND version IN (1, 2, 3)`); n != 3 {
		t.Errorf("%d text versions, want 3", n)
	}
	// The next publish pins the newest version.
	setRetention(t, copyID, "60")
	if code, body := publish(t, copyID); code != http.StatusOK || body["version"] != float64(2) {
		t.Fatalf("second publish = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_form_versions v, jsonb_array_elements(v.definition->'steps') s,
 jsonb_array_elements(s->'fields') f WHERE v.form = $1 AND v.version = 2 AND f->>'text' = 'privacy' AND (f->>'text_version')::int = 3`, copyID); n != 1 {
		t.Error("the second publish did not pin version 3")
	}
	// A copy of the live form starts without pins.
	again := cloneForm(t, copyID)
	if n := count(t, e, `SELECT count(*) FROM pti_form_versions WHERE form = $1 AND definition::text LIKE '%text_version%'`, again); n != 0 {
		t.Error("the copy kept pinned versions")
	}
}

func TestPGCloneNamesAndArchive(t *testing.T) {
	e := openPG(t)
	starter := starterIDs(t)[0]
	slugs := map[string]bool{}
	var last string
	for i := 0; i < maxCopyTries; i++ {
		last = cloneForm(t, starter)
		var s struct{ V string }
		if err := dbJSON(`SELECT jsonb_build_object('v', slug) FROM pti_forms WHERE id = $1`, &s, last); err != nil {
			t.Fatal(err)
		}
		slugs[s.V] = true
	}
	if len(slugs) != maxCopyTries {
		t.Errorf("copy addresses %v are not distinct", slugs)
	}
	if code, body := adminSend(t, http.MethodPost, "/admin/forms/{id}/clone", starter, asOwner, ""); code != http.StatusConflict {
		t.Errorf("sixth copy = %d %v, want 409", code, body)
	}
	if code, _ := adminSend(t, http.MethodPost, "/admin/forms/{id}/clone", "99999", asOwner, ""); code != http.StatusNotFound {
		t.Errorf("clone unknown = %d, want 404", code)
	}

	if code, body := adminSend(t, http.MethodPost, "/admin/forms/{id}/archive", starter, asOwner, ""); code != http.StatusConflict {
		t.Errorf("archive starter = %d %v", code, body)
	}
	if code, _ := adminSend(t, http.MethodPost, "/admin/forms/{id}/archive", "99999", asOwner, ""); code != http.StatusNotFound {
		t.Errorf("archive unknown = %d, want 404", code)
	}
	for i := 0; i < 2; i++ {
		if code, body := adminSend(t, http.MethodPost, "/admin/forms/{id}/archive", last, asOwner, ""); code != http.StatusOK {
			t.Fatalf("archive %d = %d %v", i+1, code, body)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_forms WHERE id = $1 AND status = 'archived'`, last); n != 1 {
		t.Error("the form is not archived")
	}
	if code, _ := publish(t, last); code != http.StatusConflict {
		t.Errorf("publish archived = %d, want 409", code)
	}
	if code, _ := adminSend(t, http.MethodPut, "/admin/forms/{id}", last, asOwner, putBodyFor(t, "x", "12", okDefinition())); code != http.StatusConflict {
		t.Errorf("save archived = %d, want 409", code)
	}
}

func TestPGDeleteOnlyWithoutResponses(t *testing.T) {
	e := openPG(t)
	starter := starterIDs(t)[0]
	if code, _ := adminSend(t, http.MethodDelete, "/admin/forms/{id}", starter, asOwner, ""); code != http.StatusConflict {
		t.Errorf("delete starter = %d, want 409", code)
	}
	if code, _ := adminSend(t, http.MethodDelete, "/admin/forms/{id}", "99999", asOwner, ""); code != http.StatusNotFound {
		t.Errorf("delete unknown = %d, want 404", code)
	}

	withAnswers := createForm(t, "Has answers")
	seed(t, e, `WITH p AS (INSERT INTO pti_people (name) VALUES ('Test Person') RETURNING id)
 INSERT INTO pti_responses (person, form, form_version, kind, status, source)
 SELECT p.id, $1::bigint, 1, 'full', 'started', 'site' FROM p`, withAnswers)
	code, body := adminSend(t, http.MethodDelete, "/admin/forms/{id}", withAnswers, asOwner, "")
	if code != http.StatusConflict || body["error"] != msgFormHasAnswers {
		t.Errorf("delete with answers = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_forms WHERE id = $1`, withAnswers); n != 1 {
		t.Error("the form with answers is gone")
	}

	without := createForm(t, "No answers")
	if code, body := adminSend(t, http.MethodDelete, "/admin/forms/{id}", without, asOwner, ""); code != http.StatusOK {
		t.Fatalf("delete without answers = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_forms WHERE id = $1`, without); n != 0 {
		t.Error("the form is still there")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_form_versions WHERE form = $1`, without); n != 0 {
		t.Error("its versions are still there")
	}
}

// The editor loads a published version, drops text_version and saves; a save
// that keeps the pins is refused. Both must hold so Save draft and Publish work.
func TestPGSaveAfterPublishNeedsStrippedPins(t *testing.T) {
	e := openPG(t)
	id := cloneForm(t, starterIDs(t)[0])
	setRetention(t, id, "60")
	fillBlanks(t, e)
	if code, body := publish(t, id); code != http.StatusOK {
		t.Fatalf("publish = %d %v", code, body)
	}
	_, got := adminSend(t, http.MethodGet, "/admin/forms/{id}", id, asOwner, "")
	raw, _ := json.Marshal(got["live"])
	if !strings.Contains(string(raw), "text_version") {
		t.Fatal("the live version carries no text_version; the test proves nothing")
	}
	put := func(def []byte) int {
		body := `{"title":"` + got["title"].(string) + `","slug":"` + got["slug"].(string) + `","retention_months":60,"valid_months":12,"definition":` + string(def) + `}`
		code, _ := adminSend(t, http.MethodPut, "/admin/forms/{id}", id, asOwner, body)
		return code
	}
	if code := put(raw); code != http.StatusBadRequest {
		t.Errorf("save with pins = %d, want 400", code)
	}
	var def map[string]any
	_ = json.Unmarshal(raw, &def) // what the UI does: drop text_version from each question
	for _, s := range def["steps"].([]any) {
		for _, f := range s.(map[string]any)["fields"].([]any) {
			delete(f.(map[string]any), "text_version")
		}
	}
	stripped, _ := json.Marshal(def)
	if code := put(stripped); code != http.StatusOK {
		t.Fatalf("save without pins = %d", code)
	}
	if code, body := publish(t, id); code != http.StatusOK || body["version"] != float64(2) {
		t.Errorf("second publish = %d %v", code, body)
	}
}
