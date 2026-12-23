package main

import (
	"errors"
	"time"

	"hatamoto.dev/sdk"
)

// The statements of the form flow. Each is one host call; the comment above
// each names its $n. A token is never stored or passed on, only its hash.

// flow is a response with everything the form pages need: the person, the
// form version it was started on and the sealed steps saved so far.
type flow struct {
	Response        int64          `json:"response"`
	Person          int64          `json:"person"`
	Form            int64          `json:"form"`
	FormVersion     int            `json:"form_version"`
	Status          string         `json:"status"`
	Source          string         `json:"source"`
	Slug            string         `json:"slug"`
	Def             definition     `json:"definition"`
	Title           string         `json:"title"`
	PersonName      string         `json:"person_name"`
	PersonEmail     string         `json:"person_email"`
	StaffName       string         `json:"staff_name"`
	AppointmentAt   *time.Time     `json:"appointment_at"`
	DraftUntil      *time.Time     `json:"draft_until"`
	LinkExpires     *time.Time     `json:"link_expires"`
	RetentionMonths int            `json:"retention_months"`
	ShortForm       bool           `json:"short_form"`
	ValidMonths     int            `json:"valid_months"`
	Saved           map[int]string `json:"saved"` // step -> sealed answers
}

// logLine writes one warn line to the host log. Callers pass ids and codes
// only, never an answer, a token or a host error text.
func logLine(msg string) {
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": msg}, nil)
}

// hostCode is the host error code of err, "error" for anything else.
func hostCode(err error) string {
	var he *sdk.HostError
	if errors.As(err, &he) {
		return string(he.Code)
	}
	return "error"
}

// $1 token hash. One jsonb cell: the response behind the link, or null.
const sqlFlowByToken = `SELECT coalesce((SELECT jsonb_build_object(
  'response', r.id, 'person', r.person, 'form', r.form, 'form_version', r.form_version, 'status', r.status, 'source', r.source,
  'slug', f.slug, 'definition', v.definition, 'title', f.title,
  'person_name', p.name, 'person_email', p.email, 'staff_name', r.staff_name,
  'appointment_at', r.appointment_at, 'draft_until', r.draft_until, 'link_expires', l.expires_at,
  'retention_months', coalesce(f.retention_months, 0),
  'saved', coalesce((SELECT jsonb_object_agg(s.step::text, s.sealed) FROM pti_response_steps s WHERE s.response = r.id), '{}'::jsonb))
 FROM pti_links l
 JOIN pti_responses r ON r.id = l.response
 JOIN pti_people p ON p.id = r.person
 JOIN pti_forms f ON f.id = r.form
 JOIN pti_form_versions v ON v.form = r.form AND v.version = r.form_version
 WHERE l.token_hash = $1), 'null'::jsonb)`

// flowByToken finds the response a token opens. It returns nil, nil for a
// malformed or unknown token.
func flowByToken(tok string) (*flow, error) {
	if !tokenRe.MatchString(tok) {
		return nil, nil
	}
	var f *flow
	if err := dbJSON(sqlFlowByToken, &f, tokenHash(tok)); err != nil {
		return nil, err
	}
	return f, nil
}

// $1 form slug. One jsonb cell: the live site-start form at its current
// version (no response yet), or null.
const sqlLiveSiteForm = `SELECT coalesce((SELECT jsonb_build_object(
  'form', f.id, 'form_version', f.current_version, 'status', f.status, 'slug', f.slug,
  'definition', v.definition, 'title', f.title, 'retention_months', coalesce(f.retention_months, 0))
 FROM pti_forms f
 JOIN pti_form_versions v ON v.form = f.id AND v.version = f.current_version
 WHERE f.slug = $1 AND f.status = 'live' AND f.site_start AND f.current_version >= 1), 'null'::jsonb)`

// liveSiteForm returns the live form a site start may open, with no response
// yet. It returns nil, nil when there is none.
func liveSiteForm(slug string) (*flow, error) {
	var f *flow
	if err := dbJSON(sqlLiveSiteForm, &f, slug); err != nil {
		return nil, err
	}
	return f, nil
}

// $1 now. One jsonb cell: how many site starts began in the last hour.
const sqlSiteStarts = `SELECT jsonb_build_object('n', count(*)) FROM pti_responses
 WHERE source = 'site' AND created_at > $1::timestamptz - interval '1 hour'`

// siteStartsLastHour counts the responses started from the site in the hour
// before now (D18).
func siteStartsLastHour(at time.Time) (int64, error) {
	var res struct {
		N int64 `json:"n"`
	}
	err := dbJSON(sqlSiteStarts, &res, at.UTC().Format(time.RFC3339))
	return res.N, err
}

