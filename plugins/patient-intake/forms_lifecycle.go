package main

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	msgStarterNoPublish = "This is a starter form. Copy it first, then publish the copy."
	msgNeedRetention    = "Set how long answers are kept before this form can go live."
	msgNothingToPublish = "Nothing new to publish."
	msgFillBlanks       = "Replace every [ ] blank in those texts and save them before publishing."
	msgFormHasAnswers   = "This form has answers. Archive it instead."
	msgCopyAddress      = "There is no free address for the copy. Rename one of the earlier copies first."
	maxCopyTries        = 5
)

// formState is what the lifecycle routes read before they act.
type formState struct {
	Title           string          `json:"title"`
	Slug            string          `json:"slug"`
	Starter         bool            `json:"starter"`
	Status          string          `json:"status"`
	RetentionMonths *int            `json:"retention_months"`
	ValidMonths     int             `json:"valid_months"`
	ShortForm       bool            `json:"short_form"`
	SiteStart       bool            `json:"site_start"`
	Draft           json.RawMessage `json:"draft"`
	Live            json.RawMessage `json:"live"`
}

const formStateSQL = `SELECT (SELECT jsonb_build_object('title', f.title, 'slug', f.slug, 'starter', f.starter, 'status', f.status,
 'retention_months', f.retention_months, 'valid_months', f.valid_months, 'short_form', f.short_form, 'site_start', f.site_start,
 'draft', (SELECT v.definition FROM pti_form_versions v WHERE v.form = f.id AND v.published_at IS NULL),
 'live', (SELECT v.definition FROM pti_form_versions v WHERE v.form = f.id AND v.version = f.current_version AND v.published_at IS NOT NULL))
 FROM pti_forms f WHERE f.id = $1)`

// loadFormState reads a form; nil means there is no such form.
func loadFormState(id int64) (*formState, error) {
	var st *formState
	if err := dbJSON(formStateSQL, &st, id); err != nil {
		return nil, err
	}
	return st, nil
}

