package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"
)

func TestPGExportIsComplete(t *testing.T) {
	e := openPG(t)
	base := time.Date(2027, 1, 14, 9, 30, 0, 0, time.UTC)
	fixedClock(t, base)
	appt := time.Date(2027, 1, 14, 10, 0, 0, 0, time.UTC)
	resp1, person := seedSubmitted(t, e, "Ann Reader", &appt)
	other, _ := seedSubmitted(t, e, "Bo Other", nil)

	// A second response of the same person, with its own sealed steps.
	seed(t, e, `INSERT INTO pti_responses (person, form, form_version, kind, status, source, submitted_at, keep_until)
 SELECT person, form, form_version, 'full', 'reviewed', 'sent', '2027-01-12T08:00:00Z', '2035-01-01T00:00:00Z' FROM pti_responses WHERE id = $1`, resp1)
	resp2 := count(t, e, `SELECT max(id) FROM pti_responses WHERE person = $1`, person)
	sealed, err := sealValue(responseStepContext(resp2, 1), `{"city":["Second-city"]}`)
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO pti_response_steps (response, step, sealed) VALUES ($1, 1, $2)`, resp2, sealed)
	seed(t, e, `INSERT INTO pti_consents (response, person, text_key, version, typed_name, signer, guardian_name, marketing) VALUES ($1, $2, 'news', 1, 'Sam', 'guardian', 'Gail', false)`, resp2, person)
	seed(t, e, `INSERT INTO pti_mail_queue (kind, "to", subject, body) VALUES ('receipt', 'ann.reader@example.test', 'Your form is with Site', 'Body'), ('receipt', 'bo.other@example.test', 'Other mail', 'Body'), ('form_link', 'ann.reader@example.test', 'Your form', 'https://x.test/intake?t=LIVE-TOKEN')`)
	seed(t, e, `INSERT INTO pti_access_log (user_id, response_id, action, at) VALUES ('u-editor', $1, 'open', '2027-01-13T00:00:00Z')`, resp1)
	seed(t, e, `INSERT INTO pti_access_log (user_id, response_id, action, at) VALUES ('u-editor', $1, 'open', '2027-01-13T00:00:00Z')`, other)

	code, body := adminSend(t, http.MethodGet, "/admin/people/{id}/export", fmt.Sprint(person), asOwner, "")
	if code != http.StatusOK {
		t.Fatalf("export = %d %v", code, body)
	}
	doc := body["export"].(map[string]any)
	p := doc["person"].(map[string]any)
	for k, want := range map[string]string{"name": "Ann Reader", "email": "ann.reader@example.test"} {
		if p[k] != want {
			t.Errorf("person.%s = %v, want %q", k, p[k], want)
		}
	}
	for _, k := range []string{"created_at", "last_seen_at"} {
		if p[k] == nil || p[k] == "" {
			t.Errorf("person.%s missing", k)
		}
	}
	responses := doc["responses"].([]any)
	if len(responses) != 2 {
		t.Fatalf("%d responses, want 2", len(responses))
	}
	var columns []string
	for _, c := range queryColumns(t, e, "pti_responses") {
		columns = append(columns, c)
	}
	var keys []string
	for k := range responses[0].(map[string]any)["response"].(map[string]any) {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if strings.Join(keys, ",") != strings.Join(columns, ",") {
		t.Errorf("response keys %v, want the table columns %v", keys, columns)
	}
	text, _ := body["text"].(string)
	for _, want := range []string{"Ann Reader", "ann.reader@example.test", "Ann Reader-city", "Ann Reader-notes", "Second-city", "1988-03-04", "Intake form", "Your form is with Site", "u-editor open"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q", want)
		}
	}
	for _, c := range doc["consents"].([]any) {
		m := c.(map[string]any)
		for _, k := range []string{"typed_name", "version", "signed_at", "marketing", "guardian_name"} {
			if _, has := m[k]; !has {
				t.Errorf("consent lacks %s", k)
			}
		}
	}
	if len(doc["consents"].([]any)) != 2 {
		t.Errorf("%d consents, want 2", len(doc["consents"].([]any)))
	}
	links := doc["links"].([]any)
	if len(links) != 1 || links[0].(map[string]any)["expires_at"] == nil || links[0].(map[string]any)["kind"] == nil {
		t.Errorf("links = %v", links)
	}
	if mail := doc["mail"].([]any); len(mail) != 2 || mail[0].(map[string]any)["subject"] != "Your form is with Site" {
		t.Errorf("mail = %v", mail)
	}
	// Nothing that works as a credential or a key leaves with the export.
	whole, _ := json.Marshal(body)
	for _, secret := range []string{"LIVE-TOKEN", tokenHash("tok-Ann Reader"), "ek-Ann Reader", "bk-Ann Reader", "token_hash", "email_key", "birth_key"} {
		if strings.Contains(string(whole), secret) {
			t.Errorf("export holds %q", secret)
		}
	}
	if log := doc["access_log"].([]any); len(log) != 1 {
		t.Errorf("access_log = %v, want the one earlier open", log)
	}
	for _, gone := range []string{"Bo Other", "bo.other", "Other mail", "Bo Other-city"} {
		if strings.Contains(text, gone) {
			t.Errorf("text holds another person's data: %q", gone)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log WHERE action = 'export' AND person_id = $1 AND response_id IS NULL AND user_id = 'u-owner'`, person); n != 1 {
		t.Errorf("%d export rows, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log`); n != 3 {
		t.Errorf("%d log rows, want 3", n)
	}
	if code, _ := adminSend(t, http.MethodGet, "/admin/people/{id}/export", "99999", asOwner, ""); code != http.StatusNotFound {
		t.Errorf("export of an unknown person = %d, want 404", code)
	}
	if code, _ := adminSend(t, http.MethodGet, "/admin/people/{id}/export", fmt.Sprint(person), asEditor, ""); code != http.StatusForbidden {
		t.Errorf("export as editor = %d, want 403", code)
	}
}

