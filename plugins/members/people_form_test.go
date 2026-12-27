package main

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

const personSettings = `{"conduct_version":2,"directory_fields":[` +
	`{"key":"school","label":"School","kind":"text","scope":"each_person"},` +
	`{"key":"allergy","label":"Allergy","kind":"text","scope":"each_person","sensitive":true},` +
	`{"key":"office_note","label":"Note","kind":"text","scope":"each_person","office_only":true},` +
	`{"key":"phone2","label":"Phone","kind":"phone","scope":"payer"},` +
	`{"key":"doctor","label":"Doctor","kind":"text","scope":"payer","sensitive":true}]}`

const sentinelMedical = "MEDICAL-SENTINEL-71ac"

// personSetup is member 1 signed in on 2027-01-01 with a per-person tier.
func personSetup(t *testing.T) (*fakeHost, *model, map[string]string, string) {
	t.Helper()
	h, m, cookies := accountSetup(t)
	useClock(t, t0.Add(time.Hour))
	h.settings = personSettings
	tiers := map[string]tier{
		"family": {ID: 7, Slug: "family", Name: "Family", Pricing: pricingFamily},
		"kids":   {ID: 8, Slug: "kids", Name: "Kids", Pricing: pricingPerson, MaxAge: i64Int(17)},
		"cap":    {ID: 10, Slug: "cap", Name: "Capped", Pricing: pricingFamily, MaxAdults: i64Int(2)},
		"solo":   {ID: 9, Slug: "solo", Name: "Solo"},
	}
	h.db[sqlTierBySlug] = func(a []any) (string, int64, error) {
		if x, ok := tiers[argStr(a, 0)]; ok {
			return mustJSON([]tier{x}), 0, nil
		}
		return "[]", 0, nil
	}
	h.db[sqlTierByID] = func(a []any) (string, int64, error) {
		for _, x := range tiers {
			if x.ID == argInt(a, 0) {
				return mustJSON([]tier{x}), 0, nil
			}
		}
		return "[]", 0, nil
	}
	return h, m, cookies, m.sessions[0].CSRF
}

func i64Int(v int) *int { return &v }

func personForm(csrf, action string, kv ...string) url.Values {
	v := url.Values{"csrf": {csrf}, "person": {action}}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Add(kv[i], kv[i+1])
	}
	return v
}

func TestPersonFormAddWithBuiltins(t *testing.T) {
	h, m, cookies, csrf := personSetup(t)
	res := post("/prefs", personForm(csrf, "add", "household", "family", "name", "Sam", "dob", "2015-06-01",
		"emergency_name", "Alex", "emergency_phone", "+44 20 7946", "medical", sentinelMedical,
		"photo", "1", "parental", "1", "conduct", "1", "a_school", "North", "a_allergy", "nuts", "a_office_note", "hack"), cookies)
	if res.Status != 303 || loc(res) != "/account#people" {
		t.Fatalf("%d %q", res.Status, loc(res))
	}
	if len(m.people) != 1 {
		t.Fatalf("people = %d", len(m.people))
	}
	p := m.people[0]
	if p.Name != "Sam" || p.DOB == nil || *p.DOB != "2015-06-01" || p.TierID == nil || *p.TierID != 7 || p.IsPayer {
		t.Errorf("person = %+v", p)
	}
	if p.MedicalSealed != "S(person:1:medical):"+sentinelMedical {
		t.Errorf("medical stored as %q", p.MedicalSealed)
	}
	if want := `S(person:1:emergency):{"name":"Alex","phone":"+44 20 7946"}`; p.EmergencySealed != want {
		t.Errorf("emergency stored as %q", p.EmergencySealed)
	}
	byKey := map[string]*answerRow{}
	for _, a := range m.answers {
		byKey[a.Key] = a
	}
	if a := byKey["school"]; a == nil || a.Value == nil || *a.Value != "North" {
		t.Errorf("school = %+v", a)
	}
	if a := byKey["allergy"]; a == nil || a.Value != nil || a.Sealed != "S(person:1:allergy):nuts" {
		t.Errorf("allergy = %+v", a)
	}
	if byKey["office_note"] != nil {
		t.Error("a member's office-only answer was stored")
	}
	for kind, version := range map[string]int{"photo": 0, "parental": 2, "conduct": 2} {
		c := m.peopleConsents[[2]string{"1", kind}]
		if c == nil || !c.Granted || c.Version != version || c.GivenBy != 1 {
			t.Errorf("consent %s = %+v", kind, c)
		}
	}
	// Sealed text only ever travels as a sealed value.
	for _, l := range h.logs {
		if strings.Contains(l, sentinelMedical) || strings.Contains(l, "nuts") {
			t.Errorf("log holds sealed plaintext: %q", l)
		}
	}
	for _, c := range h.dbCalls() {
		for _, a := range c.args {
			if s, ok := a.(string); ok && strings.Contains(s, sentinelMedical) && !strings.HasPrefix(s, "S(") {
				t.Errorf("plaintext reached SQL: %q", s)
			}
		}
	}
}

