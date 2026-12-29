package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const exportSentinel = "SENTINEL-export-4d2"

func TestExportMeIncludesOwnPeopleOpened(t *testing.T) {
	h, m, cookies := accountSetup(t)
	h.settings = `{"directory_fields":[{"key":"allergy","label":"Allergy","kind":"text","scope":"each_person","sensitive":true},` +
		`{"key":"doctor","label":"Doctor","kind":"text","scope":"payer","sensitive":true},{"key":"school","label":"School","kind":"text","scope":"each_person"}]}`
	dob := "2015-06-01"
	sam, _ := addPerson(1, "Sam", &dob, nil, false)
	_ = setPersonSealed(1, sam, "medical", mustSeal(t, exportSentinel, sealContext("person", sam, "medical")))
	_ = setPersonSealed(1, sam, "emergency", mustSeal(t, `{"name":"Kai","phone":"555"}`, sealContext("person", sam, "emergency")))
	_ = saveAnswer(1, &sam, "allergy", "", mustSeal(t, exportSentinel+"-allergy", sealContext("person", sam, "allergy")))
	_ = saveAnswer(1, &sam, "school", "North", "")
	_ = saveAnswer(1, nil, "doctor", "", mustSeal(t, exportSentinel+"-doctor", sealContext("member", 1, "doctor")))
	_ = saveConsent(1, sam, "photo", true, 0)
	// Another membership's person must not appear.
	other, _ := addPerson(2, "Other-Person", nil, nil, false)
	_ = setPersonSealed(2, other, "medical", mustSeal(t, "OTHER-SENTINEL", sealContext("person", other, "medical")))
	_ = saveAnswer(2, &other, "allergy", "", mustSeal(t, "OTHER-SENTINEL-allergy", sealContext("person", other, "allergy")))

	res := do(sdkGet("/export/me", cookies))
	if res.Status != 200 {
		t.Fatalf("status %d", res.Status)
	}
	var doc struct {
		People   []map[string]any `json:"people"`
		Answers  []map[string]any `json:"person_answers"`
		Consents []map[string]any `json:"consents_people"`
	}
	if err := json.Unmarshal([]byte(res.Body), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.People) != 1 || doc.People[0]["name"] != "Sam" || doc.People[0]["date_of_birth"] != dob || doc.People[0]["medical_notes"] != exportSentinel {
		t.Fatalf("people = %v", doc.People)
	}
	if c, _ := doc.People[0]["emergency_contact"].(map[string]any); c["name"] != "Kai" || c["phone"] != "555" {
		t.Errorf("emergency = %v", doc.People[0]["emergency_contact"])
	}
	got := map[string]any{}
	for _, a := range doc.Answers {
		got[a["field_key"].(string)] = a["value"]
		if a["sealed"] != nil {
			t.Errorf("a sealed marker stayed: %v", a)
		}
	}
	if got["allergy"] != exportSentinel+"-allergy" || got["doctor"] != exportSentinel+"-doctor" || got["school"] != "North" || len(got) != 3 {
		t.Errorf("answers = %v", got)
	}
	if len(doc.Consents) != 1 || doc.Consents[0]["kind"] != "photo" {
		t.Errorf("consents = %v", doc.Consents)
	}
	if strings.Contains(res.Body, "OTHER-SENTINEL") || strings.Contains(res.Body, "Other-Person") || strings.Contains(res.Body, "S(") {
		t.Error("the export holds another membership's person or a sealed blob")
	}
	// One log row for Sam's details, one for the payer-scope answer.
	if len(m.sealOpens) != 2 || m.sealOpens[0].Action != "export" || m.sealOpens[0].UserID != "member:1" || m.sealOpens[0].PersonID != sam || m.sealOpens[1].PersonID != 0 {
		t.Errorf("seal_opens = %+v", m.sealOpens)
	}
	for _, l := range h.logs {
		if strings.Contains(l, exportSentinel) || strings.Contains(l, "Kai") {
			t.Errorf("log holds a value: %q", l)
		}
	}
}

// Sealing off or a failing read leaves the document with markers, never an error page.
func TestExportMeWithoutSealing(t *testing.T) {
	h, _, cookies := accountSetup(t)
	sam, _ := addPerson(1, "Sam", nil, nil, false)
	_ = setPersonSealed(1, sam, "medical", mustSeal(t, exportSentinel, sealContext("person", sam, "medical")))
	h.sealOff = true
	res := do(sdkGet("/export/me", cookies))
	if res.Status != 200 || strings.Contains(res.Body, exportSentinel) || !strings.Contains(res.Body, "cannot be opened") || !strings.Contains(res.Body, `"has_medical_notes":true`) {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}

func TestExportMePeopleSQL(t *testing.T) {
	for _, want := range []string{"'people'", "'person_answers'", "'consents_people'", "p.member_id = $1::bigint", "a.member_id = $1::bigint"} {
		if !strings.Contains(sqlExportMe, want) {
			t.Errorf("sqlExportMe lacks %s", want)
		}
	}
	// The plain export never selects sealed text, only whether it is there.
	for _, col := range []string{"emergency_sealed", "medical_sealed", "a.sealed"} {
		for _, part := range strings.Split(sqlExportMe, col)[1:] {
			if !strings.HasPrefix(part, " IS NOT NULL") && !strings.HasPrefix(part, " IS NULL") {
				t.Errorf("sqlExportMe reads %s other than as a presence test", col)
			}
		}
	}
	assertGuardWords(t, sqlExportMe)
	assertGuardWords(t, sqlLoggedOwnSealed)
}

// TestExportMeBillingCompany: the invoice company a member gave at checkout is
// the member's own data and is part of the download.
func TestExportMeBillingCompany(t *testing.T) {
	if !strings.Contains(sqlExportMe, "'billing_company', billing_company") {
		t.Error("sqlExportMe lacks billing_company")
	}
}
