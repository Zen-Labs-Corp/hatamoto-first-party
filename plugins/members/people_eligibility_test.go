package main

import (
	"strings"
	"testing"
)

// A live per-person Junior plan: an adult cannot be added, whatever tier slug
// the form names, and no seat is billed.
func TestLivePlanRefusesIneligibleAdd(t *testing.T) {
	r := newQuantityRig(t, "kids", "1")
	_, _ = addPerson(1, "A", nil, ptr64(8), false)
	res := post("/prefs", personForm(r.csrf, "add", "household", "family", "name", "Dad", "dob", "1980-01-01", "conduct", "1"), r.cookies)
	if !strings.Contains(loc(res), "e=age") || len(r.m.people) != 1 || len(r.posts()) != 0 {
		t.Errorf("%q, %d people, %d updates", loc(res), len(r.m.people), len(r.posts()))
	}
	// A fitting child is added on the plan's tier, not the posted one.
	post("/prefs", personForm(r.csrf, "add", "household", "family", "name", "Kid", "dob", "2016-07-08", "parental", "1", "conduct", "1"), r.cookies)
	if len(r.m.people) != 2 || r.m.people[1].TierID == nil || *r.m.people[1].TierID != 8 {
		t.Errorf("people = %+v", r.m.people)
	}
}

// A live plan's birth dates are locked.
func TestLivePlanRefusesDOBChange(t *testing.T) {
	r := newQuantityRig(t, "kids", "1")
	dob := "2016-07-08"
	id, _ := addPerson(1, "A", &dob, ptr64(8), false)
	res := post("/prefs", personForm(r.csrf, "edit", "id", itoa(id), "name", "A", "dob", "2010-01-01", "parental", "1", "conduct", "1"), r.cookies)
	if !strings.Contains(loc(res), "e=dob") || *r.m.person(1, id).DOB != dob {
		t.Errorf("%q %v", loc(res), r.m.person(1, id).DOB)
	}
}

// People without a date of birth count as adults against a family cap, on
// add and at checkout.
func TestFamilyCapCountsUnknownDOB(t *testing.T) {
	_, m, cookies, csrf := personSetup(t)
	for i := 0; i < 2; i++ {
		post("/prefs", personForm(csrf, "add", "household", "cap", "name", "P", "conduct", "1"), cookies)
	}
	res := post("/prefs", personForm(csrf, "add", "household", "cap", "name", "P", "conduct", "1"), cookies)
	if !strings.Contains(loc(res), "e=adults") || len(m.people) != 2 {
		t.Errorf("%q %d", loc(res), len(m.people))
	}
	// Checkout counts them too.
	_, _ = addPerson(1, "X", nil, ptr64(10), false)
	_, _ = addPerson(1, "Y", nil, ptr64(10), false)
	_, _ = addPerson(1, "Z", nil, ptr64(10), false)
	ct := tier{ID: 10, Slug: "cap", Pricing: pricingFamily, MaxAdults: i64Int(2)}
	if _, msg, _ := householdCount(ct, 1, settings{}, now()); msg == "" {
		t.Error("checkout let three people without a DOB onto a 2-adult plan")
	}
}
