package main

import (
	"fmt"
	"time"
)

// The people block of /account: who is on the membership, the form to add
// someone, and the way to pay for a household tier. It is shown only to the
// signed-in payer, never on a public page, and carries no sealed value (only
// whether one is on file).

// peopleContent is the account's people block, nil when the member has no
// household tier in play: the tier asked for by ?join=, else the tier of
// the plan.
func peopleContent(sess *session, s settings, household string) map[string]any {
	t, plan := householdTier(sess, household)
	if t == nil {
		return nil
	}
	people, err := peopleOf(sess.MemberID)
	if err != nil {
		logWarn("account: people " + hostCode(err))
		return nil
	}
	month, day := s.ageCutoff()
	at := now()
	cutoff := seasonCutoff(month, day, at)
	groups := s.ageGroups()
	rows := make([]map[string]any, len(people))
	var problems []string
	adults := 0
	for i, p := range people {
		row := map[string]any{"id": p.ID, "name": p.Name, "payer": p.IsPayer, "has_emergency": p.HasEmergency, "has_medical": p.HasMedical}
		var dob *time.Time
		if p.DOB != nil {
			if d, err := time.Parse("2006-01-02", *p.DOB); err == nil {
				dob = &d
				row["dob"] = d.Format("2 Jan 2006")
				if g := ageGroupOf(groups, ageOn(d, cutoff)); g != "" {
					row["group"] = g
				}
				if adult(d, at) {
					adults++
				} else if c, ok := p.Consents["parental"]; !ok || !c.Granted {
					row["parental_missing"] = true
				}
			}
		}
		if v := s.conductVersion(); v > 0 {
			if c, ok := p.Consents["conduct"]; !ok || !c.Granted || c.Version < v {
				row["reaccept"] = true
			}
		}
		if ok, why := eligible(*t, dob, cutoff); !ok {
			problems = append(problems, p.Name+": "+why)
		}
		rows[i] = row
	}
	if t.Pricing == pricingFamily && t.MaxAdults != nil && adults > *t.MaxAdults {
		problems = append(problems, fmt.Sprintf("At most %d adults on a %s membership.", *t.MaxAdults, t.Name))
	}
	c := map[string]any{
		"tier": t.Slug, "tier_name": t.Name, "per_person": t.Pricing == pricingPerson,
		"count": len(people), "max": maxPeople, "people": rows, "csrf": sess.CSRF,
		"can_add": len(people) < maxPeople, "no_payer": !hasPayer(people),
	}
	if t.MaxAdults != nil && t.Pricing == pricingFamily {
		c["max_adults"] = *t.MaxAdults
	}
	if t.MinAge != nil {
		c["min_age"] = *t.MinAge
	}
	if t.MaxAge != nil {
		c["max_age"] = *t.MaxAge
	}
	d := normaliseFields(s.DirectoryFields)
	c["person_fields"] = questionFields(d.registration(scopeEachPerson), nil)
	if own, sealed, err := payerAnswers(sess.MemberID); err != nil {
		logWarn("account: payer answers " + hostCode(err))
	} else if fields := questionFields(d.registration(scopePayer), own); len(fields) > 0 {
		for _, f := range fields {
			f["on_file"] = contains(sealed, f["key"].(string))
		}
		c["payer_fields"] = fields
	}
	if v := s.conductVersion(); v > 0 {
		c["conduct"] = map[string]any{"version": v, "url": s.ConductURL}
	}
	if paid, tiers := holdsPaid(plan, at, s.graceDays()); paid && contains(tiers, t.Slug) {
		c["covered"] = "Covered by your " + t.Name + " membership"
		if plan.PeriodEnd != nil {
			c["covered"] = "You're members for " + seasonLabel(cutoff) + ", until " + plan.PeriodEnd.Format("2 January 2006") + ", covered by your " + t.Name + " membership"
		}
		if len(people) > 0 {
			c["members"] = rows
			c["covered_by"] = "covered by " + payerPossessive(people) + " " + t.Name + " membership"
		}
	} else if len(people) > 0 {
		if len(problems) > 0 {
			c["problems"] = problems
		} else if intervals := payIntervals(*t); len(intervals) > 0 {
			c["pay"] = map[string]any{"tier": t.Slug, "intervals": intervals}
		}
	}
	return c
}

// householdTier is the household tier in play and the member's plan.
func householdTier(sess *session, household string) (*tier, planState) {
	plan, err := planOf(sess.MemberID)
	if err != nil {
		logWarn("account: plan " + hostCode(err))
		return nil, planState{}
	}
	slug := household
	if slug == "" || !tierSlugRe.MatchString(slug) {
		if slug = plan.Tier; slug == "" {
			slug = plan.CompTier
		}
	}
	if slug == "" {
		return nil, plan
	}
	t, err := tierBySlug(slug)
	if err != nil {
		logWarn("account: tier " + hostCode(err))
		return nil, plan
	}
	if t == nil || t.Archived || !t.household() {
		return nil, plan
	}
	return t, plan
}

// seasonLabel names the season that starts at cutoff: "2026/27".
func seasonLabel(cutoff time.Time) string {
	return fmt.Sprintf("%d/%02d", cutoff.Year(), (cutoff.Year()+1)%100)
}

// payerPossessive is "<payer>'s", "your" when no person is marked as the payer.
func payerPossessive(people []person) string {
	for _, p := range people {
		if p.IsPayer {
			return p.Name + "'s"
		}
	}
	return "your"
}

func hasPayer(people []person) bool {
	for _, p := range people {
		if p.IsPayer {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// questionFields are the registration questions the member answers (office-only
// ones are the office's), with the current plain value of each.
func questionFields(fields []directoryField, have map[string]string) []map[string]any {
	var out []map[string]any
	for _, f := range fields {
		if f.OfficeOnly {
			continue
		}
		field := map[string]any{"key": f.Key, "label": f.Label, "kind": f.Kind, "sensitive": f.Sensitive, "value": have[f.Key]}
		if len(f.Options) > 0 {
			opts := make([]map[string]any, len(f.Options))
			for i, o := range f.Options {
				opts[i] = map[string]any{"value": o, "on": have[f.Key] == o}
			}
			field["options"] = opts
		}
		out = append(out, field)
	}
	return out
}

// payIntervals are the billing periods the tier sells and Stripe has priced.
func payIntervals(t tier) []map[string]any {
	var out []map[string]any
	for _, x := range []struct{ value, label string }{{"month", "Monthly"}, {intervalQuarter, "Every 3 months"}, {"year", "Yearly"}} {
		if _, ok := t.priceFor(x.value); ok {
			out = append(out, map[string]any{"value": x.value, "label": x.label})
		}
	}
	if len(out) > 0 {
		out[0]["first"] = true
	}
	return out
}
