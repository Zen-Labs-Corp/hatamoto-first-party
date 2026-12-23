package main

import (
	"encoding/json"
	"testing"
	"time"
)

const pinnedDef = `{"version":1,"steps":[{"title":"One","fields":[{"type":"text","key":"city","label":"City"},` +
	`{"type":"consent","key":"agree","label":"Agree","text":"privacy","text_version":1}]}]}`

// returning is a seeded person with one full response and a new booking
// response on the same form.
type returning struct {
	form, person, prior, fresh int64
	def                        definition
}

// seedReturning seeds a form with short_form on and a pinned consent, a person
// whose full response was submitted at the given interval before storeNow, and
// a started booking response.
func seedReturning(t *testing.T, e *pgEnvT, ago string) returning {
	t.Helper()
	form := seedLiveForm(t, e, "first-visit", false)
	seed(t, e, `UPDATE pti_forms SET short_form = true, valid_months = 12`)
	seed(t, e, `UPDATE pti_form_versions SET definition = $1::jsonb`, pinnedDef)
	seed(t, e, `INSERT INTO pti_consent_texts (key, version, title, body) VALUES ('privacy', 1, 'Privacy', 'Body'), ('privacy', 2, 'Privacy', 'Body two')`)
	seed(t, e, `INSERT INTO pti_people (name, email_key) VALUES ('Jane Smith', 'ek1')`)
	person := count(t, e, `SELECT id FROM pti_people`)
	seed(t, e, `INSERT INTO pti_responses (person, form, form_version, kind, status, source, submitted_at)
	 VALUES ($1, $2, 1, 'full', 'done', 'booking', $3::timestamptz - $4::interval)`, person, form, storeNow, ago)
	prior := count(t, e, `SELECT max(id) FROM pti_responses`)
	seed(t, e, `INSERT INTO pti_consents (response, person, text_key, version, typed_name, signer) VALUES ($1, $2, 'privacy', 1, 'Jane Smith', 'self')`, prior, person)
	seed(t, e, `INSERT INTO pti_responses (person, form, form_version, kind, status, source, booking_ref, draft_until)
	 VALUES ($1, $2, 1, 'full', 'started', 'booking', 'K7M2QX', $3::timestamptz + interval '3 days')`, person, form, storeNow)
	fresh := count(t, e, `SELECT max(id) FROM pti_responses`)
	var def definition
	if err := json.Unmarshal([]byte(pinnedDef), &def); err != nil {
		t.Fatal(err)
	}
	return returning{form: form, person: person, prior: prior, fresh: fresh, def: def}
}

// TestPGPriorValid checks the eligibility of the short form.
func TestPGPriorValid(t *testing.T) {
	cases := []struct {
		name  string
		ago   string
		setup func(t *testing.T, e *pgEnvT, r returning)
		want  bool
	}{
		{"30 days", "30 days", nil, true},
		{"13 months", "13 months", nil, false},
		{"short form off", "30 days", func(t *testing.T, e *pgEnvT, r returning) {
			seed(t, e, `UPDATE pti_forms SET short_form = false`)
		}, false},
		{"consent pin bumped", "30 days", func(t *testing.T, e *pgEnvT, r returning) {
			seed(t, e, `UPDATE pti_consents SET version = 1`)
			r.def.Steps[0].Fields[1].TextVersion = 2
		}, false},
		{"earlier unchanged does not count", "30 days", func(t *testing.T, e *pgEnvT, r returning) {
			seed(t, e, `UPDATE pti_responses SET kind = 'unchanged' WHERE id = $1`, r.prior)
		}, false},
		{"saved step on the new response", "30 days", func(t *testing.T, e *pgEnvT, r returning) {
			seed(t, e, `INSERT INTO pti_response_steps (response, step, sealed) VALUES ($1, 1, 'x')`, r.fresh)
		}, false},
		{"other person, same email", "30 days", func(t *testing.T, e *pgEnvT, r returning) {
			seed(t, e, `INSERT INTO pti_people (name, email_key) VALUES ('John Other', 'ek1')`)
			seed(t, e, `UPDATE pti_responses SET person = (SELECT max(id) FROM pti_people) WHERE id = $1`, r.fresh)
		}, false},
		{"reviewed counts", "30 days", func(t *testing.T, e *pgEnvT, r returning) {
			seed(t, e, `UPDATE pti_responses SET status = 'reviewed' WHERE id = $1`, r.prior)
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := openPG(t)
			r := seedReturning(t, e, tc.ago)
			if tc.setup != nil {
				tc.setup(t, e, r)
			}
			f := &flow{Response: r.fresh, Def: r.def}
			got, err := priorValid(f, storeNow)
			if err != nil {
				t.Fatal(err)
			}
			if (got != nil) != tc.want {
				t.Fatalf("priorValid = %+v, want found=%v", got, tc.want)
			}
			if got != nil && (got.Response != r.prior || got.ValidMonths != 12 || got.SubmittedAt.IsZero()) {
				t.Errorf("prior = %+v", got)
			}
		})
	}
}

// TestPGShortFormPage shows the page filter end to end: the question for an
// eligible person, the normal step when the earlier response is too old.
func TestPGShortFormPage(t *testing.T) {
	for _, tc := range []struct {
		ago, want string
	}{{"30 days", secUnchanged}, {"13 months", secStep}} {
		e := openPG(t)
		r := seedReturning(t, e, tc.ago)
		tok, err := newToken()
		if err != nil {
			t.Fatal(err)
		}
		seed(t, e, `INSERT INTO pti_links (token_hash, response, kind, expires_at) VALUES ($1, $2, 'booking', $3::timestamptz + interval '3 days')`, tokenHash(tok), r.fresh, storeNow)
		old := now
		now = func() time.Time { return storeNow }
		out := pageOf(t, pathIntake, map[string]string{qToken: tok})
		now = old
		if b := main1(out); b.Type != tc.want {
			t.Errorf("%s: block %s, want %s", tc.ago, b.Type, tc.want)
		}
		if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE kind = 'unchanged'`); n != 0 {
			t.Errorf("a page view wrote %d unchanged responses", n)
		}
	}
}
