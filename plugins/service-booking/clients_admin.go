package main

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// maxClientList is how many clients one search lists; one more is read to tell
// whether there are others.
const maxClientList = 50

// maxClientRows bounds the visit history, the notes and the test records one
// client record shows. Each note and each test note is one host call to open.
const maxClientRows = 50

// likeEscape makes s a literal inside an ILIKE pattern (ESCAPE '\').
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// clientsSQL lists the clients matching $1 (an ILIKE pattern, "" for all):
// name, email and phone only, never a note. Most recent first.
const clientsSQL = `SELECT COALESCE(jsonb_agg(x.j ORDER BY x.seen DESC, x.id DESC), '[]'::jsonb) FROM (
 SELECT c.id, COALESCE(c.last_visit_at, c.created_at) AS seen, jsonb_build_object('id', c.id, 'name', c.name, 'email', c.email,
   'phone', c.phone, 'no_show_count', c.no_show_count, 'last_visit_at', c.last_visit_at,
   'visits', (SELECT count(*) FROM sbk_bookings b WHERE b.client_id = c.id AND b.status = 'done' AND b.parent_booking_id IS NULL)) AS j
 FROM sbk_clients c
 WHERE $1::text = '' OR c.name ILIKE $1::text ESCAPE '\' OR c.email ILIKE $1::text ESCAPE '\' OR c.phone ILIKE $1::text ESCAPE '\'
 ORDER BY COALESCE(c.last_visit_at, c.created_at) DESC, c.id DESC LIMIT 51) x`

type clientRow struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Email       string  `json:"email"`
	Phone       string  `json:"phone"`
	NoShowCount int     `json:"no_show_count"`
	LastVisitAt *string `json:"last_visit_at"`
	Visits      int     `json:"visits"`
	// LastVisitDate is the site-local day of LastVisitAt, "" when none.
	LastVisitDate string `json:"last_visit_date"`
}

// serveClients is GET /admin/clients?q=: a search over name, email and phone.
// It reads plain fields only and never opens a sealed value.
func serveClients(r sdk.HTTPRequest) sdk.HTTPResponse {
	if deskUser(r.User) == nil {
		return forbidden()
	}
	q := queryValue(r, "q")
	if utf8.RuneCountInString(q) > 100 || !utf8.ValidString(q) || hasControl(q) {
		return failReply(http.StatusBadRequest, "search is at most 100 characters")
	}
	pattern := ""
	if q != "" {
		pattern = "%" + likeEscape(q) + "%"
	}
	set := loadSettings()
	var rows []clientRow
	if err := dbJSON(clientsSQL, &rows, pattern); err != nil {
		return unavailable()
	}
	more := len(rows) > maxClientList
	if more {
		rows = rows[:maxClientList]
	}
	if rows == nil {
		rows = []clientRow{}
	}
	for i := range rows {
		rows[i].LastVisitDate = localDate(rows[i].LastVisitAt, set.Loc)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "clients": rows, "more": more})
}

func queryValue(r sdk.HTTPRequest, key string) string {
	if v := r.Query[key]; len(v) > 0 {
		return strings.TrimSpace(v[0])
	}
	return ""
}

// clientRecordSQL reads one client's record in ONE statement and writes the
// audit row for viewing it (the notes and tests it returns are opened after).
// $1 the client id, $2 the actor's role, $3 the days a test result counts.
// A missing client answers null and writes nothing. Sealed text is read here
// and opened by the caller; it never leaves the plugin.
const clientRecordSQL = `WITH c AS (SELECT * FROM sbk_clients WHERE id = $1::bigint),
 a AS (INSERT INTO sbk_audit (actor_role, action, client_id) SELECT $2::text, '` + actClientOpen + `', c.id FROM c RETURNING 1)
SELECT (SELECT jsonb_build_object(
 'client', jsonb_build_object('id', c.id, 'name', c.name, 'email', c.email, 'phone', c.phone, 'marketing_opt_in', c.marketing_opt_in,
   'no_show_count', c.no_show_count, 'last_visit_at', c.last_visit_at, 'created_at', c.created_at,
   'visits', (SELECT count(*) FROM sbk_bookings b WHERE b.client_id = c.id AND b.status = 'done' AND b.parent_booking_id IS NULL)),
 'history', COALESCE((SELECT jsonb_agg(h.j ORDER BY h.starts_at DESC, h.id DESC) FROM (
    SELECT b.id, b.starts_at, jsonb_build_object('id', b.id, 'ref', b.ref, 'starts_at', b.starts_at, 'status', b.status,
      'services', COALESCE((SELECT jsonb_agg(sv.name ORDER BY i.position) FROM sbk_booking_items i
         JOIN sbk_services sv ON sv.service_id = i.service_id WHERE i.booking_id = b.id), '[]'::jsonb),
      'staff', COALESCE((SELECT p.name FROM sbk_staff p WHERE p.id = b.staff_id), ''),
      'total_cents', b.total_cents, 'paid_cents', b.paid_cents, 'currency', b.currency) AS j
    FROM sbk_bookings b WHERE b.client_id = c.id AND b.parent_booking_id IS NULL ORDER BY b.starts_at DESC, b.id DESC LIMIT 50) h), '[]'::jsonb),
 'notes', COALESCE((SELECT jsonb_agg(n.j ORDER BY n.created_at DESC, n.id DESC) FROM (
    SELECT k.id, k.created_at, jsonb_build_object('id', k.id, 'created_at', k.created_at, 'by_role', k.by_role, 'sealed', k.body_sealed) AS j
    FROM sbk_client_notes k WHERE k.client_id = c.id ORDER BY k.created_at DESC, k.id DESC LIMIT 50) n), '[]'::jsonb),
 'tests', COALESCE((SELECT jsonb_agg(z.j ORDER BY z.tested_on DESC, z.id DESC) FROM (
    SELECT t.id, t.tested_on, jsonb_build_object('id', t.id, 'service', sv.name, 'tested_on', t.tested_on, 'product_line', t.product_line,
      'result', t.result, 'by_staff', COALESCE((SELECT p.name FROM sbk_staff p WHERE p.id = t.by_staff_id), ''),
      'valid_until', t.tested_on + COALESCE((SELECT min(COALESCE(r.requires_valid_days, $3::int))
         FROM sbk_services r WHERE r.requires_service_id = t.service_id), $3::int), 'sealed', t.notes_sealed) AS j
    FROM sbk_test_records t JOIN sbk_services sv ON sv.service_id = t.service_id
    WHERE t.client_id = c.id ORDER BY t.tested_on DESC, t.id DESC LIMIT 50) z), '[]'::jsonb)) FROM c)`

