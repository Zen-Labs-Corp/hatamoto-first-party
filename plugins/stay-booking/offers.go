package main

import (
	"hatamoto.dev/sdk"
)

const (
	offerSchema = "offer"
	offerLimit  = 100 // one page of published offers
)

// offerForRate finds the published offer whose rate_code is the plan code and
// whose dates include today (the hotel's date, YYYY-MM-DD). An offer link
// arrives as /book?rate=<rate_code>. A code that is not a plan code, no match,
// an expired offer or a host error is "no offer": the page is a normal search.
func offerForRate(code, today string) (title, slug string, ok bool) {
	if !rateCodeRe.MatchString(code) {
		return "", "", false
	}
	var res struct {
		Items []roomEntry `json:"items"` // the same entity shape as a room entry
	}
	args := map[string]any{"schema_slug": offerSchema, "status": "published", "limit": offerLimit}
	if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
		return "", "", false
	}
	for _, e := range res.Items {
		if rc, _ := e.Attributes["rate_code"].(string); rc != code || e.Status != "published" || e.Slug == "" {
			continue
		}
		if from, _ := e.Attributes["valid_from"].(string); from != "" && today < dayOf(from) {
			continue
		}
		if to, _ := e.Attributes["valid_to"].(string); to != "" && today > dayOf(to) {
			continue
		}
		return e.Name, e.Slug, true
	}
	return "", "", false
}

// dayOf is the date part of a date or timestamp value.
func dayOf(v string) string {
	if len(v) > len(dateLayout) {
		return v[:len(dateLayout)]
	}
	return v
}

// offerTitle is the banner text of the rate of a link, "" for none.
func offerTitle(rate, today string) string {
	if rate == "" {
		return ""
	}
	title, _, _ := offerForRate(rate, today)
	return title
}
