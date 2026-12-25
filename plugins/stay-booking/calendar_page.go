package main

import (
	"time"

	"hatamoto.dev/sdk"
)

// calMonths is how many months the guest calendar shows.
const calMonths = 2

// Fixed guest strings of the calendar.
const (
	calArriveButton = "Choose arrival"
	calLeaveButton  = "Show price"
	calStaleArrival = "That arrival date is no longer available. Please choose another."
)

// dayLabel says the state of a day in text, for the cell's hidden label:
// "12 March, free".
var dayLabel = map[string]string{dayFree: "free", dayTaken: "taken", dayNoArrive: "no arrival"}

// calLoadTo is the last night to load for a calendar that shows days up to
// end: a stay that starts on the last shown day can be as long as any stay is,
// and its nights are judged on what is loaded.
func calLoadTo(end string) string { return addDays(end, maxNightsCap) }

// pageCalendar is /book?room=<home> without a stay: the stay_calendar section.
// Step one (no arrival yet) lists the days a stay can start on; step two (the
// arrival is in st.Arrive) lists the valid check-out days. One database read.
// An unknown room type is a bad link; a failed read is the error notice.
func pageCalendar(p sdk.PageContext, s flowSettings, st stepState, today string) sdk.PageContext {
	first := monthStart(today)
	if st.Arrive != "" {
		first = monthStart(st.Arrive)
	}
	last := monthStart(addMonths(first, calMonths-1))
	end := addDays(addMonths(last, 1), -1)
	c, ok, err := loadGuestCal(st.Room, first, calLoadTo(end))
	if err != nil {
		return notice(p, s, "error")
	}
	if !ok {
		return noticeBack(p, s, "bad_link", pathBook)
	}
	c.MaxNights = maxStay(c.Kind, s.Base.MaxStayNights)
	days := stateOf(guestDays(c, today, first, end))

	problem := ""
	var leave map[string]bool
	if st.Arrive != "" {
		if leave = departures(c, st.Arrive, today); len(leave) == 0 {
			st.Arrive, problem = "", calStaleArrival
		}
	}
	months := make([]map[string]any, 0, calMonths)
	for i := range calMonths {
		months = append(months, monthGrid(addMonths(first, i), days, st.Arrive, leave))
	}
	name, button := "checkin", calArriveButton
	if st.Arrive != "" {
		name, button = "checkout", calLeaveButton
	}
	title := factFor(st.Room).Name
	if title == "" {
		title = "Choose your dates"
	}
	content := map[string]any{"title": title, "room": st.Room, "name": name, "button": button, "months": months,
		"change_href": stayHref(stepState{Room: st.Room}), "adult_options": options(1, maxSearchAdults, st.Q.Adults),
		"child_options": options(0, maxSearchKids, st.Q.Children)}
	if st.Arrive != "" {
		content["arrive"] = st.Arrive
		content["arrive_text"] = longDate(st.Arrive)
	}
	if problem != "" {
		content["problem"] = problem
	}
	return placeBlock(p, "stay_calendar", content)
}

// monthGrid is one month as Monday-first weeks of day cells; days outside the
// month are empty cells. With an arrival, only its valid check-outs can be
// picked; without, only the free days.
func monthGrid(first string, states map[string]string, arrive string, leave map[string]bool) map[string]any {
	t, _ := time.Parse(dateLayout, first)
	var weeks [][]map[string]any
	var week []map[string]any
	for i := 0; i < (int(t.Weekday())+6)%7; i++ {
		week = append(week, blankCell())
	}
	for d := t; d.Month() == t.Month(); d = d.AddDate(0, 0, 1) {
		date := d.Format(dateLayout)
		week = append(week, dayCell(d, states[date], arrive, leave))
		if len(week) == 7 {
			weeks, week = append(weeks, week), nil
		}
	}
	if len(week) > 0 {
		for len(week) < 7 {
			week = append(week, blankCell())
		}
		weeks = append(weeks, week)
	}
	return map[string]any{"title": t.Format("January 2006"), "weeks": weeks}
}

// dayCell is one day: its number, state class, text label and whether the
// guest can pick it in this step.
func dayCell(d time.Time, state, arrive string, leave map[string]bool) map[string]any {
	date, text := d.Format(dateLayout), d.Format("2 January")
	cell := map[string]any{"day": d.Format("2"), "date": date, "state": state}
	switch {
	case arrive == "":
		cell["label"], cell["pick"] = text+", "+dayLabel[state], state == dayFree
	case date == arrive:
		cell["label"], cell["state"] = text+", arrival", dayFree
	case leave[date]:
		cell["label"], cell["state"], cell["pick"] = text+", leave", dayFree, true
	case state == dayTaken:
		cell["label"] = text + ", taken"
	default:
		cell["label"], cell["state"] = text+", no check-out", dayNoArrive
	}
	return cell
}

// longDate writes 2027-03-12 as "Fri 12 Mar".
func longDate(day string) string {
	d, err := time.Parse(dateLayout, day)
	if err != nil {
		return day
	}
	return d.Format("Mon 2 Jan")
}

// monthStart is the first day of the month of a date.
func monthStart(day string) string {
	d, err := time.Parse(dateLayout, day)
	if err != nil {
		return day
	}
	return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC).Format(dateLayout)
}

// addMonths moves the first day of a month by n months.
func addMonths(first string, n int) string {
	d, err := time.Parse(dateLayout, first)
	if err != nil {
		return first
	}
	return d.AddDate(0, n, 0).Format(dateLayout)
}

// blankCell fills a week outside the month.
func blankCell() map[string]any { return map[string]any{"state": "blank"} }