// queryColumns lists the sorted column names of a table of the test schema.
func queryColumns(t *testing.T, e *pgEnvT, table string) []string {
	t.Helper()
	var out []string
	for _, c := range []string{"id", "person", "form", "form_version", "kind", "status", "booking_ref", "appointment_at", "staff_name", "flags", "source", "created_at", "submitted_at", "reviewed_by", "reviewed_at", "draft_until", "keep_until"} {
		if count(t, e, `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = $1 AND column_name = $2`, table, c) == 1 {
			out = append(out, c)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = $1`, table); int(n) != len(out) {
		t.Fatalf("%s has %d columns, the test knows %d: update the list", table, n, len(out))
	}
	sort.Strings(out)
	return out
}

// A person with a year of weekly responses must still fit the 1 MiB cap of a
// db.query result: the form definition is in it once, not once per response.
func TestPGExportStaysUnderTheQueryCap(t *testing.T) {
	e := openPG(t)
	fixedClock(t, time.Date(2027, 1, 14, 9, 30, 0, 0, time.UTC))
	resp1, person := seedSubmitted(t, e, "Ann Reader", nil)
	seed(t, e, `UPDATE pti_form_versions SET definition = jsonb_set(definition, '{pad}', to_jsonb(repeat('x', 100000)))`)
	for i := 0; i < 49; i++ {
		seed(t, e, `INSERT INTO pti_responses (person, form, form_version, kind, status, source, submitted_at, keep_until)
 SELECT person, form, form_version, 'full', 'done', 'site', '2027-01-12T08:00:00Z', '2035-01-01T00:00:00Z' FROM pti_responses WHERE id = $1`, resp1)
	}
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	if err := tx.QueryRow(ctx, sqlExport, person, "u-owner", "2027-01-14T09:30:00Z").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if n := len(raw); n >= 1<<20 {
		t.Errorf("export query result is %d bytes, over the 1 MiB cap", len(raw))
	}
	code, body := adminSend(t, http.MethodGet, "/admin/people/{id}/export", fmt.Sprint(person), asOwner, "")
	if code != http.StatusOK || len(body["export"].(map[string]any)["responses"].([]any)) != 50 {
		t.Fatalf("export = %d, want 200 with 50 responses", code)
	}
}
