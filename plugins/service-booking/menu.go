package main

import (
	"encoding/json"
)

// priceFacts is what the menu needs to price one service: the entry-level
// from price and the lowest and highest price among the active, bookable
// people who do it (their own price, else the service's).
type priceFacts struct {
	Active   bool   `json:"active"`
	Bookable bool   `json:"bookable"`
	From     *int64 `json:"from"`
	Lo       *int64 `json:"lo"`
	Hi       *int64 `json:"hi"`
}

const priceFactsSQL = `SELECT jsonb_build_object('active', s.active, 'bookable', s.bookable_online, 'from', s.price_from_cents,
  'lo', min(coalesce(x.price_cents, s.price_from_cents)), 'hi', max(coalesce(x.price_cents, s.price_from_cents)))
FROM sbk_services s
LEFT JOIN (SELECT ss.service_id, ss.price_cents FROM sbk_staff_services ss
  JOIN sbk_staff st ON st.id = ss.staff_id AND st.active AND st.bookable) x ON x.service_id = s.service_id
WHERE s.service_id = $1 GROUP BY s.service_id`

// loadPriceFacts makes one db.query. ok is false when the id is not a
// service id (no host call), the host fails or there is no such row.
func loadPriceFacts(id string) (f priceFacts, ok bool, err error) {
	if !serviceIDPattern.MatchString(id) {
		return f, false, nil
	}
	if err := dbJSON(priceFactsSQL, &f, id); err != nil {
		return priceFacts{}, false, err
	}
	return f, true, nil
}

// priceText is the menu's price: "X to Y" when the entry sets a higher
// price_to, "from L" when the people's prices differ, else the single price;
// "" when there is none. Bare amounts, no currency code.
func priceText(f priceFacts, toCents int64, hasTo bool, cur string) string {
	switch {
	case hasTo && f.From != nil && toCents > *f.From:
		return plainAmount(*f.From, cur) + " to " + plainAmount(toCents, cur)
	case f.Lo != nil && f.Hi != nil && *f.Lo != *f.Hi:
		return "from " + plainAmount(*f.Lo, cur)
	case f.Lo != nil:
		return plainAmount(*f.Lo, cur)
	case f.From != nil:
		return plainAmount(*f.From, cur)
	}
	return ""
}

// priceToArg reads the optional price_to template argument (whole units): a
// JSON number or a numeric string. ok is false for null, "" or anything else.
func priceToArg(raw json.RawMessage, cur string) (cents int64, ok bool) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return 0, false
	}
	return attrCents(v, cur)
}
