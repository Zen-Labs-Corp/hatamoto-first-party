package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	maxSlugLen          = 60
	maxRetentionMonths  = 600
	maxValidMonths      = 60
	msgSlugTaken        = "That address is already used by another form."
	msgStarterReadOnly  = "This is a starter form. Copy it first."
	msgFormArchived     = "This form is archived."
	msgNoTitleLetters   = "Give the form a title with letters or digits."
	emptyDefinitionJSON = `{"version":1,"steps":[{"title":"About you","fields":[]}]}`
)

var slugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// slugify turns a title into a form address: lower-case letters and digits
// joined by single dashes, at most 60 characters. It may return "".
func slugify(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		} else {
			dash = true
		}
	}
	s := b.String()
	if len(s) > maxSlugLen {
		s = strings.TrimRight(s[:maxSlugLen], "-")
	}
	return s
}

// formColumns is the form row of a detail answer, as one jsonb object.
const formColumns = `'id', f.id, 'slug', f.slug, 'title', f.title, 'status', f.status, 'starter', f.starter,
 'retention_months', f.retention_months, 'valid_months', f.valid_months, 'short_form', f.short_form,
 'site_start', f.site_start, 'current_version', f.current_version, 'updated_at', f.updated_at`

const listFormsSQL = `SELECT jsonb_build_object(
 'forms', COALESCE((SELECT jsonb_agg(jsonb_build_object(` + formColumns + `,
     'draft_version', (SELECT v.version FROM pti_form_versions v WHERE v.form = f.id AND v.published_at IS NULL))
     ORDER BY f.updated_at DESC, f.id DESC)
   FROM (SELECT * FROM pti_forms WHERE NOT starter ORDER BY updated_at DESC, id DESC LIMIT 500) f), '[]'::jsonb),
 'starters', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', id, 'slug', slug, 'title', title, 'valid_months', valid_months)
     ORDER BY title, id) FROM pti_forms WHERE starter), '[]'::jsonb))`

const formDetailSQL = `SELECT (SELECT jsonb_build_object(` + formColumns + `,
 'draft', (SELECT v.definition FROM pti_form_versions v WHERE v.form = f.id AND v.published_at IS NULL),
 'live', (SELECT v.definition FROM pti_form_versions v WHERE v.form = f.id AND v.version = f.current_version AND v.published_at IS NOT NULL),
 'versions', COALESCE((SELECT jsonb_agg(jsonb_build_object('version', v.version, 'published_at', v.published_at) ORDER BY v.version DESC)
     FROM pti_form_versions v WHERE v.form = f.id AND v.published_at IS NOT NULL), '[]'::jsonb))
 FROM pti_forms f WHERE f.id = $1)`

// serveFormList is GET /admin/forms: the owner's forms and the starters.
func serveFormList(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !staffUser(r.User) {
		return forbidden()
	}
	_ = ensureStarters() // a failed seeding only leaves the starter list short
	var out map[string]any
	if err := dbJSON(listFormsSQL, &out); err != nil {
		return unavailable()
	}
	out["ok"] = true
	return jsonReply(http.StatusOK, out)
}

// loadFormDetail reads one form with its draft, live definition and versions.
// A nil map means there is no such form.
func loadFormDetail(id int64) (map[string]any, error) {
	var out map[string]any
	if err := dbJSON(formDetailSQL, &out, id); err != nil {
		return nil, err
	}
	if out != nil {
		out["ok"] = true
	}
	return out, nil
}

