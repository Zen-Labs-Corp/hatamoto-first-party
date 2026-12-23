package main

import (
	"fmt"
	"net/url"
	"time"
)

// carryAnswers keeps the answers of old (given on step oldSt) whose key is a
// field of the same type in st, never a consent or a signature. The values go
// through the same reader as a posted step, so a choice that is no longer an
// option, or a value that is now too long, is dropped.
func carryAnswers(st, oldSt formStep, old answers) answers {
	posted := url.Values{}
	for _, fd := range st.Fields {
		if fd.Type == typeConsent || fd.Type == typeSignature {
			continue
		}
		was := false
		for _, o := range oldSt.Fields {
			was = was || o.Key == fd.Key && o.Type == fd.Type
		}
		if !was {
			continue
		}
		if v := old[fd.Key]; len(v) > 0 {
			posted[prefixAnswer+fd.Key] = v
		}
		if v := old[fd.Key+".more"]; len(v) > 0 && fd.Type == typeYesNo {
			posted[prefixFollowUp+fd.Key] = v
		}
	}
	got, tooLong := readStepAnswers(st, posted)
	if tooLong {
		return answers{}
	}
	return got
}

// $1 response. One jsonb cell: the sealed steps of a response by step number.
const sqlSealedSteps = `SELECT coalesce(jsonb_object_agg(s.step::text, s.sealed), '{}'::jsonb) FROM pti_response_steps s WHERE s.response = $1::bigint`

// $1 form, $2 version. One jsonb cell: that version's definition, or null.
const sqlFormDefinition = `SELECT coalesce((SELECT definition FROM pti_form_versions WHERE form = $1::bigint AND version = $2::int), 'null'::jsonb)`

// copyPrior carries the answers of the earlier full response into f's
// response, step by step, sealed again under the new response's own contexts.
// Steps beyond the new definition and empty steps are skipped. Nothing is
// copied into a response that already has a saved step.
func copyPrior(f *flow, prior *priorFull, at time.Time) error {
	if len(f.Saved) > 0 {
		return nil
	}
	oldDef := f.Def
	if prior.FormVersion != f.FormVersion {
		var d *definition
		if err := dbJSON(sqlFormDefinition, &d, f.Form, prior.FormVersion); err != nil {
			return err
		}
		if d == nil {
			return nil
		}
		oldDef = *d
	}
	var sealed map[int]string
	if err := dbJSON(sqlSealedSteps, &sealed, prior.Response); err != nil {
		return err
	}
	for n, value := range sealed {
		if n < 1 || n > len(f.Def.Steps) || n > len(oldDef.Steps) {
			continue
		}
		plain, ok := openValue(responseStepContext(prior.Response, n), value)
		if !ok {
			return fmt.Errorf("step did not open")
		}
		old, err := unmarshalAnswers([]byte(plain))
		if err != nil {
			return err
		}
		kept := carryAnswers(f.Def.Steps[n-1], oldDef.Steps[n-1], old)
		if len(kept) == 0 {
			continue
		}
		raw, err := marshalAnswers(kept)
		if err != nil {
			return err
		}
		fresh, err := sealValue(responseStepContext(f.Response, n), string(raw))
		if err != nil {
			return err
		}
		if _, err := saveStep(f.Response, n, fresh, at); err != nil {
			return err
		}
	}
	return nil
}
