package main

import (
	"net/http"
	"testing"
)

func TestPGNewsOptinsUseTheLatestConsent(t *testing.T) {
	e := openPG(t)
	a, pa := seedSubmitted(t, e, "Ann Reader", nil)
	b, pb := seedSubmitted(t, e, "Bo Other", nil)
	c, pc := seedSubmitted(t, e, "Cy Never", nil)
	// Ann ticks news, then a later form unticks it; Bo ticks; Cy never does.
	seed(t, e, `INSERT INTO pti_consents (response, person, text_key, version, typed_name, signer, marketing, signed_at) VALUES ($1, $2, 'news', 1, 'Ann', 'self', true, '2027-01-01T00:00:00Z')`, a, pa)
	seed(t, e, `INSERT INTO pti_consents (response, person, text_key, version, typed_name, signer, marketing, signed_at) VALUES ($1, $2, 'news', 1, 'Bo', 'self', true, '2027-01-02T00:00:00Z')`, b, pb)
	seed(t, e, `INSERT INTO pti_consents (response, person, text_key, version, typed_name, signer, marketing, signed_at) VALUES ($1, $2, 'news', 1, 'Cy', 'self', false, '2027-01-03T00:00:00Z')`, c, pc)
	seed(t, e, `INSERT INTO pti_responses (person, form, form_version, kind, status, source, submitted_at)
 SELECT person, form, form_version, 'full', 'done', 'sent', '2027-02-01T00:00:00Z' FROM pti_responses WHERE id = $1`, a)
	later := count(t, e, `SELECT max(id) FROM pti_responses WHERE person = $1`, pa)
	seed(t, e, `INSERT INTO pti_consents (response, person, text_key, version, typed_name, signer, marketing, signed_at) VALUES ($1, $2, 'news', 1, 'Ann', 'self', false, '2027-02-01T00:00:00Z')`, later, pa)

	code, body := adminSend(t, http.MethodGet, "/admin/news-optins", "", asOwner, "")
	if code != http.StatusOK {
		t.Fatalf("news-optins = %d %v", code, body)
	}
	people, _ := body["people"].([]any)
	if len(people) != 1 || people[0].(map[string]any)["name"] != "Bo Other" || people[0].(map[string]any)["email"] != "bo.other@example.test" {
		t.Fatalf("people = %v", people)
	}
	if body["text"] != "Bo Other <bo.other@example.test>\n" {
		t.Errorf("text = %q", body["text"])
	}
	for _, k := range []string{"answers", "definition", "saved", "flags"} {
		if _, has := body[k]; has {
			t.Errorf("reply holds %q", k)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log`); n != 0 {
		t.Errorf("%d log rows written, want 0", n)
	}
}
