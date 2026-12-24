package main

import "time"

// planCard is the plan as the account page shows it.
type planCard struct {
	Title      string // "Free member", or "<tier>, yearly"
	Price      string // "EUR 90", empty for free and comps
	Line       string // renewal, end, payment or comp line
	ManageHref string // the billing portal route, only with a Stripe customer
	PlansHref  string // the plans page, for a free member
	Free       bool
}

const (
	cardDate   = "2 Jan 2006"
	portalPath = "/p/members/portal"
)

// planCardFor describes a member's plan at now. t is the tier of the plan (or of
// the comp) and may be nil, then the slug is used. A subscription that still
// grants access is shown before a comp; everything else is the free plan.
func planCardFor(p planState, t *tier, at time.Time, graceDays int) planCard {
	c := planCard{Title: "Free member", Free: true, PlansHref: pathSubscribe}
	if p.CustomerID != "" {
		c.ManageHref = portalPath
	}
	sub := p
	sub.CompTier, sub.CompUntil = "", nil
	if subPaid, _ := holdsPaid(sub, at, graceDays); subPaid {
		c.Free, c.PlansHref = false, ""
		c.Title = tierLabel(p.Tier, t)
		switch p.Interval {
		case "year":
			c.Title += ", yearly"
		case "month":
			c.Title += ", monthly"
		}
		c.Price = tierPrice(t, p.Interval)
		c.Line = subscriptionLine(p)
		return c
	}
	if paid, _ := holdsPaid(planState{CompTier: p.CompTier, CompUntil: p.CompUntil}, at, graceDays); paid {
		c.Free, c.PlansHref = false, ""
		c.Title = "Complimentary"
		if p.CompTier != "" {
			c.Title = tierLabel(p.CompTier, t)
		}
		c.Line = "Complimentary"
		if p.CompUntil != nil {
			c.Line += " until " + p.CompUntil.UTC().Format(cardDate)
		}
	}
	return c
}

func tierLabel(slug string, t *tier) string {
	if t != nil && t.Name != "" {
		return t.Name
	}
	return slug
}

// tierPrice is the amount the plan costs per interval, from the tier row.
func tierPrice(t *tier, interval string) string {
	if t == nil {
		return ""
	}
	amount := t.Monthly
	if interval == "year" {
		amount = t.Annual
	}
	if amount == nil {
		return ""
	}
	return shortAmount(*amount, t.Currency)
}

func subscriptionLine(p planState) string {
	end := ""
	if p.PeriodEnd != nil {
		end = " " + p.PeriodEnd.UTC().Format(cardDate)
	}
	switch {
	case p.Status == "past_due":
		return "Payment failed: update your card"
	case p.Status == "canceled" || p.CancelAtEnd:
		return "Ends" + end
	case p.Status == "trialing":
		return "Trial ends" + end
	case end != "":
		return "Renews" + end
	}
	return ""
}

// accountPlan adds the plan card to the account content. A host error leaves
// the free card: the page never fails because of the plan.
func accountPlan(c map[string]any, memberID int64) {
	p, err := planOf(memberID)
	if err != nil {
		logWarn("account: plan " + hostCode(err))
		return
	}
	grace := defaultGraceDays
	var t *tier
	slug := p.Tier
	if slug == "" {
		slug = p.CompTier
	}
	if p.Status != "" || p.CompTier != "" || p.CompUntil != nil {
		if s, err := loadSettings(); err == nil {
			grace = s.graceDays()
		}
		if slug != "" {
			if t, err = tierBySlug(slug); err != nil {
				logWarn("account: tier " + hostCode(err))
			}
		}
	}
	card := planCardFor(p, t, now(), grace)
	c["plan"] = card.Title
	if card.Price != "" {
		c["plan_price"] = card.Price
	}
	if card.Line != "" {
		c["plan_line"] = card.Line
	}
	meta := card.Price
	if meta != "" {
		switch p.Interval {
		case "year":
			meta += " a year"
		case "month":
			meta += " a month"
		}
	}
	if card.Line != "" {
		if meta != "" {
			meta += " · "
		}
		meta += card.Line
	}
	if meta != "" {
		c["plan_meta"] = meta
	}
	if card.ManageHref != "" {
		c["manage_href"] = card.ManageHref
	}
	if card.PlansHref != "" {
		if card.Free && card.ManageHref == "" && coursesActive() && !sellsPlans() {
			c["no_plan"] = true
		} else {
			c["plans_href"] = card.PlansHref
		}
	}
}

// sellsPlans is false only when the tiers read and none is on offer; an error
// keeps the plan line and link as before.
func sellsPlans() bool {
	tiers, err := offeredTiers()
	if err != nil {
		logWarn("account: tiers " + hostCode(err))
		return true
	}
	return len(tiers) > 0
}

// coursesActive is true when course features run; any error answers false, so
// the plan line stays as it was before courses.
func coursesActive() bool {
	cfg, err := loadSettings()
	if err != nil {
		return false
	}
	on, err := courseOn(cfg)
	return err == nil && on
}
