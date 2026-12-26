package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPeopleSQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlPeopleOf, sqlPayerAnswers, sqlInsertPerson, sqlUpdatePerson, sqlSetPersonEmergency, sqlSetPersonMedical,
		sqlDeletePerson, sqlUpsertAnswer, sqlDeleteAnswer, sqlUpsertConsent} {
		assertGuardWords(t, q)
	}
}

// Lists only say that a sealed value is there.
func TestPeopleListsNeverSelectSealedText(t *testing.T) {
	for _, q := range []string{sqlPeopleOf, sqlPayerAnswers} {
		for _, col := range []string{"emergency_sealed", "medical_sealed", "a.sealed"} {
			for i := strings.Index(q, col); i >= 0; {
				if !strings.HasPrefix(q[i+len(col):], " IS NOT NULL") && !strings.HasPrefix(q[i+len(col):], " IS NULL") {
					t.Errorf("%s is read other than as a presence test: %.60q", col, q[i:])
				}
				next := strings.Index(q[i+len(col):], col)
				if next < 0 {
					break
				}
				i += len(col) + next
			}
		}
	}
}

func peopleEnv(t *testing.T) *model {
	t.Helper()
	h := newFakeHost(t)
	useClock(t, time.Date(2027, 3, 1, 10, 0, 0, 0, time.UTC))
	return h.useModel()
}

func TestPeopleAddListUpdateRemove(t *testing.T) {
	m := peopleEnv(t)
	dob := "2015-06-01"
	tier := int64(3)
	id, err := addPerson(1, "Sam", &dob, &tier, true)
	if err != nil || id == 0 {
		t.Fatalf("add: %d %v", id, err)
	}
	if _, err := addPerson(1, "Robin", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	if err := saveConsent(1, id, "photo", true, 2); err != nil {
		t.Fatal(err)
	}
	if err := saveAnswer(1, &id, "school", "North", ""); err != nil {
		t.Fatal(err)
	}
	if err := saveAnswer(1, &id, "allergy", "", "sealed-blob"); err != nil {
		t.Fatal(err)
	}
	if err := setPersonSealed(1, id, "medical", "sealed-medical"); err != nil {
		t.Fatal(err)
	}
	ps, err := peopleOf(1)
	if err != nil || len(ps) != 2 {
		t.Fatalf("list: %v %v", ps, err)
	}
	p := ps[0]
	if p.Name != "Sam" || p.DOB == nil || *p.DOB != dob || !p.IsPayer || p.TierID == nil || *p.TierID != 3 {
		t.Errorf("person = %+v", p)
	}
	if !p.HasMedical || p.HasEmergency || !p.Consents["photo"].Granted || p.Consents["photo"].Version != 2 {
		t.Errorf("flags = %+v", p)
	}
	if p.Answers["school"] != "North" || len(p.Answers) != 1 || len(p.Sealed) != 1 || p.Sealed[0] != "allergy" {
		t.Errorf("answers = %v sealed = %v", p.Answers, p.Sealed)
	}

	if err := savePerson(1, id, "Samuel", nil, nil); err != nil {
		t.Fatal(err)
	}
	if ps, _ = peopleOf(1); ps[0].Name != "Samuel" || ps[0].DOB != nil || ps[0].TierID != nil {
		t.Errorf("after update = %+v", ps[0])
	}
	if err := setPersonSealed(1, id, "medical", ""); err != nil {
		t.Fatal(err)
	}
	if ps, _ = peopleOf(1); ps[0].HasMedical {
		t.Error("a cleared sealed value still shows")
	}
	if err := deleteAnswer(1, &id, "school"); err != nil {
		t.Fatal(err)
	}
	if err := removePerson(1, id); err != nil {
		t.Fatal(err)
	}
	if ps, _ = peopleOf(1); len(ps) != 1 || ps[0].Name != "Robin" {
		t.Errorf("after remove = %+v", ps)
	}
	if len(m.answers) != 0 || len(m.peopleConsents) != 0 {
		t.Errorf("answers %d consents %d left behind", len(m.answers), len(m.peopleConsents))
	}
}

func TestPeopleCap(t *testing.T) {
	peopleEnv(t)
	for i := 0; i < maxPeople; i++ {
		if _, err := addPerson(1, "P", nil, nil, false); err != nil {
			t.Fatalf("person %d: %v", i, err)
		}
	}
	if _, err := addPerson(1, "P", nil, nil, false); !errors.Is(err, errPeopleFull) {
		t.Errorf("past the cap: %v", err)
	}
	if _, err := addPerson(2, "Other", nil, nil, false); err != nil {
		t.Errorf("another membership is not capped: %v", err)
	}
}

// A person id of another membership changes nothing.
func TestPeopleCrossMemberRefused(t *testing.T) {
	m := peopleEnv(t)
	id, _ := addPerson(1, "Sam", nil, nil, false)
	if err := savePerson(2, id, "Taken", nil, nil); !errors.Is(err, errNoPerson) {
		t.Errorf("update: %v", err)
	}
	if err := setPersonSealed(2, id, "emergency", "x"); !errors.Is(err, errNoPerson) {
		t.Errorf("seal: %v", err)
	}
	if err := saveAnswer(2, &id, "k", "v", ""); !errors.Is(err, errNoPerson) {
		t.Errorf("answer: %v", err)
	}
	if err := saveConsent(2, id, "photo", true, 1); !errors.Is(err, errNoPerson) {
		t.Errorf("consent: %v", err)
	}
	if err := removePerson(2, id); !errors.Is(err, errNoPerson) {
		t.Errorf("remove: %v", err)
	}
	if p := m.person(1, id); p == nil || p.Name != "Sam" || p.EmergencySealed != "" {
		t.Errorf("person changed: %+v", p)
	}
}

func TestPayerScopeAnswers(t *testing.T) {
	peopleEnv(t)
	if err := saveAnswer(1, nil, "phone", "0123", ""); err != nil {
		t.Fatal(err)
	}
	if err := saveAnswer(1, nil, "note", "", "sealed-note"); err != nil {
		t.Fatal(err)
	}
	if err := saveAnswer(1, nil, "phone", "0456", ""); err != nil {
		t.Fatal(err)
	}
	a, sealed, err := payerAnswers(1)
	if err != nil || a["phone"] != "0456" || len(a) != 1 || len(sealed) != 1 || sealed[0] != "note" {
		t.Errorf("payer answers = %v %v %v", a, sealed, err)
	}
	if err := deleteAnswer(1, nil, "phone"); err != nil {
		t.Fatal(err)
	}
	if a, _, _ = payerAnswers(1); len(a) != 0 {
		t.Errorf("after delete = %v", a)
	}
}

// The list JSON holds no sealed text.
func TestPeopleListHoldsNoSealedText(t *testing.T) {
	m := peopleEnv(t)
	id, _ := addPerson(1, "Sam", nil, nil, false)
	const sentinel = "SEALED-SENTINEL-9f2c"
	_ = setPersonSealed(1, id, "medical", sentinel)
	_ = setPersonSealed(1, id, "emergency", sentinel)
	_ = saveAnswer(1, &id, "allergy", "", sentinel)
	ps, _ := peopleOf(1)
	if strings.Contains(mustJSON(ps), sentinel) {
		t.Error("sealed text reached the list")
	}
	if m.person(1, id).MedicalSealed != sentinel {
		t.Error("fixture did not store the sealed text")
	}
}
