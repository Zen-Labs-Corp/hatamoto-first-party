package main

import (
	"math"
	"strings"
)

// maxChips is how many chips a card keeps.
const maxChips = 3

// entryCard is the card data of a row, kept in lst_entries.ld under "card": the
// words a search card or an alert mail shows besides the title.
type entryCard struct {
	Company string   `json:"company,omitempty"`
	Place   string   `json:"place,omitempty"`
	Chips   []string `json:"chips,omitempty"`  // at most maxChips, display words
	Period  string   `json:"period,omitempty"` // lower case unit of the amount role: year, month, day, hour
}

// cardFor reads the role attributes (ldRole): the company from the organisation
// name, the place from the town attribute else the locality, the chips from the
// work mode then the employment type, and the period from the amount role. It
// is nil when there is nothing to show.
func cardFor(attrs map[string]any, s settings, facets map[string]any) *entryCard {
	text := func(v any) string { return capRunes(plainText(attrText(v), false), 80) }
	c := entryCard{Company: text(facets[ldRole.OrgName]), Place: text(attrs[s.attr("town_attr")])}
	if c.Place == "" {
		c.Place = text(facets[ldRole.Locality])
	}
	for _, v := range []any{facets[ldRole.Mode], facets["employment_type"]} {
		if w := text(strings.ToLower(attrText(v))); w != "" && len(c.Chips) < maxChips {
			c.Chips = append(c.Chips, humanise(w))
		}
	}
	if amount := amountOf(facets); amount != nil {
		if v, ok := amount["value"].(map[string]any); ok {
			c.Period = strings.ToLower(text(v["unitText"]))
		}
	}
	if c.Company == "" && c.Place == "" && len(c.Chips) == 0 && c.Period == "" {
		return nil
	}
	return &c
}

// rolePrice is the amount role as a price: the minimum, else the maximum, in
// minor units, and its currency. nil when the entry has no single amount role.
func rolePrice(facets map[string]any) (minor *int64, currency string) {
	amount := amountOf(facets)
	if amount == nil {
		return nil, ""
	}
	value, _ := amount["value"].(map[string]any)
	v, ok := value["minValue"].(float64)
	if !ok {
		v, _ = value["maxValue"].(float64)
	}
	if math.IsNaN(v) || v < 0 || v >= maxUnits {
		return nil, ""
	}
	m := int64(math.Round(v * 100))
	cur, _ := amount["currency"].(string)
	return &m, cur
}
