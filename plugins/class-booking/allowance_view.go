package main

import (
	"strconv"
	"time"
)

// allowanceQuote is the read-only quote of a signed-in customer's plan for a
// booking being looked at (allowanceQuoteSQL). Units are minutes for rooms
// and days for desk days. MemberPrice is the whole booking at the member
// price, Card what is left to pay once Use units come from the plan. Plan is
// "" without a spendable plan.
type allowanceQuote struct {
	Plan        string     `json:"plan"`
	Left        int        `json:"units_left"`
	Of          int        `json:"units_of"`
	Use         int        `json:"use"`
	MemberPrice int        `json:"member_price"`
	Card        int        `json:"card"`
	Percent     int        `json:"percent"`
	Unlimited   bool       `json:"unlimited"`
	Expires     *time.Time `json:"expires_at"`
}

// loadQuote asks what the customer's plan would do for units of kind 'hour'
// (minutes of a room whose price for them is price) or 'day' (days, price the
// price of one day). The answer only shows; the hold decides again.
func loadQuote(kind string, customer int64, units, price, step int) (*allowanceQuote, error) {
	applies := "room"
	if kind == "day" {
		applies = "day"
	}
	var q allowanceQuote
	if err := dbJSON(allowanceQuoteSQL(kind, applies), &q, customer, units, price, step); err != nil {
		return nil, err
	}
	if kind == "day" {
		q.Card = q.MemberPrice * (units - q.Use)
		q.MemberPrice *= units
	}
	return &q, nil
}

// quoteFor is loadQuote that fails open: a host error is logged and the page
// is the one a customer without a plan sees (nil).
func quoteFor(kind string, sess *customerSession, units, price int, s settings) *allowanceQuote {
	if sess == nil || price <= 0 {
		return nil
	}
	q, err := loadQuote(kind, sess.CustomerID, units, price, moneyStep(s.Currency))
	if err != nil {
		logStep("allowance quote", err)
		return nil
	}
	return q
}

// hoursLabel is minutes as hours: "2 h", "1.5 h".
func hoursLabel(mins int) string {
	return hoursNumber(mins) + " h"
}

func hoursNumber(mins int) string {
	if mins%60 == 0 {
		return strconv.Itoa(mins / 60)
	}
	return strconv.FormatFloat(float64(mins)/60, 'f', 1, 64)
}

// unitsLabel is units of the kind as the page says them: "2 h", "3 days".
func unitsLabel(kind string, n int) string {
	if kind == "hour" {
		return hoursLabel(n)
	}
	return strconv.Itoa(n) + " " + dayWord(n)
}

// periodMonth names the month the units of a lot were granted for: the month
// before the one they expire in (a plan renewing on 2 January grants
// December's units).
func periodMonth(expires time.Time, loc *time.Location) string {
	return expires.In(loc).AddDate(0, -1, 0).Format("January")
}

// applies reports whether the quote changes the page at all: the plan
// spends units or takes a member discount. A plan that does neither leaves the
// page as a customer without a plan sees it.
func (q *allowanceQuote) applies(price int) bool {
	return q != nil && q.Plan != "" && (q.Use > 0 || q.MemberPrice != price || q.Percent > 0)
}

// quoteLines are the plan's lines of a summary, label and value, for a
// booking of units of kind 'hour' (minutes) or 'day'. A line without a value
// is a sentence.
func quoteLines(q *allowanceQuote, kind string, units int, s settings) []map[string]string {
	var lines []map[string]string
	add := func(label, value string) { lines = append(lines, map[string]string{"label": label, "value": value}) }
	label := unitsLabel(kind, units)
	if q.Percent > 0 {
		label += " at member rate"
	}
	add(label, money(q.MemberPrice, s.Currency))
	if q.Use > 0 {
		add("From your included "+unitNoun(kind), "-"+unitsLabel(kind, q.Use))
	}
	add("To pay", money(q.Card, s.Currency))
	switch {
	case q.Unlimited:
		add("Your plan includes unlimited "+unitNoun(kind)+".", "")
	case q.Of > 0 && q.Expires != nil:
		note := "You have " + unitsNumber(kind, q.Left) + " of " + unitsNumber(kind, q.Of) + " " + planNoun(kind) + " left in " + periodMonth(*q.Expires, s.Loc) + "."
		if q.Use > 0 {
			note += " After this booking: " + unitsNumber(kind, q.Left-q.Use) + "."
		}
		add(note, "")
	}
	return lines
}

func unitNoun(kind string) string {
	if kind == "hour" {
		return "hours"
	}
	return "days"
}

// planNoun is what a plan's units are called in a balance sentence.
func planNoun(kind string) string {
	if kind == "hour" {
		return "room hours"
	}
	return "desk days"
}

func unitsNumber(kind string, n int) string {
	if kind == "hour" {
		return hoursNumber(n)
	}
	return strconv.Itoa(n)
}

// storedLines are the lines of a hold that was made: what the booking
// spent from the plan and what is left for the card, as stored.
func storedLines(kind string, used, card int, s settings) []map[string]string {
	var lines []map[string]string
	if used > 0 {
		lines = append(lines, map[string]string{"label": "From your included " + unitNoun(kind), "value": "-" + unitsLabel(kind, used)})
	}
	return append(lines, map[string]string{"label": "To pay", "value": money(card, s.Currency)})
}

// withAllowance is the section value of the plan lines; nil lines leave the
// page as it was.
func withAllowance(c map[string]any, lines []map[string]string) {
	if len(lines) > 0 {
		c["allowance"] = lines
	}
}

// accountAllowance is one kind of a plan's grants as /account reads it: what
// is left of the live lot and what it started with (minutes for hours), or
// the grant's size when no lot is live.
type accountAllowance struct {
	Kind      string     `json:"kind"`
	Unlimited bool       `json:"unlimited"`
	Left      int        `json:"units_left"`
	Of        int        `json:"units_of"`
	Expires   *time.Time `json:"expires_at"`
}

// planCard is the plan block of /account: the units left, the owner's member
// info and the members' event code (both only while the plan is active), and
// the two billing links when the portal is on. nil when there is nothing to
// say, which leaves the page as it was for a studio membership.
func planCard(allow []accountAllowance, renews *time.Time, active bool, info *string, portal bool, s settings) map[string]any {
	var lines []map[string]string
	for _, kind := range []string{"hour", "day"} {
		for _, a := range allow {
			if a.Kind != kind {
				continue
			}
			label, value := "Desk days left", strconv.Itoa(a.Left)+" of "+strconv.Itoa(a.Of)
			if kind == "hour" {
				label, value = "Room hours left", hoursNumber(a.Left)+" of "+hoursNumber(a.Of)
				end := a.Expires
				if end == nil {
					end = renews
				}
				if end != nil {
					label += " in " + periodMonth(*end, s.Loc)
				}
			}
			if a.Unlimited {
				label, value = "Unlimited "+planNoun(kind), ""
			}
			lines = append(lines, map[string]string{"label": label, "value": value})
		}
	}
	card := map[string]any{}
	if len(lines) > 0 {
		card["lines"] = lines
	}
	if active {
		if info != nil {
			if text := arrivalLines(*info); len(text) > 0 {
				card["info"] = text
			}
		}
		if s.MemberEventCode != "" {
			card["event_code"] = s.MemberEventCode
		}
	}
	if len(card) == 0 {
		return nil
	}
	card["portal"] = portal
	return card
}
