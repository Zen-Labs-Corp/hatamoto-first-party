package main

import (
	"fmt"
	"time"
)

// householdCount checks the people on a membership against a household tier
// and answers the quantity to bill: the number of people for a per-person
// tier, 1 for a family tier. msg is a sentence for the payer when the people do
// not fit; err is a store error. Everything comes from the stored people and
// the tier, never from the request.
func householdCount(t tier, memberID int64, s settings, at time.Time) (n int, msg string, err error) {
	people, err := peopleOf(memberID)
	if err != nil {
		return 0, "", err
	}
	if len(people) == 0 {
		return 0, "Add at least one person.", nil
	}
	month, day := s.ageCutoff()
	cutoff := seasonCutoff(month, day, at)
	for _, p := range people {
		var dob *time.Time
		if p.DOB != nil {
			if d, err := time.Parse("2006-01-02", *p.DOB); err == nil {
				dob = &d
			}
		}
		if ok, _ := eligible(t, dob, cutoff); !ok {
			return 0, p.Name + " cannot join this plan.", nil
		}
		if dob != nil && !adult(*dob, at) {
			if c, ok := p.Consents["parental"]; !ok || !c.Granted {
				return 0, p.Name + " needs a parent or guardian's consent.", nil
			}
		}
	}
	if adults := countAdults(people, at); t.Pricing == pricingFamily && t.MaxAdults != nil && adults > *t.MaxAdults {
		return 0, fmt.Sprintf("This plan allows at most %d adults.", *t.MaxAdults), nil
	}
	if t.Pricing == pricingPerson {
		return len(people), "", nil
	}
	return 1, "", nil
}

// countAdults counts the adults among people. A person without a date of
// birth counts as an adult, so a blank field cannot dodge a family cap.
func countAdults(people []person, at time.Time) int {
	n := 0
	for _, p := range people {
		if p.DOB == nil {
			n++
		} else if d, err := time.Parse("2006-01-02", *p.DOB); err != nil || adult(d, at) {
			n++
		}
	}
	return n
}