// $1 form, $2 form version, $3 name, $4 token hash, $5 draft and link expiry.
// One statement creates the person, the response and its link.
const sqlCreateSiteDraft = `WITH p AS (
  INSERT INTO pti_people (name) VALUES ($3::text) RETURNING id),
 r AS (
  INSERT INTO pti_responses (person, form, form_version, kind, status, source, draft_until)
  SELECT p.id, $1::bigint, $2::int, 'full', 'started', 'site', $5::timestamptz FROM p RETURNING id, person),
 l AS (
  INSERT INTO pti_links (token_hash, response, kind, expires_at)
  SELECT $4::text, r.id, 'site', $5::timestamptz FROM r RETURNING id)
SELECT jsonb_build_object('response', r.id, 'person', r.person) FROM r, l`

// createSiteDraft starts a response for a new person from the site: the
// person, the response and one link in one statement. The token hash is the
// only trace of the token.
func createSiteDraft(formID int64, version int, name, tokHash string, at time.Time) (respID, personID int64, err error) {
	var res struct {
		Response int64 `json:"response"`
		Person   int64 `json:"person"`
	}
	until := at.Add(draftDays * 24 * time.Hour).UTC().Format(time.RFC3339)
	if err := dbJSON(sqlCreateSiteDraft, &res, formID, version, name, tokHash, until); err != nil {
		return 0, 0, err
	}
	return res.Response, res.Person, nil
}

// $1 response, $2 step, $3 new expiry, $4 sealed, $5 saved at. The response
// must still be started; then the step is upserted and the link moved.
const sqlSaveStep = `WITH r AS (
  UPDATE pti_responses SET draft_until = greatest(draft_until, $3::timestamptz) WHERE id = $1::bigint AND status = 'started' RETURNING id),
 s AS (
  INSERT INTO pti_response_steps (response, step, sealed, saved_at)
  SELECT r.id, $2::int, $4::text, $5::timestamptz FROM r
  ON CONFLICT (response, step) DO UPDATE SET sealed = EXCLUDED.sealed, saved_at = EXCLUDED.saved_at RETURNING response),
 l AS (
  UPDATE pti_links SET expires_at = greatest(expires_at, $3::timestamptz) WHERE response IN (SELECT id FROM r) RETURNING id)
SELECT jsonb_build_object('ok', EXISTS (SELECT 1 FROM r), 'steps', (SELECT count(*) FROM s), 'links', (SELECT count(*) FROM l))`

// $1 response, $2 step, $3 new expiry. A step without an answer is not kept,
// so its row goes (an empty value is not sealed).
const sqlClearStep = `WITH r AS (
  UPDATE pti_responses SET draft_until = greatest(draft_until, $3::timestamptz) WHERE id = $1::bigint AND status = 'started' RETURNING id),
 s AS (
  DELETE FROM pti_response_steps WHERE response IN (SELECT id FROM r) AND step = $2::int RETURNING response),
 l AS (
  UPDATE pti_links SET expires_at = greatest(expires_at, $3::timestamptz) WHERE response IN (SELECT id FROM r) RETURNING id)
SELECT jsonb_build_object('ok', EXISTS (SELECT 1 FROM r), 'steps', (SELECT count(*) FROM s), 'links', (SELECT count(*) FROM l))`

// saveStep stores one sealed step of a started response and moves the draft
// and link expiry to seven days after at, never earlier than they already are
// (a sent link keeps its 14 days). It returns false, and writes
// nothing, when the response is not started. An empty sealed value deletes
// the step row.
func saveStep(respID int64, step int, sealed string, at time.Time) (bool, error) {
	var res struct {
		OK bool `json:"ok"`
	}
	until := at.Add(draftDays * 24 * time.Hour).UTC().Format(time.RFC3339)
	var err error
	if sealed == "" {
		err = dbJSON(sqlClearStep, &res, respID, step, until)
	} else {
		err = dbJSON(sqlSaveStep, &res, respID, step, until, sealed, at.UTC().Format(time.RFC3339))
	}
	if err != nil {
		return false, err
	}
	return res.OK, nil
}

// $1 person, $2 email, $3 email key, $4 birth key. An empty value keeps what
// the row has.
const sqlSetPersonKeys = `UPDATE pti_people SET
  email = CASE WHEN $2::text <> '' THEN $2::text ELSE email END,
  email_key = CASE WHEN $3::text <> '' THEN $3::text ELSE email_key END,
  birth_key = CASE WHEN $4::text <> '' THEN $4::text ELSE birth_key END
 WHERE id = $1::bigint`

// setPersonKeys stores the email and the matching keys of a person; only
// non-empty values overwrite.
func setPersonKeys(personID int64, email, emailKey, birthKey string) error {
	return dbExec(sqlSetPersonKeys, personID, email, emailKey, birthKey)
}