func TestPersonFormParentalAndConductRequired(t *testing.T) {
	_, m, cookies, csrf := personSetup(t)
	for name, tc := range map[string]struct {
		kv   []string
		code string
	}{
		"child without parental": {[]string{"name", "Sam", "dob", "2015-06-01", "conduct", "1"}, "parental"},
		"no conduct":             {[]string{"name", "Sam", "dob", "1990-01-01"}, "conduct"},
		"empty name":             {[]string{"name", " ", "conduct", "1"}, "name"},
		"future dob":             {[]string{"name", "Sam", "dob", "2027-01-02", "conduct", "1"}, "dob"},
		"odd dob":                {[]string{"name", "Sam", "dob", "yesterday", "conduct", "1"}, "dob"},
		"half emergency":         {[]string{"name", "Sam", "emergency_name", "Alex", "conduct", "1"}, "emergency"},
		"long medical":           {[]string{"name", "Sam", "medical", strings.Repeat("a", 2001), "conduct", "1"}, "medical"},
		"bad answer":             {[]string{"name", "Sam", "a_school", strings.Repeat("a", 301), "conduct", "1"}, "answer"},
		"missing dob for limit":  {[]string{"household", "kids", "name", "Sam", "conduct", "1"}, "dob"},
	} {
		res := post("/prefs", personForm(csrf, "add", tc.kv...), cookies)
		if res.Status != 303 || !strings.Contains(loc(res), "e="+tc.code) {
			t.Errorf("%s: %d %q", name, res.Status, loc(res))
		}
		if strings.Contains(loc(res), "Sam") && strings.Contains(loc(res), "medical=") {
			t.Errorf("%s: the address echoes the form", name)
		}
	}
	if len(m.people) != 0 {
		t.Errorf("a refused form stored %d people", len(m.people))
	}
}

func TestPersonFormAdultPayerDefaultsName(t *testing.T) {
	h, m, cookies, csrf := personSetup(t)
	h.db[sqlSessionInfo] = func([]any) (string, int64, error) { return `{"name":"Ada Lovelace"}`, 0, nil }
	res := post("/prefs", personForm(csrf, "add", "payer", "1", "dob", "1985-02-03", "conduct", "1"), cookies)
	if res.Status != 303 || loc(res) != "/account#people" || len(m.people) != 1 {
		t.Fatalf("%d %q %d", res.Status, loc(res), len(m.people))
	}
	if p := m.people[0]; p.Name != "Ada Lovelace" || !p.IsPayer {
		t.Errorf("payer = %+v", p)
	}
	if _, ok := m.peopleConsents[[2]string{"1", "parental"}]; ok {
		t.Error("an adult got a parental consent")
	}
	res = post("/prefs", personForm(csrf, "add", "payer", "1", "name", "Second", "conduct", "1"), cookies)
	if !strings.Contains(loc(res), "e=payer") || len(m.people) != 1 {
		t.Errorf("a second payer: %q", loc(res))
	}
}