// present reports whether a nullable JSON column held a value.
func present(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" }

// lifecycleStart is the start every lifecycle route shares: owner only, a
// valid id, no body.
func lifecycleStart(r sdk.HTTPRequest) (int64, *sdk.HTTPResponse) {
	if !ownerOnly(r.User) {
		res := forbidden()
		return 0, &res
	}
	id, ok := pathID(r)
	if !ok {
		res := failReply(http.StatusNotFound, "not found")
		return 0, &res
	}
	return id, nil
}

// copyTitle is the title of a copy, cut to the title limit.
func copyTitle(title string) string {
	const suffix = " (copy)"
	if r := []rune(title); len(r) > maxTitleRunes-utf8.RuneCountInString(suffix) {
		title = string(r[:maxTitleRunes-utf8.RuneCountInString(suffix)])
	}
	return title + suffix
}

// copySlug is the address of copy number n of slug: "-copy", "-copy-2", ...
func copySlug(slug string, n int) string {
	suffix := "-copy"
	if n > 1 {
		suffix += "-" + strconv.Itoa(n)
	}
	if len(slug) > maxSlugLen-len(suffix) {
		slug = strings.TrimRight(slug[:maxSlugLen-len(suffix)], "-")
	}
	return slug + suffix
}

const cloneSQL = `WITH f AS (INSERT INTO pti_forms (slug, title, valid_months, short_form, site_start)
   VALUES ($1, $2, $3, $4, $5) ON CONFLICT (slug) DO NOTHING RETURNING id),
 v AS (INSERT INTO pti_form_versions (form, version, definition, "by") SELECT id, 1, $6::jsonb, $7 FROM f RETURNING form)
SELECT jsonb_build_object('id', (SELECT form FROM v))`

// serveFormClone is POST /admin/forms/{id}/clone: a new draft form from the
// draft (else the live version) of the source, without pinned consent
// versions and without a retention period.
func serveFormClone(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, refused := lifecycleStart(r)
	if refused != nil {
		return *refused
	}
	src, err := loadFormState(id)
	if err != nil {
		return unavailable()
	}
	if src == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	raw := src.Draft
	if !present(raw) {
		raw = src.Live
	}
	def, err := decodeDefinition(raw)
	if err != nil {
		return unavailable()
	}
	stripped, err := json.Marshal(stripPins(def))
	if err != nil {
		return unavailable()
	}
	for n := 1; n <= maxCopyTries; n++ {
		var out struct {
			ID *int64 `json:"id"`
		}
		err := dbJSON(cloneSQL, &out, copySlug(src.Slug, n), copyTitle(src.Title), src.ValidMonths,
			src.ShortForm, src.SiteStart, string(stripped), userName(r.User))
		if err != nil {
			return unavailable()
		}
		if out.ID != nil {
			return jsonReply(http.StatusCreated, map[string]any{"ok": true, "id": *out.ID})
		}
	}
	return failReply(http.StatusConflict, msgCopyAddress)
}

const publishSQL = `WITH v AS (UPDATE pti_form_versions SET published_at = now(), "by" = $2, definition = $3::jsonb
   WHERE form = $1 AND published_at IS NULL
     AND EXISTS (SELECT 1 FROM pti_forms g WHERE g.id = $1 AND NOT g.starter AND g.status <> 'archived' AND g.retention_months IS NOT NULL)
   RETURNING version),
 u AS (UPDATE pti_forms f SET status = 'live', current_version = v.version, updated_at = now() FROM v
   WHERE f.id = $1 AND NOT f.starter AND f.status <> 'archived' AND f.retention_months IS NOT NULL RETURNING f.current_version)
SELECT jsonb_build_object('version', (SELECT current_version FROM u))`

const blanksSQL = `SELECT jsonb_build_object('keys', COALESCE((SELECT jsonb_agg(t.key ORDER BY t.key) FROM pti_consent_texts t
 WHERE (t.key, t.version) IN (SELECT p.key, p.value::int FROM jsonb_each_text($1::jsonb) p) AND lower(t.body) ~ $2), '[]'::jsonb))`

// blankPattern matches, in a lower-cased text, the blanks of the starter
// texts: a bracket opening a clinic-name or question placeholder. Other
// brackets, like a citation "[s. 45]", are the owner's text.
const blankPattern = `\[(your clinic name\]|anything else|before you publish|how[ ?]|say |what |who )`

// consentBlanks lists the pinned texts that still hold a starter blank.
func consentBlanks(pins map[string]int) ([]string, error) {
	raw, err := json.Marshal(pins)
	if err != nil {
		return nil, err
	}
	var out struct {
		Keys []string `json:"keys"`
	}
	if err := dbJSON(blanksSQL, &out, string(raw), blankPattern); err != nil {
		return nil, err
	}
	return out.Keys, nil
}

// serveFormPublish is POST /admin/forms/{id}/publish: the draft becomes the
// next live version, with the consent text versions it uses pinned. A starter,
// an archived form, a form without a retention period and a draft whose
// consent texts still hold a starter blank are refused.
func serveFormPublish(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, refused := lifecycleStart(r)
	if refused != nil {
		return *refused
	}
	st, err := loadFormState(id)
	if err != nil {
		return unavailable()
	}
	switch {
	case st == nil:
		return failReply(http.StatusNotFound, "not found")
	case st.Starter:
		return failReply(http.StatusConflict, msgStarterNoPublish)
	case st.Status == statusArchived:
		return failReply(http.StatusConflict, msgFormArchived)
	case st.RetentionMonths == nil:
		return failReply(http.StatusConflict, msgNeedRetention)
	case !present(st.Draft):
		return failReply(http.StatusConflict, msgNothingToPublish)
	}
	def, err := decodeDefinition(st.Draft)
	if err != nil {
		return unavailable()
	}
	if msgs := validateDefinition(def, true, false); len(msgs) > 0 {
		return invalidReply(msgs)
	}
	latest, err := latestConsentVersions(consentKeys(def))
	if err != nil {
		return unavailable()
	}
	pinned, msgs := pinConsents(def, latest)
	if len(msgs) > 0 {
		return jsonReply(http.StatusConflict, map[string]any{"ok": false, "error": msgs[0], "errors": msgs})
	}
	blanks, err := consentBlanks(latest)
	if err != nil {
		return unavailable()
	}
	if len(blanks) > 0 {
		sort.Strings(blanks)
		msgs := []string{}
		for _, k := range blanks {
			msgs = append(msgs, "consent text "+k+" still has blanks.")
		}
		msgs = append(msgs, msgFillBlanks)
		return jsonReply(http.StatusConflict, map[string]any{"ok": false, "error": msgs[0], "errors": msgs})
	}
	raw, err := json.Marshal(pinned)
	if err != nil {
		return unavailable()
	}
	var out struct {
		Version *int `json:"version"`
	}
	if err := dbJSON(publishSQL, &out, id, userName(r.User), string(raw)); err != nil {
		return unavailable()
	}
	if out.Version == nil {
		return failReply(http.StatusConflict, "The form changed. Reload it and try again.")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "version": *out.Version, "warnings": []string{}})
}

// serveFormArchive is POST /admin/forms/{id}/archive: the form stops being
// offered; its versions and answers stay. Archiving twice is fine.
func serveFormArchive(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, refused := lifecycleStart(r)
	if refused != nil {
		return *refused
	}
	n, err := dbExecN(`UPDATE pti_forms SET status = 'archived', updated_at = now() WHERE id = $1 AND NOT starter AND status <> 'archived'`, id)
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		st, err := loadFormState(id)
		switch {
		case err != nil:
			return unavailable()
		case st == nil:
			return failReply(http.StatusNotFound, "not found")
		case st.Starter:
			return failReply(http.StatusConflict, "This is a starter form. It cannot be archived.")
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// serveFormDelete is DELETE /admin/forms/{id}: only a form nobody has filled
// in. The foreign key from the answers is the backstop.
func serveFormDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, refused := lifecycleStart(r)
	if refused != nil {
		return *refused
	}
	n, err := dbExecN(`DELETE FROM pti_forms f WHERE f.id = $1 AND NOT f.starter AND NOT EXISTS (SELECT 1 FROM pti_responses WHERE form = f.id)`, id)
	if err != nil {
		if isForeignKeyViolation(err) {
			return failReply(http.StatusConflict, msgFormHasAnswers)
		}
		return unavailable()
	}
	if n == 0 {
		st, err := loadFormState(id)
		switch {
		case err != nil:
			return unavailable()
		case st == nil:
			return failReply(http.StatusNotFound, "not found")
		case st.Starter:
			return failReply(http.StatusConflict, "This is a starter form. It cannot be deleted.")
		}
		return failReply(http.StatusConflict, msgFormHasAnswers)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
