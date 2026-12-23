package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

// $1 response id, $2 user id, $3 now, $4 action ('open' or 'print'). Writes the
// log row first, in the same statement, and only for a submitted response, so
// no answer is opened without a row. null when there is none.
const sqlLoggedResponse = `WITH ok AS (SELECT id FROM pti_responses WHERE id = $1::bigint AND status IN ('done', 'reviewed')),
 l AS (INSERT INTO pti_access_log (user_id, response_id, action, at) SELECT $2, id, $4, $3::timestamptz FROM ok RETURNING at)
SELECT coalesce((SELECT jsonb_build_object(
  'id', r.id, 'person', r.person, 'name', p.name, 'form', f.title, 'form_version', r.form_version,
  'status', r.status, 'kind', r.kind, 'source', r.source, 'booking_ref', r.booking_ref, 'flags', r.flags,
  'appointment_at', r.appointment_at, 'submitted_at', r.submitted_at, 'reviewed_by', r.reviewed_by, 'reviewed_at', r.reviewed_at,
  'definition', v.definition, 'opened_at', (SELECT at FROM l),
  'saved', coalesce((SELECT jsonb_object_agg(s.step::text, s.sealed) FROM pti_response_steps s WHERE s.response = r.id), '{}'::jsonb),
  'consents', coalesce((SELECT jsonb_agg(jsonb_build_object('key', c.text_key, 'version', c.version, 'title', coalesce(t.title, c.text_key),
     'typed_name', c.typed_name, 'signer', c.signer, 'guardian_name', c.guardian_name, 'signed_at', c.signed_at, 'marketing', c.marketing) ORDER BY c.text_key)
     FROM pti_consents c LEFT JOIN pti_consent_texts t ON t.key = c.text_key AND t.version = c.version WHERE c.response = r.id), '[]'::jsonb))
 FROM pti_responses r JOIN pti_people p ON p.id = r.person JOIN pti_forms f ON f.id = r.form
 JOIN pti_form_versions v ON v.form = r.form AND v.version = r.form_version
 WHERE r.id IN (SELECT id FROM ok)), 'null'::jsonb)`

// consentView is one consent signed with a response.
type consentView struct {
	Key          string    `json:"key"`
	Version      int       `json:"version"`
	Title        string    `json:"title"`
	TypedName    string    `json:"typed_name"`
	Signer       string    `json:"signer"`
	GuardianName string    `json:"guardian_name"`
	SignedAt     time.Time `json:"signed_at"`
	Marketing    bool      `json:"marketing"`
}

// responseRecord is what sqlLoggedResponse returns: the response row, its
// definition and the sealed steps (never sent to the page).
type responseRecord struct {
	ID            int64          `json:"id"`
	Person        int64          `json:"person"`
	Name          string         `json:"name"`
	Form          string         `json:"form"`
	FormVersion   int            `json:"form_version"`
	Status        string         `json:"status"`
	Kind          string         `json:"kind"`
	Source        string         `json:"source"`
	BookingRef    string         `json:"booking_ref"`
	Flags         int            `json:"flags"`
	AppointmentAt *time.Time     `json:"appointment_at"`
	SubmittedAt   *time.Time     `json:"submitted_at"`
	ReviewedBy    *string        `json:"reviewed_by"`
	ReviewedAt    *time.Time     `json:"reviewed_at"`
	OpenedAt      time.Time      `json:"opened_at"`
	Def           definition     `json:"definition"`
	Saved         map[int]string `json:"saved"`
	Consents      []consentView  `json:"consents"`
}

// loadLogged writes the access log row for action and loads the response in
// one statement. It returns nil, nil when the response is absent or still a
// draft (the caller answers 404; nothing was logged).
func loadLogged(id int64, u *sdk.HTTPUser, action string) (*responseRecord, error) {
	var rec *responseRecord
	if err := dbJSON(sqlLoggedResponse, &rec, id, u.ID, now().UTC().Format(time.RFC3339Nano), action); err != nil {
		return nil, err
	}
	return rec, nil
}

// serveResponseOpen opens one submitted response for a reader. The log row is
// written before any answer is opened.
func serveResponseOpen(r sdk.HTTPRequest) sdk.HTTPResponse {
	if res, ok := readerGate(r.User); !ok {
		return res
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	rec, err := loadLogged(id, r.User, "open")
	if err != nil {
		logLine("open failed code=" + hostCode(err))
		return unavailable()
	}
	if rec == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	opened, bad := openSteps(rec.ID, rec.Saved)
	loc := siteLocation()
	view := map[string]any{
		"ok": true, "id": rec.ID, "person": rec.Person, "name": rec.Name, "form": rec.Form, "form_version": rec.FormVersion,
		"status": rec.Status, "kind": rec.Kind, "source": rec.Source, "booking_ref": rec.BookingRef, "flags": rec.Flags,
		"appointment_at": rec.AppointmentAt, "submitted_at": rec.SubmittedAt, "reviewed_by": rec.ReviewedBy, "reviewed_at": rec.ReviewedAt,
		"consents": rec.Consents, "steps": answerSteps(rec.Def, opened), "birth_date": birthDateOf(rec.Def, opened),
		"unreadable": bad, "appointment_text": "", "opened_text": rec.OpenedAt.In(loc).Format("15:04"), "user_id": r.User.ID,
	}
	if rec.AppointmentAt != nil {
		view["appointment_text"] = whenText(*rec.AppointmentAt, loc)
	}
	return jsonReply(http.StatusOK, view)
}

// $1 response id, $2 user id, $3 now. Keeps the first reviewer; logs 'review';
// null when the response is not submitted.
const sqlReview = `WITH u AS (UPDATE pti_responses SET status = 'reviewed',
   reviewed_by = CASE WHEN status = 'reviewed' THEN reviewed_by ELSE $2 END,
   reviewed_at = CASE WHEN status = 'reviewed' THEN reviewed_at ELSE $3::timestamptz END
  WHERE id = $1::bigint AND status IN ('done', 'reviewed') RETURNING id, reviewed_by, reviewed_at),
 l AS (INSERT INTO pti_access_log (user_id, response_id, action, at) SELECT $2, id, 'review', $3::timestamptz FROM u RETURNING 1)
SELECT coalesce((SELECT jsonb_build_object('ok', true, 'reviewed_by', reviewed_by, 'reviewed_at', reviewed_at) FROM u), 'null'::jsonb)`

// serveResponseReviewed marks a response reviewed for a reader. The first
// reviewer stays.
func serveResponseReviewed(r sdk.HTTPRequest) sdk.HTTPResponse {
	if res, ok := readerGate(r.User); !ok {
		return res
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var res map[string]any
	if err := dbJSON(sqlReview, &res, id, r.User.ID, now().UTC().Format(time.RFC3339Nano)); err != nil {
		logLine("review failed code=" + hostCode(err))
		return unavailable()
	}
	if res == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	return jsonReply(http.StatusOK, res)
}
