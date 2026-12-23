package main

import (
	"encoding/json"
	"time"
)

// priorFull is the last full response of a person that is still valid for the
// form: what "anything changed?" compares against.
type priorFull struct {
	Response    int64     `json:"response"`
	SubmittedAt time.Time `json:"submitted_at"`
	ValidMonths int       `json:"valid_months"`
	FormVersion int       `json:"form_version"`
}

// consentPins lists {key, version} of every consent field of d that pins a
// text version, except the optional news consent.
func consentPins(d definition) []map[string]any {
	pins := []map[string]any{}
	for _, st := range d.Steps {
		for _, fd := range st.Fields {
			if fd.Type == typeConsent && fd.TextVersion > 0 && fd.Text != consentNews {
				pins = append(pins, map[string]any{"key": fd.Text, "version": fd.TextVersion})
			}
		}
	}
	return pins
}

// $1 response, $2 now, $3 JSON list of {key, version}. One jsonb cell: the
// last full response of the same person and form that is still valid, or
// null. The new response must be a started booking or sent one without a
// saved step, and the form must ask returning people.
const sqlPriorValid = `SELECT coalesce((SELECT jsonb_build_object(
  'response', p.id, 'submitted_at', p.submitted_at, 'valid_months', fm.valid_months, 'form_version', p.form_version)
 FROM pti_responses r
 JOIN pti_forms fm ON fm.id = r.form
 JOIN pti_responses p ON p.person = r.person AND p.form = r.form AND p.id <> r.id
 WHERE r.id = $1::bigint AND fm.short_form AND r.status = 'started' AND r.source IN ('booking', 'sent')
  AND p.kind = 'full' AND p.status IN ('done', 'reviewed')
  AND p.submitted_at > $2::timestamptz - make_interval(months => fm.valid_months)
  AND NOT EXISTS (SELECT 1 FROM pti_response_steps s WHERE s.response = r.id)
  AND NOT EXISTS (SELECT 1 FROM jsonb_to_recordset($3::jsonb) w(key text, version int)
   WHERE NOT EXISTS (SELECT 1 FROM pti_consents c WHERE c.response = p.id AND c.text_key = w.key AND c.version = w.version))
 ORDER BY p.submitted_at DESC LIMIT 1), 'null'::jsonb)`

// priorValid returns the last full response of f's person and form that is
// still valid at the given time and whose consents cover every consent pin of
// the current version. It returns nil, nil when there is none or the form does
// not ask returning people. It writes nothing.
func priorValid(f *flow, at time.Time) (*priorFull, error) {
	var prior *priorFull
	pins, err := json.Marshal(consentPins(f.Def))
	if err != nil {
		return nil, err
	}
	if err := dbJSON(sqlPriorValid, &prior, f.Response, at.UTC().Format(time.RFC3339), string(pins)); err != nil {
		return nil, err
	}
	return prior, nil
}
