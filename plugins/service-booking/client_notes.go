package main

import (
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	maxNoteRunes     = 2000
	maxProductRunes  = 100
	testBackDays     = 730 // how far back a test may be dated
	maxServiceIDLen  = 100
	sealUnavailable  = "sealing is not available on this site"
	noteBadMessage   = "a note is 1 to 2000 characters"
	testNotesMessage = "test notes are at most 2000 characters"
)

// addNoteSQL stores a sealed note and its audit row in ONE statement. $1 the
// client id, $2 the sealed body, $3 the actor's role. The audit row holds the
// role and the fixed word only.
const addNoteSQL = `WITH c AS (SELECT id FROM sbk_clients WHERE id = $1::bigint),
 n AS (INSERT INTO sbk_client_notes (client_id, body_sealed, by_role) SELECT c.id, $2::text, $3::text FROM c RETURNING id),
 a AS (INSERT INTO sbk_audit (actor_role, action, client_id) SELECT $3::text, '` + actNoteAdd + `', c.id FROM c, n RETURNING 1)
SELECT jsonb_build_object('id', (SELECT id FROM n))`

// addTestSQL stores a test record and its audit row in ONE statement. $1 the
// client id, $2 the service, $3 the date, $4 the product line, $5 the result,
// $6 the person (0 = none), $7 the sealed notes ("" = none), $8 the role.
// The answer says which of the client, service and person was missing.
const addTestSQL = `WITH c AS (SELECT id FROM sbk_clients WHERE id = $1::bigint),
 s AS (SELECT service_id FROM sbk_services WHERE service_id = $2::text),
 st AS (SELECT ($6::bigint = 0 OR EXISTS (SELECT 1 FROM sbk_staff WHERE id = $6::bigint)) AS ok),
 n AS (INSERT INTO sbk_test_records (client_id, service_id, tested_on, product_line, result, by_staff_id, notes_sealed)
   SELECT c.id, s.service_id, $3::date, $4::text, $5::text, NULLIF($6::bigint, 0), $7::text FROM c, s, st WHERE st.ok RETURNING id),
 a AS (INSERT INTO sbk_audit (actor_role, action, client_id) SELECT $8::text, '` + actTestAdd + `', c.id FROM c, n RETURNING 1)
SELECT jsonb_build_object('client', EXISTS (SELECT 1 FROM c), 'service', EXISTS (SELECT 1 FROM s), 'staff', (SELECT ok FROM st),
  'id', (SELECT id FROM n))`

// freeText is valid UTF-8 of at most max runes whose only control characters
// are a line break or a tab.
func freeText(v string, max int) bool {
	if !utf8.ValidString(v) || utf8.RuneCountInString(v) > max {
		return false
	}
	for _, r := range v {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return false
		}
	}
	return true
}

type noteIn struct {
	Body string `json:"body"`
}

// serveNoteAdd is POST /admin/clients/{id}/notes: one sealed note.
func serveNoteAdd(r sdk.HTTPRequest) sdk.HTTPResponse {
	u := deskUser(r.User)
	if u == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var in noteIn
	if msg := decodeBody(r, &in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	body := strings.TrimSpace(in.Body)
	if body == "" || !freeText(body, maxNoteRunes) {
		return failReply(http.StatusBadRequest, noteBadMessage)
	}
	sealed, err := sealClient(id, sealNote, body)
	if err != nil {
		return failReply(http.StatusServiceUnavailable, sealUnavailable)
	}
	var out struct {
		ID *int64 `json:"id"`
	}
	if err := dbJSON(addNoteSQL, &out, id, sealed, u.Role); err != nil {
		return unavailable()
	}
	if out.ID == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": *out.ID})
}

type testIn struct {
	ServiceID   string `json:"service_id"`
	TestedOn    string `json:"tested_on"` // YYYY-MM-DD
	ProductLine string `json:"product_line"`
	Result      string `json:"result"` // pass or fail
	ByStaffID   int64  `json:"by_staff_id"`
	Notes       string `json:"notes"`
}

// serveTestAdd is POST /admin/clients/{id}/tests: a test record whose result
// stays plain (the booking rule reads it) and whose notes are sealed.
func serveTestAdd(r sdk.HTTPRequest) sdk.HTTPResponse {
	u := deskUser(r.User)
	if u == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var in testIn
	if msg := decodeBody(r, &in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	set := loadSettings()
	today := now().In(set.Loc).Format(dateLayout)
	oldest := now().In(set.Loc).AddDate(0, 0, -testBackDays).Format(dateLayout)
	notes := strings.TrimSpace(in.Notes)
	switch {
	case in.ServiceID == "" || len(in.ServiceID) > maxServiceIDLen || !plainText(in.ServiceID, maxServiceIDLen):
		return failReply(http.StatusBadRequest, "service_id is required")
	case !validDate(in.TestedOn) || in.TestedOn > today || in.TestedOn < oldest:
		return failReply(http.StatusBadRequest, "tested_on is a date from the last two years up to today")
	case !plainText(in.ProductLine, maxProductRunes):
		return failReply(http.StatusBadRequest, "product_line is at most 100 characters")
	case in.Result != "pass" && in.Result != "fail":
		return failReply(http.StatusBadRequest, "result is pass or fail")
	case in.ByStaffID < 0:
		return failReply(http.StatusBadRequest, "by_staff_id is a person or 0")
	case !freeText(notes, maxNoteRunes):
		return failReply(http.StatusBadRequest, testNotesMessage)
	}
	sealed, err := sealClient(id, sealTest, notes)
	if err != nil {
		return failReply(http.StatusServiceUnavailable, sealUnavailable)
	}
	var out struct {
		Client  bool   `json:"client"`
		Service bool   `json:"service"`
		Staff   bool   `json:"staff"`
		ID      *int64 `json:"id"`
	}
	if err := dbJSON(addTestSQL, &out, id, in.ServiceID, in.TestedOn, in.ProductLine, in.Result, in.ByStaffID, sealed, u.Role); err != nil {
		return unavailable()
	}
	switch {
	case !out.Client:
		return failReply(http.StatusNotFound, "not found")
	case !out.Service || !out.Staff:
		return failReply(http.StatusBadRequest, "unknown service or person")
	case out.ID == nil:
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": *out.ID})
}

// validDate is a calendar date in YYYY-MM-DD form.
func validDate(v string) bool {
	_, err := time.Parse(dateLayout, v)
	return err == nil && len(v) == len(dateLayout)
}
