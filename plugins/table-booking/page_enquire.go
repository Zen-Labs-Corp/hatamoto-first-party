package main

import (
	"strconv"

	"hatamoto.dev/sdk"
)

const pathEnquireSent = "/enquire/sent"

// enquiryText is the fixed text of each step code of the enquiry flow; the
// query is never echoed.
var enquiryText = map[string]string{
	"date":     "Please choose a date from today on.",
	"party":    "Please give the number of guests.",
	"space":    "Please choose a space from the list.",
	"occasion": "Please keep the occasion to 80 characters.",
	"budget":   "Please keep the budget to 40 characters.",
	"notes":    "Please keep the note to 1000 characters.",
	"limit":    "We already have several enquiries from this email today. Please contact us.",
	"busy":     "We are receiving many enquiries right now. Please try again later or contact us.",
	"error":    "Something went wrong. Please try again.",
}

// enquiryStep is the message of a step code: an enquiry text, a field problem
// (name, email, phone) or "" for any other value.
func enquiryStep(code string) string {
	if m, ok := enquiryText[code]; ok {
		return m
	}
	switch code {
	case "name", "email", "phone":
		return fieldText[code]
	}
	return ""
}

// pageEnquire is /enquire: the request form, prefilled from the query. An
// unknown space is dropped, never echoed. A host error leaves the page as it
// was, with the fallback text of its kit page.
func pageEnquire(p sdk.PageContext, s engineSettings) sdk.PageContext {
	key, err := hmacKey()
	if err != nil {
		return p
	}
	f := readFlow(func(k string) string { return p.Query[k] })
	c := map[string]any{
		"venue": venueName(s), "time": f.Time, "ft": formToken(key), "message": enquiryStep(p.Query["step"]),
		"min_date": today(s.Loc).String(), "contact": contactLine(s),
	}
	if f.HasDate {
		c["date"] = f.Date.String()
	}
	if f.Party > 0 {
		c["party"] = strconv.Itoa(f.Party)
	}
	list, err := listSpaces()
	if err != nil {
		logStep("page spaces", err)
	}
	var spaces []map[string]any
	for _, sp := range list {
		sel := sp.Slug == p.Query["space"]
		spaces = append(spaces, map[string]any{"slug": sp.Slug, "name": sp.Name, "selected": sel})
		if sel {
			c["space"] = sp.Slug
		}
	}
	if len(spaces) > 0 {
		c["spaces"] = spaces
	}
	return placeBlock(p, "tb_enquiry", c)
}

// sentText is the fixed text of the page after an enquiry or a deposit.
var sentText = map[string]string{
	"paid":   "Thank you. Your deposit is paid and the date is held for you.",
	"unpaid": "The payment was not completed. The link in our email still works until it expires.",
	"":       "Thank you. We reply within one working day. Nothing is booked or charged yet.",
}

// pageEnquirySent is /enquire/sent: a fixed text per step, no host call beyond
// the settings.
func pageEnquirySent(p sdk.PageContext, s engineSettings) sdk.PageContext {
	text, ok := sentText[p.Query["step"]]
	if !ok {
		text = sentText[""]
	}
	return placeBlock(p, "tb_enquiry_sent", map[string]any{"venue": venueName(s), "text": text, "contact": contactLine(s)})
}
