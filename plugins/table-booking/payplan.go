package main

import (
	"math"
	"strings"
	"time"
)

// A payment plan is decided here, on the server, from the rules the owner set
// and the published experience entry. No price, amount or rule comes from a
// request: the plan is written onto the booking with the hold.

// payRule is one deposit or guarantee rule. A nil bound matches everything.
type payRule struct {
	ID                 int64
	Priority, PartyMin int
	PartyMax           *int
	ServiceID          *int64
	Weekdays           []int // empty = every day
	FirstDay, LastDay  *civilDate
	Kind               string // deposit | guarantee
	PerGuest           int64
	CancelHours        *int
}

const rulesSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', id, 'priority', priority, 'party_min', party_min, 'party_max', party_max,
 'service_id', service_id, 'weekdays', weekdays, 'first_day', first_day::text, 'last_day', last_day::text, 'kind', kind,
 'per_guest_cents', per_guest_cents, 'cancel_hours', cancel_hours) ORDER BY priority, id), '[]'::jsonb)
FROM tb_payment_rules WHERE online`

// loadRules reads the online rules in matching order. An empty answer means no
// payment is asked for anything.
func loadRules() ([]payRule, error) {
	var docs []struct {
		ID          int64   `json:"id"`
		Priority    int     `json:"priority"`
		PartyMin    int     `json:"party_min"`
		PartyMax    *int    `json:"party_max"`
		ServiceID   *int64  `json:"service_id"`
		Weekdays    []int   `json:"weekdays"`
		FirstDay    *string `json:"first_day"`
		LastDay     *string `json:"last_day"`
		Kind        string  `json:"kind"`
		PerGuest    int64   `json:"per_guest_cents"`
		CancelHours *int    `json:"cancel_hours"`
	}
	if err := dbJSON(rulesSQL, &docs); err != nil {
		return nil, err
	}
	rules := make([]payRule, 0, len(docs))
	for _, d := range docs {
		r := payRule{ID: d.ID, Priority: d.Priority, PartyMin: d.PartyMin, PartyMax: d.PartyMax, ServiceID: d.ServiceID,
			Weekdays: d.Weekdays, Kind: d.Kind, PerGuest: d.PerGuest, CancelHours: d.CancelHours}
		if d.FirstDay != nil {
			if c, ok := parseDate(*d.FirstDay); ok {
				r.FirstDay = &c
			}
		}
		if d.LastDay != nil {
			if c, ok := parseDate(*d.LastDay); ok {
				r.LastDay = &c
			}
		}
		rules = append(rules, r)
	}
	return rules, nil
}

// priceOption is a named price of an experience, in minor units.
type priceOption struct {
	Label string
	Cents int64
}

// expView is an experience: when and where from the plugin row, what it sells
// from the published entry with the same code.
type expView struct {
	ID        int64
	Code      string
	Name      string
	ServiceID int64
	AreaID    *int64
	Weekdays  []int
	Times     []string // local HH:MM
	// From the entry:
	PerPerson            int64 // base price; the first option's when HasBase is false
	HasBase              bool  // the entry sets price_per_person
	Options              []priceOption
	GuestsMin, GuestsMax int
	Minutes              int
	ConfirmText          string
}

const experienceSQL = `SELECT to_jsonb(e) FROM tb_experiences e WHERE code = $1 AND online`

const experienceSchema = "experience"

// loadExperience reads the online experience row and its published entry. Any
// failure, a missing entry or an unreadable price gives nil, false: an
// experience is never sold without a price the owner published.
func loadExperience(code string, s engineSettings) (*expView, bool) {
	var row struct {
		ID        int64    `json:"id"`
		Code      string   `json:"code"`
		Name      string   `json:"name"`
		ServiceID int64    `json:"service_id"`
		AreaID    *int64   `json:"area_id"`
		Weekdays  []int    `json:"weekdays"`
		Times     []string `json:"times"`
	}
	if err := dbJSON(experienceSQL, &row, code); err != nil || row.ID == 0 {
		return nil, false
	}
	entries, err := listEntries(experienceSchema)
	if err != nil {
		logStep("experience entries", err)
		return nil, false
	}
	for _, e := range entries {
		if e.Status != "published" || attrString(e.Attributes["code"]) != code {
			continue
		}
		x := &expView{ID: row.ID, Code: row.Code, Name: row.Name, ServiceID: row.ServiceID, AreaID: row.AreaID,
			Weekdays: row.Weekdays, Times: row.Times, GuestsMin: 1, GuestsMax: 50, Minutes: 120,
			ConfirmText: strings.TrimSpace(attrString(e.Attributes["confirm_text"]))}
		var ok bool
		if x.PerPerson, x.HasBase, x.Options, ok = expPrices(e.Attributes, s.Currency); !ok {
			return nil, false
		}
		if n, ok := attrNum(e.Attributes["guests_min"], 1, 50); ok {
			x.GuestsMin = n
		}
		if n, ok := attrNum(e.Attributes["guests_max"], 1, 50); ok {
			x.GuestsMax = n
		}
		if n, ok := attrNum(e.Attributes["duration_minutes"], 15, 720); ok {
			x.Minutes = n
		}
		return x, true
	}
	return nil, false
}

// expPrices reads the prices of an experience entry. Every option needs a label of
// 1 to 60 bytes and a valid price. Without price_per_person the first option priced above
// zero is the base price (0 when every option is free; hasBase false); a price_per_person that is set must be valid.
func expPrices(a map[string]any, cur string) (base int64, hasBase bool, opts []priceOption, ok bool) {
	list, _ := a["price_options"].([]any)
	for _, o := range list {
		m, _ := o.(map[string]any)
		label := strings.TrimSpace(attrString(m["label"]))
		cents, valid := toMinor(attrString(m["price"]), cur)
		if label == "" || len(label) > 60 || !valid {
			return 0, false, nil, false
		}
		opts = append(opts, priceOption{label, cents})
	}
	raw := attrString(a["price_per_person"])
	if raw == "" {
		if len(opts) == 0 {
			return 0, false, nil, false
		}
		for _, o := range opts {
			if o.Cents > 0 {
				return o.Cents, false, opts, true
			}
		}
		return 0, false, opts, true
	}
	c, valid := toMinor(raw, cur)
	if !valid {
		return 0, false, nil, false
	}
	return c, true, opts, true
}

// attrNum reads a whole number from an entry attribute, clamped to lo..hi.
func attrNum(v any, lo, hi int) (int, bool) {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return int(max(float64(lo), min(float64(hi), math.Trunc(f)))), true
}

// payPlan is what a booking owes, fixed at hold time. The zero Kind is none.
type payPlan struct {
	Kind                          string // none | deposit | guarantee | prepaid
	RuleID                        *int64
	ExpID                         *int64
	ExpName, Option               string
	PerGuest, PayCents, NoShowFee int64
	Currency                      string
	CancelBy                      time.Time  // zero = none
	Counts                        []optCount // the stored counts the plan was priced from; nil = not priced from counts
	Units                         []int64    // price of each guest of a mixed party, dearest first; nil = PerGuest each
}

// countsJSON is Counts for the database, nil (SQL null) when there are none.
func (p payPlan) countsJSON() any {
	if p.Counts == nil {
		return nil
	}
	return jsonText(p.Counts)
}

// unitsJSON is Units for the database, nil (SQL null) when there are none.
func (p payPlan) unitsJSON() any {
	if p.Units == nil {
		return nil
	}
	return jsonText(p.Units)
}

// matches reports whether the rule applies to this service, local day and party.
func (r payRule) matches(svcID int64, day civilDate, party int) bool {
	if party < r.PartyMin || (r.PartyMax != nil && party > *r.PartyMax) {
		return false
	}
	if r.ServiceID != nil && *r.ServiceID != svcID {
		return false
	}
	if len(r.Weekdays) > 0 {
		found := false
		for _, w := range r.Weekdays {
			if w == day.isoWeekday() {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	if r.FirstDay != nil && day.key() < r.FirstDay.key() {
		return false
	}
	return r.LastDay == nil || day.key() <= r.LastDay.key()
}

// planFor is the plan of an ordinary booking: the first rule by (priority, id)
// that matches, else none. The inputs are the server's own, never the request's.
func planFor(rules []payRule, svcID int64, start time.Time, party int, s engineSettings) payPlan {
	none := payPlan{Kind: "none", Currency: s.Currency}
	day := dateOf(start.In(s.Loc))
	for _, r := range rules {
		if !r.matches(svcID, day, party) {
			continue
		}
		total := int64(party) * r.PerGuest
		if total <= 0 || total > maxTotalCents {
			return none
		}
		hours := s.CancelHours
		if r.CancelHours != nil {
			hours = *r.CancelHours
		}
		id := r.ID
		p := payPlan{Kind: r.Kind, RuleID: &id, PerGuest: r.PerGuest, Currency: s.Currency,
			CancelBy: start.Add(-time.Duration(hours) * time.Hour)}
		if r.Kind == "guarantee" {
			p.NoShowFee = total
		} else {
			p.PayCents = total
		}
		return p
	}
	return none
}

// expPlan is the plan of an experience booking. option "" is the price per
// person; a label must be one of the entry's options. A free experience or a
// total above the cap is refused or none.
func expPlan(x *expView, option string, start time.Time, party int, s engineSettings) (payPlan, bool) {
	unit := x.PerPerson
	if option != "" {
		found := false
		for _, o := range x.Options {
			if o.Label == option {
				unit, found = o.Cents, true
				break
			}
		}
		if !found {
			return payPlan{}, false
		}
	}
	total := int64(party) * unit
	if party < 1 || total > maxTotalCents {
		return payPlan{}, false
	}
	if total == 0 {
		return payPlan{Kind: "none", Currency: s.Currency}, true
	}
	id := x.ID
	return payPlan{Kind: "prepaid", ExpID: &id, ExpName: x.Name, Option: option, PerGuest: unit, PayCents: total,
		Currency: s.Currency, CancelBy: start.Add(-time.Duration(s.CancelHours) * time.Hour)}, true
}
