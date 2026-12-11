package main

import (
	"strconv"
	"strings"
)

// pricingContent is the members_pricing section: the tiers a visitor can buy
// now. Archived tiers, tiers without a price and founding tiers at their cap
// are left out. It is nil when the tiers cannot be read, so the page stays as
// it was.
func pricingContent(sess *session, from string, s settings) map[string]any {
	tiers, err := listTiers(false)
	if err != nil {
		logWarn("pricing: tiers " + hostCode(err))
		return nil
	}
	out := []map[string]any{}
	var first *tier
	for _, t := range tiers {
		if t.Monthly == nil && t.Annual == nil {
			continue
		}
		if t.Founding && t.FoundingCap != nil {
			taken, err := foundingTaken(t.Slug)
			if err != nil {
				logWarn("pricing: founding " + hostCode(err))
				return nil
			}
			if taken >= *t.FoundingCap {
				continue
			}
		}
		if first == nil {
			f := t
			first = &f
		}
		out = append(out, tierCard(t))
	}
	c := map[string]any{"payments_ready": s.stripeReady(), "email_needed": sess == nil, "tiers": out}
	// The first listed tier is the pre-selected one: its after-trial price is the footnote.
	if first != nil && first.TrialDays > 0 && first.Annual != nil {
		c["then"] = "Then " + shortAmount(*first.Annual, first.Currency) + " a year."
	}
	if p := pathOrEmpty(from); p != "" {
		c["from"] = p
	} else {
		c["from"] = "/"
	}
	return c
}

// tierCard is one tier as the pricing section prints it.
func tierCard(t tier) map[string]any {
	monthly, annual := "Annual only", "Monthly only"
	if t.Monthly != nil {
		monthly = shortAmount(*t.Monthly, t.Currency) + " a month"
	}
	if t.Annual != nil {
		annual = shortAmount(*t.Annual, t.Currency) + " a year (" + shortAmount(*t.Annual/12, t.Currency) + " a month)"
	}
	c := map[string]any{"slug": t.Slug, "name": t.Name, "monthly": monthly, "annual": annual}
	if t.TrialDays > 0 {
		c["trial"] = strconv.Itoa(t.TrialDays) + " days free"
		if t.TrialDays == 1 {
			c["trial"] = "1 day free"
		}
	}
	var benefits []string
	for _, line := range strings.Split(t.Benefits, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			benefits = append(benefits, line)
		}
	}
	if len(benefits) > 0 {
		c["benefits"] = benefits
	}
	return c
}
