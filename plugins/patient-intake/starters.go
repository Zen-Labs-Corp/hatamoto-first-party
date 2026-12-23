package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"sort"
)

// The starter forms and consent texts ship as JSON in starters/. They are
// copied into the database on first use and never go live as shipped.

//go:embed starters/*.json
var starterFS embed.FS

const consentTextsFile = "consent-texts.json"

type starterForm struct {
	Slug        string     `json:"slug"`
	Title       string     `json:"title"`
	ValidMonths int        `json:"valid_months"`
	ShortForm   bool       `json:"short_form"`
	Definition  definition `json:"definition"`
}

type starterText struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// decodeStrict reads one JSON document: no unknown key, no trailing data.
func decodeStrict(raw []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("unexpected data after the document")
	}
	return nil
}

// loadStarters parses the embedded files: every form, ordered by slug, and
// the consent texts.
func loadStarters() ([]starterForm, []starterText, error) {
	entries, err := starterFS.ReadDir("starters")
	if err != nil {
		return nil, nil, err
	}
	var forms []starterForm
	var texts []starterText
	for _, e := range entries {
		raw, err := starterFS.ReadFile("starters/" + e.Name())
		if err != nil {
			return nil, nil, err
		}
		if e.Name() == consentTextsFile {
			if err := decodeStrict(raw, &texts); err != nil {
				return nil, nil, fmt.Errorf("%s: %w", e.Name(), err)
			}
			continue
		}
		var f starterForm
		if err := decodeStrict(raw, &f); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		forms = append(forms, f)
	}
	sort.Slice(forms, func(i, j int) bool { return forms[i].Slug < forms[j].Slug })
	return forms, texts, nil
}

const starterCountSQL = `SELECT jsonb_build_object(
 'forms', (SELECT count(*) FROM pti_forms WHERE starter),
 'texts', (SELECT count(DISTINCT key) FROM pti_consent_texts WHERE key IN (SELECT jsonb_array_elements_text($1::jsonb))))`

const starterFormSQL = `WITH f AS (
 INSERT INTO pti_forms (slug, title, starter, valid_months, short_form) VALUES ($1, $2, true, $3, $5) ON CONFLICT (slug) DO NOTHING RETURNING id)
INSERT INTO pti_form_versions (form, version, definition, "by") SELECT id, 1, $4::jsonb, '' FROM f`

const starterTextSQL = `INSERT INTO pti_consent_texts (key, version, title, body, "by") VALUES ($1, 1, $2, $3, '') ON CONFLICT DO NOTHING`

// ensureStarters seeds the starter forms and consent texts that are missing.
// It does nothing when all of them are there. Running it twice, or at the
// same time as another request, changes nothing: every insert skips a
// conflict. A host error is returned and the caller carries on without.
func ensureStarters() error {
	forms, texts, err := loadStarters()
	if err != nil {
		return err
	}
	keys := make([]string, len(texts))
	for i, t := range texts {
		keys[i] = t.Key
	}
	keysJSON, _ := json.Marshal(keys)
	var have struct{ Forms, Texts int }
	if err := dbJSON(starterCountSQL, &have, string(keysJSON)); err != nil {
		return err
	}
	if have.Forms >= len(forms) && have.Texts >= len(texts) {
		return nil
	}
	for _, f := range forms {
		def, err := json.Marshal(f.Definition)
		if err != nil {
			return err
		}
		if err := dbExec(starterFormSQL, f.Slug, f.Title, f.ValidMonths, string(def), f.ShortForm); err != nil {
			return err
		}
	}
	for _, t := range texts {
		if err := dbExec(starterTextSQL, t.Key, t.Title, t.Body); err != nil {
			return err
		}
	}
	return nil
}