func TestPersonFormEditRemoveAndTamper(t *testing.T) {
	_, m, cookies, csrf := personSetup(t)
	own, _ := addPerson(1, "Sam", nil, ptr64(7), false)
	other, _ := addPerson(2, "Other", nil, nil, false)
	_ = setPersonSealed(2, other, "medical", "S(person:2:medical):keep")

	res := post("/prefs", personForm(csrf, "edit", "id", itoa(own), "name", "Samuel", "dob", "1990-01-01", "conduct", "1", "medical", sentinelMedical), cookies)
	if res.Status != 303 || m.person(1, own).Name != "Samuel" || m.person(1, own).MedicalSealed != "S(person:1:medical):"+sentinelMedical {
		t.Fatalf("edit: %d %+v", res.Status, m.person(1, own))
	}
	if m.person(1, own).TierID == nil || *m.person(1, own).TierID != 7 {
		t.Error("an edit changed the tier")
	}
	// Blank keeps the sealed value; clear drops it.
	post("/prefs", personForm(csrf, "edit", "id", itoa(own), "name", "Samuel", "conduct", "1"), cookies)
	if m.person(1, own).MedicalSealed == "" {
		t.Error("a blank medical field dropped the stored note")
	}
	post("/prefs", personForm(csrf, "edit", "id", itoa(own), "name", "Samuel", "conduct", "1", "clear_medical", "1"), cookies)
	if m.person(1, own).MedicalSealed != "" {
		t.Error("clear_medical kept the note")
	}

	for _, action := range []string{"edit", "remove"} {
		res := post("/prefs", personForm(csrf, action, "id", itoa(other), "name", "Taken", "conduct", "1"), cookies)
		if res.Status != 404 {
			t.Errorf("%s of another member's person: %d", action, res.Status)
		}
	}
	if p := m.person(2, other); p == nil || p.Name != "Other" || p.MedicalSealed != "S(person:2:medical):keep" {
		t.Errorf("another member's person changed: %+v", p)
	}
	if res := post("/prefs", personForm(csrf, "remove", "id", itoa(own)), cookies); res.Status != 303 || m.person(1, own) != nil {
		t.Errorf("remove: %d", res.Status)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestPersonFormSealFailureRollsBack(t *testing.T) {
	h, m, cookies, csrf := personSetup(t)
	h.sealOff = true
	res := post("/prefs", personForm(csrf, "add", "name", "Sam", "conduct", "1", "medical", sentinelMedical), cookies)
	if res.Status != 503 || len(m.people) != 0 {
		t.Errorf("%d, %d people left", res.Status, len(m.people))
	}
	for _, l := range h.logs {
		if strings.Contains(l, sentinelMedical) {
			t.Errorf("log holds the note: %q", l)
		}
	}
	// No sealed detail asked: no sealing needed.
	res = post("/prefs", personForm(csrf, "add", "name", "Sam", "conduct", "1"), cookies)
	if res.Status != 303 || len(m.people) != 1 {
		t.Errorf("without sealed details: %d", res.Status)
	}
}

func TestPersonFormTierRules(t *testing.T) {
	_, m, cookies, csrf := personSetup(t)
	for _, slug := range []string{"solo", "nope"} {
		res := post("/prefs", personForm(csrf, "add", "household", slug, "name", "Sam", "conduct", "1"), cookies)
		if res.Status != 303 || !strings.Contains(loc(res), "e=tier") {
			t.Errorf("%s: %q", slug, loc(res))
		}
	}
	// A price, quantity or age limit posted by the form is ignored.
	post("/prefs", personForm(csrf, "add", "household", "family", "name", "Sam", "conduct", "1", "quantity", "9", "min_age", "99", "tier_id", "9"), cookies)
	if len(m.people) != 1 || *m.people[0].TierID != 7 {
		t.Errorf("people = %+v", m.people)
	}
}

func TestPersonFormCap(t *testing.T) {
	_, m, cookies, csrf := personSetup(t)
	for i := 0; i < maxPeople; i++ {
		post("/prefs", personForm(csrf, "add", "name", "P", "conduct", "1"), cookies)
	}
	res := post("/prefs", personForm(csrf, "add", "name", "P", "conduct", "1"), cookies)
	if !strings.Contains(loc(res), "e=full") || len(m.people) != maxPeople {
		t.Errorf("%q %d", loc(res), len(m.people))
	}
}

func TestPayerAnswers(t *testing.T) {
	_, m, cookies, csrf := personSetup(t)
	res := post("/prefs", personForm(csrf, "answers", "a_phone2", "+44 20 7946", "a_doctor", "Dr Q", "a_school", "ignored"), cookies)
	if res.Status != 303 || len(m.answers) != 2 {
		t.Fatalf("%d %d", res.Status, len(m.answers))
	}
	for _, a := range m.answers {
		if a.PersonID != nil {
			t.Errorf("payer answer has a person: %+v", a)
		}
		if a.Key == "doctor" && a.Sealed != "S(member:1:doctor):Dr Q" {
			t.Errorf("doctor = %+v", a)
		}
	}
	res = post("/prefs", personForm(csrf, "answers", "a_phone2", "call me"), cookies)
	if !strings.Contains(loc(res), "e=answer") {
		t.Errorf("%q", loc(res))
	}
}

func TestPersonFormNeedsCSRFAndKnownAction(t *testing.T) {
	_, m, cookies, csrf := personSetup(t)
	if res := post("/prefs", url.Values{"person": {"add"}, "name": {"Sam"}}, cookies); res.Status != 403 {
		t.Errorf("no csrf: %d", res.Status)
	}
	if res := post("/prefs", personForm(csrf, "burn"), cookies); res.Status != 400 {
		t.Errorf("unknown action: %d", res.Status)
	}
	if len(m.people) != 0 {
		t.Error("people stored")
	}
}
