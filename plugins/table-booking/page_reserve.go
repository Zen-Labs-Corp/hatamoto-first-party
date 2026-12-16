package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// stepMessage is the fixed text of each step code the flow puts in the query.
var stepMessage = map[string]string{
	"invalid": "Please choose a date and the number of guests.",
	"taken":   "That time was just taken. Please choose another.",
	"busy":    "We are very busy right now. Please try again in a few minutes.",
	"lapsed":  "Your held table was released. Please choose a time again.",
	"error":   "Something went wrong. Please try again.",
	"limit":   "There are too many bookings for this email today. Please contact us.",
	"nonote":  "We could not keep your dietary note. Please tell us when you arrive.",
	"changed": "Your booking was changed. We have sent you an email.",
	"same":    "Your booking is already at that time.",
	"late":    "It is too close to the booking time to change this online. Please contact us.",
}

// stepText is the message of a step code: a field problem, a flow message or
// "" for any other value (the query is never echoed).
func stepText(code string) string {
	if m, ok := stepMessage[code]; ok {
		return m
	}
	return fieldText[code]
}

// pageReserve is /reserve: the search and the times it finds.
func pageReserve(p sdk.PageContext, s engineSettings) sdk.PageContext {
	f := readFlow(func(k string) string { return p.Query[k] })
	if !f.HasDate {
		f.Date, f.HasDate = today(s.Loc), true
	}
	if f.Party == 0 {
		f.Party = 2
	}
	if f.Party > s.PartyMax {
		q := url.Values{"date": {f.Date.String()}, "party": {strconv.Itoa(f.Party)}}
		return notice(p, s, "large", pathEnquire+"?"+q.Encode(), "Ask about private dining")
	}
	v, err := loadDay(f.Date, s, 0)
	if err != nil {
		logStep("page", err)
		return p
	}
	key, err := hmacKey()
	if err != nil {
		return p
	}
	areas := []map[string]any{{"code": "", "label": "Any", "checked": true}}
	for _, a := range v.Areas {
		checked := a.Code == f.Area
		areas = append(areas, map[string]any{"code": a.Code, "label": a.Name, "checked": checked})
		if checked {
			areas[0]["checked"] = false
		}
	}
	if areas[0]["checked"] == true {
		f.Area = ""
	}
	var services []map[string]any
	for _, st := range listTimes(v, f.Party, f.Area, s) {
		times := make([]map[string]any, len(st.Times))
		for i, t := range st.Times {
			times[i] = map[string]any{"time": t.In(s.Loc).Format("15:04")}
		}
		services = append(services, map[string]any{"id": st.Service.ID, "name": st.Service.Name, "times": times})
	}
	c := map[string]any{
		"venue": venueName(s), "date": f.Date.String(), "party": f.Party, "party_max": s.PartyMax, "area": f.Area,
		"areas": areas, "ft": formToken(key), "message": stepText(p.Query["step"]),
		"empty_text":   "No tables are free for that date and party. Please try another day or time.",
		"enquire_text": fmt.Sprintf("%d or more?", s.PartyMax+1),
		"enquire_href": pathEnquire + "?" + url.Values{"date": {f.Date.String()}, "party": {strconv.Itoa(s.PartyMax + 1)}}.Encode(),
	}
	if len(services) > 0 {
		c["services"] = services
	}
	for _, pct := range v.Walkin {
		if pct > 0 {
			c["walkin_note"] = "We keep some seats for walk-ins."
		}
	}
	return placeBlock(p, "tb_slots", c)
}

// whenLabel is "Fri 15 Jan, 20:15" in the venue's time zone.
func whenLabel(t time.Time, loc *time.Location) string { return t.In(loc).Format("Mon 2 Jan, 15:04") }

// areaSuffix is ", inside" for a booking in an area.
func areaSuffix(b *bookingView) string {
	if b.AreaName == "" {
		return ""
	}
	return ", " + strings.ToLower(b.AreaName)
}

// pageDetails is /reserve/details: the form for a held booking.
func pageDetails(p sdk.PageContext, s engineSettings) sdk.PageContext {
	t := p.Query["t"]
	b, ok := bookingByToken(t, "manage")
	if !ok {
		return notice(p, s, "not_found", pathReserve, "Start a new search")
	}
	f := b.flow(s.Loc)
	switch b.Status {
	case "confirmed":
		return notice(p, s, "confirmed", pathConfirmed+"?"+url.Values{"t": {t}}.Encode(), "See your booking")
	case "held":
	default:
		return notice(p, s, "hold_ended", pathReserve+"?"+f.values().Encode(), "Choose a time again")
	}
	c := map[string]any{
		"venue": venueName(s), "t": t, "when_label": whenLabel(b.Starts(), s.Loc),
		"party_label": fmt.Sprintf("Table for %d%s", b.Party, areaSuffix(b)),
		"until_label": "until " + b.Ends().In(s.Loc).Format("15:04"),
		"diet_text":   fmt.Sprintf("We keep dietary notes only for this booking and delete them %d days after your visit.", s.DietDays),
		"message":     stepText(p.Query["step"]),
	}
	if b.ConfirmText != "" {
		c["confirm_text"] = b.ConfirmText
	}
	return placeBlock(p, "tb_details", c)
}

// pageConfirmed is /reserve/confirmed: the booking, its calendar link and its
// manage link.
func pageConfirmed(p sdk.PageContext, s engineSettings) sdk.PageContext {
	t := p.Query["t"]
	b, ok := bookingByToken(t, "manage")
	if !ok {
		return notice(p, s, "not_found", pathReserve, "Start a new search")
	}
	switch b.Status {
	case "confirmed":
	case "held":
		return notice(p, s, "held", pathDetails+"?"+url.Values{"t": {t}}.Encode(), "Give your details")
	case "cancelled":
		return notice(p, s, "cancelled", pathReserve, "Book again")
	default:
		return notice(p, s, "hold_ended", pathReserve+"?"+b.flow(s.Loc).values().Encode(), "Choose a time again")
	}
	key, err := hmacKey()
	if err != nil {
		return p
	}
	heading := "You're booked."
	if first, _, _ := strings.Cut(strings.TrimSpace(b.Name), " "); first != "" {
		heading = "You're booked, " + first + "."
	}
	c := map[string]any{
		"venue": venueName(s), "heading": heading, "ref": b.Ref,
		"when_label":  b.Starts().In(s.Loc).Format("Monday 2 January 15:04"),
		"party_label": fmt.Sprintf("%d guests%s", b.Party, areaSuffix(b)),
		"ics_href":    "/p/table-booking/ics/" + icsToken(key, t),
		"manage_href": pathManage + "?" + url.Values{"t": {t}}.Encode(),
		"message":     stepText(p.Query["step"]),
	}
	if s.Address != "" {
		c["address"] = s.Address
	}
	if at := b.Starts().Add(-time.Duration(s.ReminderHours) * time.Hour); s.ReminderHours > 0 && at.After(now()) {
		c["reminder_text"] = fmt.Sprintf("We'll email you on %s to check you're still coming.", dayPart(at.In(s.Loc)))
	}
	return placeBlock(p, "tb_confirmed", c)
}

// dayPart is "Friday morning" for a time on the venue's clock.
func dayPart(t time.Time) string {
	part := "evening"
	switch h := t.Hour(); {
	case h < 12:
		part = "morning"
	case h < 18:
		part = "afternoon"
	}
	return t.Format("Monday") + " " + part
}
