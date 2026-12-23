package main

import (
	"strings"
	"time"
)

// $1 form slug. One jsonb cell: the live form at its current version, or
// null. Unlike a site start it needs no site_start flag: a booking link may
// open any live form.
const sqlLiveForm = `SELECT coalesce((SELECT jsonb_build_object(
  'form', f.id, 'form_version', f.current_version, 'status', f.status, 'slug', f.slug,
  'definition', v.definition, 'title', f.title, 'retention_months', coalesce(f.retention_months, 0),
  'short_form', f.short_form, 'valid_months', f.valid_months)
 FROM pti_forms f
 JOIN pti_form_versions v ON v.form = f.id AND v.version = f.current_version
 WHERE f.slug = $1 AND f.status = 'live' AND f.current_version >= 1), 'null'::jsonb)`

// liveForm returns the live form a link may open, with no response yet. It
// returns nil, nil when there is none.
func liveForm(slug string) (*flow, error) {
	var f *flow
	if err := dbJSON(sqlLiveForm, &f, slug); err != nil {
		return nil, err
	}
	return f, nil
}

// normName is a name for matching: lower case, single spaces, trimmed.
func normName(n string) string {
	return strings.ToLower(strings.Join(strings.Fields(n), " "))
}

// linkStart is what opening a booking link needs: the form and version, the
// booking as the link states it, the matching keys, the hash of the token to
// mint and the time of the open.
type linkStart struct {
	Form     int64
	Version  int
	Ref      string
	Name     string
	Email    string
	EmailKey string
	BirthKey string
	NameNorm string
	Staff    string
	At       time.Time // the appointment
	TokHash  string
	Now      time.Time
}

// $1 form, $2 form version, $3 booking ref, $4 name, $5 email, $6 email key,
// $7 birth key, $8 normalised name, $9 staff name, $10 appointment, $11 token
// hash, $12 now. old is the response already made for (ref, form); m the
// returning person (email key plus birth key when both are known, else email
// key plus normalised name); np a new person when neither exists; r the new
// response. One link is always added: until the draft ends for a started
// response, for one day for a finished one. One jsonb cell: response, status.
const sqlOpenBooking = `WITH old AS (
  SELECT id, status, draft_until FROM pti_responses WHERE booking_ref = $3::text AND form = $1::bigint),
 m AS (
  SELECT id FROM pti_people WHERE $6::text <> '' AND email_key = $6::text
   AND (CASE WHEN $7::text <> '' AND birth_key <> '' THEN birth_key = $7::text
        ELSE lower(regexp_replace(btrim(name), '\s+', ' ', 'g')) = $8::text END)
   ORDER BY last_seen_at DESC LIMIT 1),
 np AS (
  INSERT INTO pti_people (name, email, email_key, birth_key)
  SELECT $4::text, $5::text, $6::text, $7::text
   WHERE NOT EXISTS (SELECT 1 FROM old) AND NOT EXISTS (SELECT 1 FROM m) RETURNING id),
 r AS (
  INSERT INTO pti_responses (person, form, form_version, kind, status, source, booking_ref, appointment_at, staff_name, draft_until)
  SELECT coalesce((SELECT id FROM m), (SELECT id FROM np)), $1::bigint, $2::int, 'full', 'started', 'booking', $3::text,
   $10::timestamptz, $9::text, $12::timestamptz + interval '7 days'
   WHERE NOT EXISTS (SELECT 1 FROM old) RETURNING id, status, draft_until),
 tgt AS (
  SELECT id, status, draft_until FROM old UNION ALL SELECT id, status, draft_until FROM r),
 l AS (
  INSERT INTO pti_links (token_hash, response, kind, expires_at)
  SELECT $11::text, tgt.id, 'booking',
   CASE WHEN tgt.status = 'started' THEN coalesce(tgt.draft_until, $12::timestamptz + interval '7 days')
        ELSE $12::timestamptz + interval '1 day' END FROM tgt RETURNING id),
 up AS (
  UPDATE pti_people SET last_seen_at = $12::timestamptz,
   birth_key = CASE WHEN birth_key = '' THEN $7::text ELSE birth_key END
   WHERE id IN (SELECT id FROM m) RETURNING id)
SELECT jsonb_build_object('response', tgt.id, 'status', tgt.status) FROM tgt, l`

// openBookingResponse finds the response of (ref, form) or creates the person
// and the response, and always adds one booking link for the token hash. A
// second open racing the first re-reads once and then finds the response.
func openBookingResponse(s linkStart) (resp int64, status string, err error) {
	var res struct {
		Response int64  `json:"response"`
		Status   string `json:"status"`
	}
	at := s.At.UTC().Format(time.RFC3339)
	nowS := s.Now.UTC().Format(time.RFC3339)
	for try := 0; try < 2; try++ {
		err = dbJSON(sqlOpenBooking, &res, s.Form, s.Version, s.Ref, s.Name, s.Email, s.EmailKey, s.BirthKey,
			s.NameNorm, s.Staff, at, s.TokHash, nowS)
		if err == nil || !isUniqueViolation(err, "pti_responses_booking_idx") {
			break
		}
	}
	if err != nil {
		return 0, "", err
	}
	return res.Response, res.Status, nil
}
