package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// peoplePrune: a payer whose membership ended `ago` before t0, with one person
// carrying an answer and a consent.
func peoplePrune(t *testing.T, m *model, id int64, ago time.Duration, plan planState) {
	t.Helper()
	addMember(m, id, "active", t0, t0.AddDate(-5, 0, 0))
	end := t0.Add(-ago)
	plan.PeriodEnd = &end
	m.plans[id] = plan
	pid, err := addPerson(id, "P"+itoa(id), nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range m.people {
		if r.ID == pid {
			r.UpdatedAt = end
		}
	}
	_ = saveAnswer(id, &pid, "school", "North", "")
	_ = saveConsent(id, pid, "photo", true, 0)
}

func peopleOfMember(m *model, id int64) int {
	n := 0
	for _, r := range m.people {
		if r.MemberID == id {
			n++
		}
	}
	return n
}

// Answers asked once per membership (no person), sealed ones too, go with the
// ended membership, not only with the member row.
func TestPayerAnswersRetention(t *testing.T) {
	h, m := site(t)
	h.settings = `{"people_retention_seasons":2,"retention_months":6}`
	day := 24 * time.Hour
	year := 365 * day
	peoplePrune(t, m, 1, 2*year+day, planState{Status: "canceled"})
	peoplePrune(t, m, 2, year, planState{Status: "canceled"})
	peoplePrune(t, m, 3, 3*year, planState{Status: "active"})
	for id := int64(1); id <= 3; id++ {
		_ = saveAnswer(id, nil, "doctor", "Dr Who", "")
		_ = saveAnswer(id, nil, "allergy", "", "sealed-text")
	}
	payer := func(id int64) (n int) {
		for _, an := range m.answers {
			if an.MemberID == id && an.PersonID == nil {
				n++
			}
		}
		return n
	}
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if payer(1) != 0 {
		t.Errorf("payer answers of an ended membership stayed: %d", payer(1))
	}
	if payer(2) != 2 || payer(3) != 2 {
		t.Errorf("payer answers of a current membership went: %d, %d", payer(2), payer(3))
	}
}

func TestPeopleRetention(t *testing.T) {
	h, m := site(t)
	h.settings = `{"people_retention_seasons":2,"retention_months":6}`
	day := 24 * time.Hour
	year := 365 * day
	peoplePrune(t, m, 1, 2*year+day, planState{Status: "canceled"}) // ended just over 2 years ago: gone
	peoplePrune(t, m, 2, 2*year-3*day, planState{Status: "canceled"})
	peoplePrune(t, m, 3, 3*year, planState{Status: "active"})                    // a live plan, whatever the period says
	peoplePrune(t, m, 4, 3*year, planState{Status: "canceled", CompTier: "pro"}) // comp with no end
	// Ended a year ago: the member would be pruned by retention_months, but not while people remain.
	peoplePrune(t, m, 5, year, planState{Status: "canceled"})
	m.members[3].CompTier = "pro"
	m.members[4].Status = "unsubscribed"
	m.members[4].LastActive = monthsAgo(20)

	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if peopleOfMember(m, 1) != 0 || len(m.answers) != 4 || len(m.peopleConsents) != 4 {
		t.Errorf("ended 2y+1d ago: people %d answers %d consents %d", peopleOfMember(m, 1), len(m.answers), len(m.peopleConsents))
	}
	for _, id := range []int64{2, 3, 4, 5} {
		if peopleOfMember(m, id) != 1 {
			t.Errorf("member %d lost its people", id)
		}
	}
	if m.member(5) == nil {
		t.Error("retention_months removed a member that still has people")
	}
	// The member row of 1 goes by the usual rules in a later run (it is already unlisted there).
	m.members[0].Status = "unsubscribed"
	m.members[0].LastActive = monthsAgo(20)
	_ = onPrune(sdk.CronEvent{})
	if m.member(1) != nil {
		t.Error("the member stayed after its people went")
	}

	// Once the people of 5 are due, they go, then the member.
	*useClock(t, t0.AddDate(1, 2, 0)) = t0.AddDate(1, 2, 0)
	_ = onPrune(sdk.CronEvent{})
	if peopleOfMember(m, 5) != 0 {
		t.Error("people of 5 kept past the retention")
	}
	_ = onPrune(sdk.CronEvent{})
	if m.member(5) != nil {
		t.Error("member 5 kept after its people went")
	}
	assertNoSecrets(t, h.logs)
}

// A person edited recently is kept even when the plan ended long ago.
func TestPeopleRetentionNeverPaidAgesFromLastChange(t *testing.T) {
	h, m := site(t)
	h.settings = `{"people_retention_seasons":1}`
	addMember(m, 1, "active", t0, t0)
	id, _ := addPerson(1, "Sam", nil, nil, true)
	m.people[0].UpdatedAt = t0.AddDate(0, -6, 0)
	_ = onPrune(sdk.CronEvent{})
	if peopleOfMember(m, 1) != 1 {
		t.Fatal("a draft of six months went")
	}
	m.people[0].UpdatedAt = t0.AddDate(-1, 0, -1)
	_ = onPrune(sdk.CronEvent{})
	if peopleOfMember(m, 1) != 0 {
		t.Fatalf("an old draft of person %d stayed", id)
	}
}

func TestSealOpensArePrunedAfter24Months(t *testing.T) {
	_, m := site(t)
	m.sealOpens = []sealOpenRow{{UserID: "u", PersonID: 1, Field: "medical", Action: "open", At: t0.AddDate(0, -25, 0)},
		{UserID: "u", PersonID: 1, Field: "medical", Action: "open", At: t0.AddDate(0, -23, 0)}}
	_ = onPrune(sdk.CronEvent{})
	if len(m.sealOpens) != 1 || !m.sealOpens[0].At.After(t0.AddDate(0, -24, 0)) {
		t.Errorf("seal_opens = %+v", m.sealOpens)
	}
}

func TestPeoplePruneSQL(t *testing.T) {
	assertGuardWords(t, sqlPrunePeople)
	assertGuardWords(t, sqlPruneSealOpens)
	assertGuardWords(t, sqlPrunePayerAnswers)
	if h := keepPlanSQL; !containsAll(h, "FROM people pp", "pp.member_id = members.id") {
		t.Error("keepPlanSQL does not guard people")
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}
