package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// submittedDef is a two-step form with a birth date, a flagged yes/no and a
// consent.
const submittedDef = `{"version":1,"steps":[` +
	`{"title":"About you","fields":[{"type":"text","key":"city","label":"City"},{"type":"date","key":"birth_date","label":"Birth date"},` +
	`{"type":"yesno","key":"meds","label":"Medication?","more_on":"yes","flag_if":"yes"}]},` +
	`{"title":"More","fields":[{"type":"textarea","key":"notes","label":"Notes"},{"type":"consent","key":"ok","label":"Agree","text":"privacy"}]}]}`

// seedSubmitted seeds a done response with two sealed steps, a consent and a
// link for a new person called name, and returns the response and person ids.
// The answers are "<name>-city", "<name>-notes" and a birth date of 1988-03-04.
func seedSubmitted(t *testing.T, e *pgEnvT, name string, appt *time.Time) (resp, person int64) {
	t.Helper()
	if count(t, e, `SELECT count(*) FROM pti_forms WHERE slug = 'new-visit'`) == 0 {
		seedLiveForm(t, e, "new-visit", true)
		seed(t, e, `UPDATE pti_form_versions SET definition = $1::jsonb`, submittedDef)
	}
	apptText := ""
	if appt != nil {
		apptText = appt.Format(time.RFC3339)
	}
	seed(t, e, `INSERT INTO pti_people (name, email, email_key, birth_key) VALUES ($1, $2, $3, $4)`,
		name, strings.ToLower(strings.ReplaceAll(name, " ", "."))+"@example.test", "ek-"+name, "bk-"+name)
	seed(t, e, `INSERT INTO pti_responses (person, form, form_version, kind, status, source, flags, appointment_at, submitted_at, keep_until)
 SELECT p.id, f.id, 1, 'full', 'done', 'site', 1, nullif($2, '')::timestamptz, '2027-01-10T08:00:00Z', '2035-01-01T00:00:00Z'
 FROM pti_people p, pti_forms f WHERE p.name = $1 AND f.slug = 'new-visit'`, name, apptText)
	person = count(t, e, `SELECT id FROM pti_people WHERE name = $1`, name)
	resp = count(t, e, `SELECT id FROM pti_responses WHERE person = $1`, person)
	steps := map[int]string{
		1: fmt.Sprintf(`{"city":["%s-city"],"birth_date":["1988-03-04"],"meds":["yes"],"meds.more":["daily"]}`, name),
		2: fmt.Sprintf(`{"notes":["%s-notes"]}`, name),
	}
	for n, plain := range steps {
		sealed, err := sealValue(responseStepContext(resp, n), plain)
		if err != nil {
			t.Fatal(err)
		}
		seed(t, e, `INSERT INTO pti_response_steps (response, step, sealed) VALUES ($1, $2, $3)`, resp, n, sealed)
	}
	seed(t, e, `INSERT INTO pti_consents (response, person, text_key, version, typed_name, signer, marketing) VALUES ($1, $2, 'privacy', 1, 'Sam', 'self', true)`, resp, person)
	seed(t, e, `INSERT INTO pti_links (token_hash, response, kind, expires_at) VALUES ($1, $2, 'site', now() + interval '1 day')`, tokenHash("tok-"+name), resp)
	return resp, person
}

// responseGet calls GET /admin/responses/{id} as u.
func responseGet(t *testing.T, u *sdk.HTTPUser, id int64) (int, map[string]any) {
	t.Helper()
	return adminSend(t, http.MethodGet, "/admin/responses/{id}", fmt.Sprint(id), u, "")
}

