package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// Consent texts are versioned: an edit adds a row, old versions stay so a
// form published earlier still shows the text it was published with.

const (
	maxConsentBodyBytes = 32 << 10
	maxConsentBodyRunes = 20000
	consentPK           = "pti_consent_texts_pkey"
)

const listConsentSQL = `SELECT jsonb_build_object('texts', COALESCE((SELECT jsonb_agg(jsonb_build_object(
   'key', t.key, 'version', t.version, 'title', t.title, 'body', t.body, 'created_at', t.created_at,
   'versions', (SELECT count(*) FROM pti_consent_texts a WHERE a.key = t.key)) ORDER BY t.key)
 FROM (SELECT DISTINCT ON (key) * FROM pti_consent_texts ORDER BY key, version DESC) t), '[]'::jsonb))`

const consentVersionsSQL = `SELECT jsonb_build_object('key', $1::text, 'versions', COALESCE((SELECT jsonb_agg(jsonb_build_object(
   'version', version, 'title', title, 'body', body, 'created_at', created_at, 'by', "by") ORDER BY version DESC)
 FROM pti_consent_texts WHERE key = $1), '[]'::jsonb))`

const addConsentSQL = `WITH i AS (
 INSERT INTO pti_consent_texts (key, version, title, body, "by")
 SELECT $1, COALESCE(MAX(version), 0) + 1, $2, $3, $4 FROM pti_consent_texts WHERE key = $1 RETURNING version)
SELECT jsonb_build_object('version', (SELECT version FROM i))`

const latestConsentSQL = `SELECT jsonb_build_object('v', COALESCE((SELECT jsonb_object_agg(key, v)
 FROM (SELECT key, max(version) AS v FROM pti_consent_texts
   WHERE key IN (SELECT jsonb_array_elements_text($1::jsonb)) GROUP BY key) m), '{}'::jsonb))`

// serveConsentList is GET /admin/consent-texts: the latest version of every
// text, or with ?key= every version of one text, newest first.
func serveConsentList(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	_ = ensureStarters() // a failed seeding only leaves the list short
	if vals := r.Query["key"]; len(vals) > 0 {
		key := vals[0]
		if !consentKeyRe.MatchString(key) {
			return failReply(http.StatusNotFound, "not found")
		}
		var out struct {
			Key      string            `json:"key"`
			Versions []json.RawMessage `json:"versions"`
		}
		if err := dbJSON(consentVersionsSQL, &out, key); err != nil {
			return unavailable()
		}
		if len(out.Versions) == 0 {
			return failReply(http.StatusNotFound, "not found")
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "key": out.Key, "versions": out.Versions})
	}
	var out map[string]any
	if err := dbJSON(listConsentSQL, &out); err != nil {
		return unavailable()
	}
	out["ok"] = true
	return jsonReply(http.StatusOK, out)
}

// serveConsentAdd is POST /admin/consent-texts: a new version of a text.
func serveConsentAdd(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var in struct {
		Key   string `json:"key"`
		Title string `json:"title"`
		Body  string `json:"body"`
	}
	if decodeBody(r, &in, maxConsentBodyBytes) != "" {
		return failReply(http.StatusBadRequest, "bad request")
	}
	in.Title, in.Body = strings.TrimSpace(in.Title), strings.TrimSpace(in.Body)
	var msgs []string
	if !consentKeyRe.MatchString(in.Key) {
		msgs = append(msgs, "The key uses lower-case letters, digits and dashes, starting with a letter (at most 40).")
	}
	if !runesBetween(in.Title, 1, maxTitleRunes) {
		msgs = append(msgs, "The title needs 1 to 120 characters.")
	}
	if in.Body == "" || utf8.RuneCountInString(in.Body) > maxConsentBodyRunes {
		msgs = append(msgs, "The text needs 1 to 20000 characters.")
	}
	if len(msgs) > 0 {
		return invalidReply(msgs)
	}
	// Two owners saving at once can pick the same number: the second one fails
	// on the primary key and tries again with the next number.
	for attempt := 0; attempt < 2; attempt++ {
		var out struct {
			Version *int `json:"version"`
		}
		err := dbJSON(addConsentSQL, &out, in.Key, in.Title, in.Body, userName(r.User))
		switch {
		case err == nil && out.Version != nil:
			return jsonReply(http.StatusCreated, map[string]any{"ok": true, "key": in.Key, "version": *out.Version})
		case err != nil && !isUniqueViolation(err, consentPK):
			return unavailable()
		}
	}
	return failReply(http.StatusConflict, "The text was changed at the same moment. Try again.")
}

// latestConsentVersions returns the newest version number of each key that
// has a text; a key without one is missing from the map.
func latestConsentVersions(keys []string) (map[string]int, error) {
	if len(keys) == 0 {
		return map[string]int{}, nil
	}
	raw, err := json.Marshal(keys)
	if err != nil {
		return nil, err
	}
	var out struct {
		V map[string]int `json:"v"`
	}
	if err := dbJSON(latestConsentSQL, &out, string(raw)); err != nil {
		return nil, err
	}
	if out.V == nil {
		out.V = map[string]int{}
	}
	return out.V, nil
}