// serveFormGet is GET /admin/forms/{id}.
func serveFormGet(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !staffUser(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	return formDetailReply(id, http.StatusOK)
}

func formDetailReply(id int64, code int) sdk.HTTPResponse {
	out, err := loadFormDetail(id)
	if err != nil {
		return unavailable()
	}
	if out == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	return jsonReply(code, out)
}

// invalidReply is a 400 that lists every message, the first one as the error.
func invalidReply(msgs []string) sdk.HTTPResponse {
	return jsonReply(http.StatusBadRequest, map[string]any{"ok": false, "error": msgs[0], "errors": msgs})
}

// userName is the id stored in the "by" columns, cut to its limit.
func userName(u *sdk.HTTPUser) string {
	if u == nil {
		return ""
	}
	if len(u.ID) > 64 {
		return u.ID[:64]
	}
	return u.ID
}

// validateFormMeta checks the title and the address of a form.
func validateFormMeta(title, slug string) []string {
	var msgs []string
	if !runesBetween(title, 1, maxTitleRunes) {
		msgs = append(msgs, "The title needs 1 to 120 characters.")
	}
	if len(slug) > maxSlugLen || !slugRe.MatchString(slug) {
		msgs = append(msgs, "The address uses lower-case letters, digits and single dashes (at most 60 characters).")
	}
	return msgs
}

// serveFormCreate is POST /admin/forms: a draft form with an empty first step.
func serveFormCreate(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var in struct {
		Title string `json:"title"`
		Slug  string `json:"slug"`
	}
	if decodeBody(r, &in, maxBodyBytes) != "" {
		return failReply(http.StatusBadRequest, "bad request")
	}
	in.Title = strings.TrimSpace(in.Title)
	in.Slug = strings.TrimSpace(in.Slug)
	if in.Slug == "" {
		if in.Slug = slugify(in.Title); in.Slug == "" && in.Title != "" {
			return invalidReply([]string{msgNoTitleLetters})
		}
	}
	if msgs := validateFormMeta(in.Title, in.Slug); len(msgs) > 0 {
		return invalidReply(msgs)
	}
	var out struct {
		ID *int64 `json:"id"`
	}
	err := dbJSON(`WITH f AS (INSERT INTO pti_forms (slug, title) VALUES ($1, $2) ON CONFLICT (slug) DO NOTHING RETURNING id),
 v AS (INSERT INTO pti_form_versions (form, version, definition, "by") SELECT id, 1, $3::jsonb, $4 FROM f RETURNING form)
SELECT jsonb_build_object('id', (SELECT form FROM v))`, &out, in.Slug, in.Title, emptyDefinitionJSON, userName(r.User))
	if err != nil {
		return unavailable()
	}
	if out.ID == nil {
		return failReply(http.StatusConflict, msgSlugTaken)
	}
	return jsonReply(http.StatusCreated, map[string]any{"ok": true, "id": *out.ID})
}

// formPut is the body of PUT /admin/forms/{id}.
type formPut struct {
	Title           string          `json:"title"`
	Slug            string          `json:"slug"`
	RetentionMonths *int            `json:"retention_months"`
	ValidMonths     int             `json:"valid_months"`
	ShortForm       bool            `json:"short_form"`
	SiteStart       bool            `json:"site_start"`
	Definition      json.RawMessage `json:"definition"`
}

func (p formPut) validate() []string {
	msgs := validateFormMeta(strings.TrimSpace(p.Title), strings.TrimSpace(p.Slug))
	if p.RetentionMonths != nil && (*p.RetentionMonths < 1 || *p.RetentionMonths > maxRetentionMonths) {
		msgs = append(msgs, "Answers are kept for 1 to 600 months.")
	}
	if p.ValidMonths < 1 || p.ValidMonths > maxValidMonths {
		msgs = append(msgs, "A completed form counts for 1 to 60 months.")
	}
	return msgs
}

// serveFormPut is PUT /admin/forms/{id}: settings of the form and its draft
// definition. A published version is never changed; the draft row is the
// version after the current one.
func serveFormPut(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var in formPut
	if decodeBody(r, &in, maxFormBodyBytes) != "" {
		return failReply(http.StatusBadRequest, "bad request")
	}
	in.Title, in.Slug = strings.TrimSpace(in.Title), strings.TrimSpace(in.Slug)
	msgs := in.validate()
	def, err := decodeDefinition(in.Definition)
	if err != nil {
		msgs = append(msgs, err.Error())
	} else {
		msgs = append(msgs, validateDefinition(def, false, false)...)
	}
	if len(msgs) > 0 {
		return invalidReply(msgs)
	}
	var cur *struct {
		Starter bool   `json:"starter"`
		Status  string `json:"status"`
	}
	if err := dbJSON(`SELECT (SELECT jsonb_build_object('starter', starter, 'status', status) FROM pti_forms WHERE id = $1)`, &cur, id); err != nil {
		return unavailable()
	}
	switch {
	case cur == nil:
		return failReply(http.StatusNotFound, "not found")
	case cur.Starter:
		return failReply(http.StatusConflict, msgStarterReadOnly)
	case cur.Status == statusArchived:
		return failReply(http.StatusConflict, msgFormArchived)
	case cur.Status == statusLive && in.RetentionMonths == nil:
		return failReply(http.StatusConflict, "A live form needs a retention period.")
	}
	raw, err := json.Marshal(def)
	if err != nil {
		return failReply(http.StatusBadRequest, "bad request")
	}
	var out struct {
		Version *int `json:"version"`
	}
	err = dbJSON(`WITH f AS (UPDATE pti_forms SET title = $2, slug = $3, retention_months = $4, valid_months = $5,
   short_form = $6, site_start = $7, updated_at = now()
   WHERE id = $1 AND NOT starter AND status <> 'archived' RETURNING id, current_version),
 v AS (INSERT INTO pti_form_versions (form, version, definition, "by") SELECT id, current_version + 1, $8::jsonb, $9 FROM f
   ON CONFLICT (form, version) DO UPDATE SET definition = EXCLUDED.definition, "by" = EXCLUDED."by", updated_at = now()
   WHERE pti_form_versions.published_at IS NULL RETURNING version)
SELECT jsonb_build_object('version', (SELECT version FROM v))`, &out,
		id, in.Title, in.Slug, in.RetentionMonths, in.ValidMonths, in.ShortForm, in.SiteStart, string(raw), userName(r.User))
	if err != nil {
		if isUniqueViolation(err, "pti_forms_slug_key") {
			return failReply(http.StatusConflict, msgSlugTaken)
		}
		return unavailable()
	}
	if out.Version == nil {
		return failReply(http.StatusConflict, "The form changed. Reload it and try again.")
	}
	return formDetailReply(id, http.StatusOK)
}