func TestPGOpenAsNonReaderRefused(t *testing.T) {
	e := openPG(t)
	resp, _ := seedSubmitted(t, e, "Ann Reader", nil)
	code, body := responseGet(t, asEditor, resp)
	if code != http.StatusForbidden || body["ask"] != true || body["error"] != askText {
		t.Fatalf("open = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log`); n != 0 {
		t.Errorf("%d log rows for a refused open", n)
	}
	if e.seal.openCalls() != 0 {
		t.Error("an answer was opened")
	}
}

func TestPGOpenLogsOneRow(t *testing.T) {
	e := openPG(t)
	base := time.Date(2027, 1, 14, 9, 30, 0, 0, time.UTC)
	fixedClock(t, base)
	appt := time.Date(2027, 1, 14, 10, 0, 0, 0, time.UTC)
	resp, _ := seedSubmitted(t, e, "Ann Reader", &appt)
	code, body := responseGet(t, asOwner, resp)
	if code != http.StatusOK {
		t.Fatalf("open = %d %v", code, body)
	}
	steps, _ := body["steps"].([]any)
	if len(steps) != 2 || body["birth_date"] != "1988-03-04" || body["name"] != "Ann Reader" || body["unreadable"] != float64(0) {
		t.Fatalf("steps=%d birth=%v name=%v", len(steps), body["birth_date"], body["name"])
	}
	first := steps[0].(map[string]any)["answers"].([]any)[0].(map[string]any)
	if first["label"] != "City" || first["value"] != "Ann Reader-city" {
		t.Errorf("first line = %v", first)
	}
	if body["opened_text"] != "09:30" || body["appointment_text"] != "Thu 14 Jan 10:00" || body["user_id"] != "u-owner" {
		t.Errorf("texts = %v %v %v", body["opened_text"], body["appointment_text"], body["user_id"])
	}
	for _, k := range []string{"definition", "saved"} {
		if _, has := body[k]; has {
			t.Errorf("reply holds %q", k)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log WHERE user_id = 'u-owner' AND response_id = $1 AND person_id IS NULL AND action = 'open' AND at = $2::timestamptz`, resp, base.Format(time.RFC3339)); n != 1 {
		t.Errorf("%d matching open rows, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log`); n != 1 {
		t.Errorf("%d log rows, want 1", n)
	}
	for _, l := range e.logs {
		if strings.Contains(l, "Ann") || strings.Contains(l, "city") {
			t.Errorf("log line holds a name or answer: %q", l)
		}
	}
}

func TestPGOpenDraftIs404(t *testing.T) {
	e := openPG(t)
	resp, _ := seedSubmitted(t, e, "Ann Reader", nil)
	seed(t, e, `UPDATE pti_responses SET status = 'started'`)
	if code, _ := responseGet(t, asOwner, resp); code != http.StatusNotFound {
		t.Errorf("open of a draft = %d, want 404", code)
	}
	if code, _ := responseGet(t, asOwner, resp+100); code != http.StatusNotFound {
		t.Errorf("open of a missing response = %d, want 404", code)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log`); n != 0 {
		t.Errorf("%d log rows, want 0", n)
	}
	if e.seal.openCalls() != 0 {
		t.Error("an answer was opened")
	}
}

func TestPGOpenReportsAnUnreadableStep(t *testing.T) {
	e := openPG(t)
	resp, _ := seedSubmitted(t, e, "Ann Reader", nil)
	seed(t, e, `UPDATE pti_response_steps SET sealed = 'not-sealed' WHERE step = 2`)
	code, body := responseGet(t, asOwner, resp)
	if code != http.StatusOK || body["unreadable"] != float64(1) {
		t.Fatalf("open = %d unreadable=%v", code, body["unreadable"])
	}
	if len(e.logs) != 1 || e.logs[0] != fmt.Sprintf("open failed response=%d step=2", resp) {
		t.Errorf("logs = %q", e.logs)
	}
}

func TestPGReviewLogsAndKeepsFirstReviewer(t *testing.T) {
	e := openPG(t)
	resp, _ := seedSubmitted(t, e, "Ann Reader", nil)
	if code, _ := adminSend(t, http.MethodPost, "/admin/responses/{id}/reviewed", fmt.Sprint(resp), asEditor, ""); code != http.StatusForbidden {
		t.Fatalf("review as non-reader = %d, want 403", code)
	}
	seed(t, e, `INSERT INTO pti_readers (user_id) VALUES ('u-editor')`)
	for _, u := range []*sdk.HTTPUser{asEditor, asOwner} {
		if code, body := adminSend(t, http.MethodPost, "/admin/responses/{id}/reviewed", fmt.Sprint(resp), u, ""); code != http.StatusOK {
			t.Fatalf("review as %s = %d %v", u.ID, code, body)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE id = $1 AND status = 'reviewed' AND reviewed_by = 'u-editor'`, resp); n != 1 {
		t.Error("the first reviewer was not kept")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log WHERE response_id = $1 AND action = 'review'`, resp); n != 2 {
		t.Errorf("%d review rows, want 2", n)
	}
	if code, _ := adminSend(t, http.MethodPost, "/admin/responses/{id}/reviewed", "9999", asOwner, ""); code != http.StatusNotFound {
		t.Errorf("review of a missing response = %d, want 404", code)
	}
}

func TestPGAccessLogHasNoValueColumn(t *testing.T) {
	e := openPG(t)
	if n := count(t, e, `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'pti_access_log'`); n != 6 {
		t.Fatalf("%d columns, want 6", n)
	}
	for _, c := range []string{"id", "user_id", "response_id", "person_id", "action", "at"} {
		if n := count(t, e, `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'pti_access_log' AND column_name = $1`, c); n != 1 {
			t.Errorf("column %s missing", c)
		}
	}
}