type recordNoteIn struct {
	ID        int64  `json:"id"`
	CreatedAt string `json:"created_at"`
	ByRole    string `json:"by_role"`
	Sealed    string `json:"sealed"`
}

type recordTestIn struct {
	ID          int64  `json:"id"`
	Service     string `json:"service"`
	TestedOn    string `json:"tested_on"`
	ProductLine string `json:"product_line"`
	Result      string `json:"result"`
	ByStaff     string `json:"by_staff"`
	ValidUntil  string `json:"valid_until"`
	Sealed      string `json:"sealed"`
}

// recordNote and recordTest are what the screen gets: the opened text, or
// unavailable when it could not be opened. The sealed text is never sent.
type recordNote struct {
	ID          int64  `json:"id"`
	CreatedAt   string `json:"created_at"`
	Date        string `json:"date"` // site-local day of CreatedAt
	ByRole      string `json:"by_role"`
	Body        string `json:"body"`
	Unavailable bool   `json:"unavailable,omitempty"`
}

type recordTest struct {
	ID          int64  `json:"id"`
	Service     string `json:"service"`
	TestedOn    string `json:"tested_on"`
	ProductLine string `json:"product_line"`
	Result      string `json:"result"`
	ByStaff     string `json:"by_staff"`
	ValidUntil  string `json:"valid_until"`
	Notes       string `json:"notes"`
	Unavailable bool   `json:"unavailable,omitempty"`
}

// serveClient is GET /admin/clients/{id}: the record with its visit history,
// and the notes and test notes opened one by one with the context of their own
// client. It is the only route that opens a sealed value, and each view is
// audited.
func serveClient(r sdk.HTTPRequest) sdk.HTTPResponse {
	u := deskUser(r.User)
	if u == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	set := loadSettings()
	var rec *struct {
		Client  map[string]any   `json:"client"`
		History []map[string]any `json:"history"`
		Notes   []recordNoteIn   `json:"notes"`
		Tests   []recordTestIn   `json:"tests"`
	}
	if err := dbJSON(clientRecordSQL, &rec, id, u.Role, int(set.TestValidDays)); err != nil {
		return unavailable()
	}
	if rec == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	notes := make([]recordNote, 0, len(rec.Notes))
	for _, n := range rec.Notes {
		body, opened := openClient(id, sealNote, n.Sealed)
		notes = append(notes, recordNote{ID: n.ID, CreatedAt: n.CreatedAt, Date: localDate(&n.CreatedAt, set.Loc), ByRole: n.ByRole, Body: body, Unavailable: !opened})
	}
	tests := make([]recordTest, 0, len(rec.Tests))
	for _, t := range rec.Tests {
		text, opened := openClient(id, sealTest, t.Sealed)
		tests = append(tests, recordTest{ID: t.ID, Service: t.Service, TestedOn: t.TestedOn, ProductLine: t.ProductLine, Result: t.Result,
			ByStaff: t.ByStaff, ValidUntil: t.ValidUntil, Notes: text, Unavailable: !opened})
	}
	if rec.History == nil {
		rec.History = []map[string]any{}
	}
	// Each visit also carries its site-local day.
	for _, h := range rec.History {
		if at, ok := h["starts_at"].(string); ok {
			h["date"] = localDate(&at, set.Loc)
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "client": rec.Client, "history": rec.History, "notes": notes, "tests": tests})
}
