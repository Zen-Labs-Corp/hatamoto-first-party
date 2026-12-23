package main

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// inboxDay is a winter day in Berlin: 10:00 local is 09:00 UTC.
const inboxDay = "2027-01-14"

// seedInboxRow inserts a person and a response. appt and submitted are RFC3339
// or "" for NULL.
func seedInboxRow(t *testing.T, e *pgEnvT, name, status, kind, appt, submitted string, flags int) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO pti_people (name) VALUES ($1)`, name)
	seed(t, e, `INSERT INTO pti_responses (person, form, form_version, kind, status, source, flags, appointment_at, submitted_at)
 SELECT p.id, f.id, 1, $2, $3, 'site', $4::int, nullif($5, '')::timestamptz, nullif($6, '')::timestamptz
 FROM pti_people p, pti_forms f WHERE p.name = $1 AND f.slug = 'new-visit'`, name, kind, status, flags, appt, submitted)
	return count(t, e, `SELECT r.id FROM pti_responses r JOIN pti_people p ON p.id = r.person WHERE p.name = $1`, name)
}

// seedInboxDay seeds the rows of the Q1 cases around inboxDay in Berlin.
func seedInboxDay(t *testing.T, e *pgEnvT) {
	t.Helper()
	stubSiteInfo(t, sdk.SiteInfo{TimeZone: "Europe/Berlin", Title: "Site"}, nil)
	fixedClock(t, time.Date(2027, 1, 14, 6, 0, 0, 0, time.UTC))
	seedLiveForm(t, e, "new-visit", true)
	seedInboxRow(t, e, "Ann Done", "done", "full", "2027-01-14T09:00:00Z", "2027-01-10T08:00:00Z", 2)
	seedInboxRow(t, e, "Bob Started", "started", "full", "2027-01-14T12:00:00Z", "", 0)
	seedInboxRow(t, e, "Cy Same", "done", "unchanged", "2027-01-14T13:00:00Z", "2027-01-10T08:00:00Z", 0)
	seedInboxRow(t, e, "Di Noappt", "done", "full", "", "2027-01-14T11:00:00Z", 0)
	seedInboxRow(t, e, "Ed Tomorrow", "done", "full", "2027-01-15T09:00:00Z", "2027-01-10T08:00:00Z", 0)
	seedInboxRow(t, e, "Flo Draft", "started", "full", "", "", 0)
}

func inboxGet(t *testing.T, u *sdk.HTTPUser, day string) (int, map[string]any) {
	t.Helper()
	q := url.Values{}
	if day != "" {
		q.Set("day", day)
	}
	return adminRequest(t, sdk.HTTPRequest{Method: http.MethodGet, Path: "/admin/inbox", Pattern: "/admin/inbox", User: u, Query: q})
}

func inboxRows(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	list, _ := body["responses"].([]any)
	var out []map[string]any
	for _, x := range list {
		out = append(out, x.(map[string]any))
	}
	return out
}

func TestPGInboxEditorSeesNoFlags(t *testing.T) {
	e := openPG(t)
	seedInboxDay(t, e)
	code, body := inboxGet(t, asEditor, inboxDay)
	rows := inboxRows(t, body)
	if code != http.StatusOK || len(rows) != 4 || body["reader"] != false {
		t.Fatalf("inbox = %d reader=%v, %d rows", code, body["reader"], len(rows))
	}
	for _, r := range rows {
		for _, k := range []string{"flags", "definition", "saved", "answers"} {
			if _, has := r[k]; has {
				t.Errorf("row %v has key %q for a non-reader", r["name"], k)
			}
		}
	}
	if rows[0]["name"] != "Ann Done" || rows[0]["time"] != "10:00" {
		t.Errorf("first row = %v", rows[0])
	}
}

func TestPGInboxReaderSeesFlags(t *testing.T) {
	e := openPG(t)
	seedInboxDay(t, e)
	seed(t, e, `INSERT INTO pti_readers (user_id, added_by) VALUES ('u-editor', 'u-owner')`)
	for name, u := range map[string]*sdk.HTTPUser{"reader": asEditor, "owner": asOwner} {
		code, body := inboxGet(t, u, inboxDay)
		rows := inboxRows(t, body)
		if code != http.StatusOK || len(rows) != 4 || body["reader"] != true {
			t.Fatalf("%s: inbox = %d, %d rows", name, code, len(rows))
		}
		if rows[0]["flags"] != float64(2) {
			t.Errorf("%s: flags = %v, want 2", name, rows[0]["flags"])
		}
	}
}

func TestPGInboxNoAppointmentUnderSubmitDay(t *testing.T) {
	e := openPG(t)
	seedInboxDay(t, e)
	_, body := inboxGet(t, asOwner, inboxDay)
	seen := map[string]map[string]any{}
	for _, r := range inboxRows(t, body) {
		seen[r["name"].(string)] = r
	}
	if r := seen["Di Noappt"]; r == nil || r["no_appointment"] != true {
		t.Errorf("the response without an appointment: %v", r)
	}
	for _, name := range []string{"Ed Tomorrow", "Flo Draft"} {
		if seen[name] != nil {
			t.Errorf("%s is listed under the wrong day", name)
		}
	}
	if seen["Bob Started"] == nil || seen["Ann Done"]["no_appointment"] != false {
		t.Error("a started draft with an appointment must be listed")
	}
}

func TestPGInboxBadDay(t *testing.T) {
	e := openPG(t)
	seedInboxDay(t, e)
	if code, _ := inboxGet(t, asOwner, "2027-02-30"); code != http.StatusBadRequest {
		t.Errorf("bad day = %d, want 400", code)
	}
	if code, body := inboxGet(t, asOwner, ""); code != http.StatusOK || body["day"] != inboxDay {
		t.Errorf("default day = %d %v", code, body["day"])
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log`); n != 0 {
		t.Errorf("listing wrote %d log rows", n)
	}
}
