package main

import (
	"strconv"
	"strings"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
	"hatamoto.dev/sdk"
)

const (
	stripDays   = 7 // days shown at once
	windowExtra = 2 // days read past the strip: a visit's cells run past its start
)

// slotProblems are the messages of the step a redirect to the slots page asks
// for.
var slotProblems = map[string]string{
	stepTaken:   "That time was just taken. Please pick another.",
	stepBusy:    "We are busy right now. Please try again in a minute.",
	stepGone:    "Something changed with those services. Please choose again.",
	stepExpired: "The page was open too long. Please pick a time again.",
	stepUsed:    "This time was already chosen from this page. Pick a time again.",
	stepFirst:   "Follow-ups are for people who have had an assessment with us. Book an assessment first.",
	stepAddress: "Please enter the address of the visit (5 to 300 characters) and keep the access notes under 500.",
}

// onTheirOwn is the problem shown when a visit at the customer's address is
// chosen together with another service.
const onTheirOwn = "A visit at your address is booked on its own."

// queryServices reads the service query value: 1 to 4 distinct ids or slugs,
// comma separated.
func queryServices(v string) (ids []string, ok bool) {
	seen := map[string]bool{}
	for _, raw := range strings.Split(v, ",") {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if !serviceIDPattern.MatchString(id) {
			return nil, false
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, len(ids) >= 1 && len(ids) <= maxServices
}

// slotGrid is the day strip and the times of the selected day.
type slotGrid struct {
	Days    []map[string]any
	Times   []map[string]any
	Windows []map[string]any // the arrival windows of the selected day, set for a visit at the customer's address
	Date    string           // the selected day, YYYY-MM-DD
	Minutes int              // length of every visit of the day, 0 with none or when they differ
	Earlier string
	Later   string
}

// gridStart is the first day of the strip a requested date falls in, counted
// from today in blocks of seven days, and today. Days are UTC midnights that
// stand for local dates, as the slot engine expects. A date that is missing,
// not a date, before today or past the horizon starts at today.
func gridStart(set settings, date string) (start, today time.Time) {
	l := now().In(set.Loc)
	today = time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC)
	start = today
	if d, ok := parseDate(date); ok && !d.Before(today) && !d.After(today.AddDate(0, 0, int(set.HorizonDays))) {
		start = today.AddDate(0, 0, int(d.Sub(today).Hours()/24)/stripDays*stripDays)
	}
	return start, today
}

// localMidnight is the instant a local date starts.
func localMidnight(day time.Time, loc *time.Location) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
}

// buildGrid lays the seven days from start out and picks the day to show: the
// requested one when it is in the strip, else the first day with a time.
// href gives the link of a day. No time before notBefore is offered (the zero
// time offers all).
func buildGrid(in slots.Input, set settings, start, today time.Time, date string, notBefore time.Time, href func(day string) string) slotGrid {
	days := slots.Days(in, start, stripDays)
	for i, d := range days {
		kept := d[:0:0]
		for _, s := range d {
			if !s.Start.Before(notBefore) {
				kept = append(kept, s)
			}
		}
		days[i] = kept
	}
	pick := -1
	if d, ok := parseDate(date); ok {
		if i := int(d.Sub(start).Hours() / 24); i >= 0 && i < stripDays {
			pick = i
		}
	}
	if pick < 0 {
		for i, d := range days {
			if len(d) > 0 {
				pick = i
				break
			}
		}
	}
	if pick < 0 {
		pick = 0
	}
	g := slotGrid{Date: start.AddDate(0, 0, pick).Format(dateLayout)}
	for i, d := range days {
		day := start.AddDate(0, 0, i)
		g.Days = append(g.Days, map[string]any{
			"label": day.Format("Mon 2"), "href": href(day.Format(dateLayout)),
			"current": i == pick, "empty": len(d) == 0,
		})
	}
	mixed := false
	for _, s := range days[pick] {
		t := map[string]any{"label": s.Start.In(set.Loc).Format("15:04"), "value": utcText(s.Start)}
		if n := len(s.Items); n > 0 {
			end := s.Items[n-1].End
			t["end"] = end.In(set.Loc).Format("15:04")
			switch m := int(end.Sub(s.Start) / time.Minute); {
			case g.Minutes == 0:
				g.Minutes = m
			case g.Minutes != m:
				mixed = true
			}
		}
		g.Times = append(g.Times, t)
	}
	if mixed {
		g.Minutes = 0
	}
	if start.After(today) {
		g.Earlier = href(start.AddDate(0, 0, -stripDays).Format(dateLayout))
	}
	if next := start.AddDate(0, 0, stripDays); !next.After(today.AddDate(0, 0, int(set.HorizonDays))) {
		g.Later = href(next.Format(dateLayout))
	}
	return g
}

// windowRows are the arrival windows of the selected day: the label and the
// index the form posts, and whether no start of the day lies in the window
// (a full window is shown disabled).
func windowRows(in slots.Input, day time.Time, ws []slots.Window) []map[string]any {
	daySlots := slots.Day(in, day)
	rows := make([]map[string]any, 0, len(ws))
	for i, w := range ws {
		rows = append(rows, map[string]any{"value": strconv.Itoa(i), "label": w.Label,
			"full": len(slots.InWindow(daySlots, w, in.Loc)) == 0})
	}
	return rows
}

// slotsHref is a link to the slots page.
func slotsHref(services []string, staff, date, step string) string {
	return slotsHrefIn(services, staff, date, step, "")
}

// slotsHrefIn is slotsHref that keeps the postcode of a visit at the
// customer's address.
func slotsHrefIn(services []string, staff, date, step, postcode string) string {
	return slotsHrefMode(services, staff, date, step, postcode, "")
}

// slotsHrefMode is slotsHrefIn that also keeps a video choice (in person is
// the default and is left out).
func slotsHrefMode(services []string, staff, date, step, postcode, mode string) string {
	q := holdQuery(services, staff, date, step)
	if postcode != "" {
		q.Set(qPostcode, postcode)
	}
	if mode == modeVideo {
		q.Set(qMode, modeVideo)
	}
	if len(q) == 0 {
		return pathSlots
	}
	return pathSlots + "?" + q.Encode()
}

// staffByText finds the chosen person among the people who can do the
// services, by integer id, entry id or slug. 0 is Anyone.
func staffByText(people []availPerson, v string) int64 {
	if v == "" {
		return 0
	}
	for _, pe := range people {
		if strconv.FormatInt(pe.ID, 10) == v || pe.EntryID == v || (pe.Slug != "" && pe.Slug == v) {
			return pe.ID
		}
	}
	return 0
}

// serviceMinutes is a service's minutes, the chosen person's own when set.
func serviceMinutes(s availService, staff int64) int {
	for _, o := range s.Overrides {
		if o.Staff == staff && o.Minutes > 0 {
			return o.Minutes
		}
	}
	return s.Minutes
}

// pageSlots is /appointments: the services, the person, the day and the times
// of one visit. Every number comes from the database; the query only says what
// to look at. It writes nothing.
func pageSlots(p sdk.PageContext, set settings) sdk.PageContext {
	if siteOrigin() == "" {
		return notice(p, set, "closed", "", "")
	}
	problem := slotProblems[p.Query[qStep]]
	ids, ok := queryServices(p.Query[qService])
	if !ok {
		if p.Query[qService] != "" {
			problem = slotProblems[stepGone]
		}
		return chooseServices(p, set, problem)
	}
	staffText, date := capRunes(p.Query[qStaff], 100), p.Query[qDate]
	start, today := gridStart(set, date)
	from := localMidnight(start, set.Loc)
	avail, err := readAvailability(ids, 0, from, from.AddDate(0, 0, stripDays+windowExtra), 0)
	if err != nil {
		return notice(p, set, "error", "", "")
	}
	if !avail.complete(len(ids)) {
		return placeChoose(p, set, avail.Catalog, slotProblems[stepGone])
	}
	canon := make([]string, len(avail.Services))
	for i, s := range avail.Services {
		canon[i] = s.ID
		if !s.Active {
			return placeChoose(p, set, avail.Catalog, slotProblems[stepGone])
		}
	}
	if !onlineBookable(avail.Services) {
		return notice(p, set, "call", "", "")
	}
	customer := false
	for _, s := range avail.Services {
		customer = customer || s.Location == locCustomer
	}
	if customer && len(avail.Services) > 1 {
		return placeChoose(p, set, avail.Catalog, onTheirOwn)
	}
	mode, modeChoice, modeOK := pageMode(avail.Services, askedMode(p.Query[qMode]))
	if !modeOK {
		return placeChoose(p, set, avail.Catalog, slotProblems[stepGone])
	}
	key, err := hmacSecret()
	if err != nil {
		return notice(p, set, "error", "", "")
	}
	staffID := staffByText(avail.People, staffText)
	staffValue := ""
	if staffID != 0 {
		staffValue = strconv.FormatInt(staffID, 10)
	}
	postcode, coverLine := "", ""
	if customer {
		raw := capRunes(p.Query[qPostcode], 20)
		cov := checkCoverage(set, raw)
		switch {
		case p.Query[qStep] == stepOutside || cov.Clean != "" && !cov.OK:
			return outsideNotice(p, set, cov.Clean, slotsHref(canon, staffValue, "", ""))
		case cov.Clean == "":
			return placeBlock(p, "sbk_slots", postcodeStep(canon, avail.Services[0].Name, staffValue, problem))
		}
		postcode = cov.Clean
		if cov.Active {
			coverLine = "We cover " + cov.Prefix + " (" + cov.Area + ")."
		}
	}
	grid := buildGrid(avail.input(set, staffID, mode), set, start, today, date, time.Time{}, func(day string) string {
		return slotsHrefMode(canon, staffValue, day, "", postcode, mode)
	})

	c := map[string]any{
		"steps": flowSteps(1, false), "action": routePrefix + routeHold, "service_ids": canon,
		"ft": formToken(key), "date": grid.Date, "days": grid.Days, "times": grid.Times,
		"people": peopleLinks(avail.People, staffID, canon, grid.Date, postcode, mode),
	}
	if mode == modeVideo {
		c["mode"] = modeVideo
		c["video_note"] = "Your video link comes in the confirmation and the reminder, not in the calendar file."
	}
	if modeChoice {
		c["modes"] = []map[string]any{
			{"name": "In person", "href": slotsHrefMode(canon, staffValue, grid.Date, "", postcode, modeInPerson), "current": mode == modeInPerson},
			{"name": "Video", "href": slotsHrefMode(canon, staffValue, grid.Date, "", postcode, modeVideo), "current": mode == modeVideo},
		}
	}
	if customer {
		delete(c, "times") // the customer sees windows, never start times
		if len(grid.Times) > 0 {
			day, _ := parseDate(grid.Date)
			c["windows"] = windowRows(avail.input(set, staffID, mode), day, engineWindows(windowsOrDefault(avail.Services[0].Windows)))
		}
		c["postcode"], c["reminder"] = postcode, reminderText(set.ReminderHours)
		if d, ok := parseDate(grid.Date); ok {
			c["day_label"] = d.Format("Mon 2")
		}
		if coverLine != "" {
			c["coverage"] = coverLine
		}
	}
	if staffValue != "" {
		c["staff"] = staffValue
	}
	if problem != "" {
		c["problem"] = problem
	}
	if grid.Minutes > 0 {
		c["total"] = minutesText(grid.Minutes) + " in total"
	}
	if len(grid.Times) == 0 {
		c["no_times"] = "No times this day. Pick another day."
	}
	if grid.Earlier != "" {
		c["earlier"] = grid.Earlier
	}
	if grid.Later != "" {
		c["later"] = grid.Later
	}
	chosen := map[string]bool{}
	var lines []map[string]any
	for _, s := range avail.Services {
		chosen[s.ID] = true
		remove := pathSlots
		if len(canon) > 1 {
			rest := make([]string, 0, len(canon)-1)
			for _, id := range canon {
				if id != s.ID {
					rest = append(rest, id)
				}
			}
			remove = slotsHref(rest, staffValue, grid.Date, "")
		}
		lines = append(lines, map[string]any{"name": s.Name, "minutes_text": minutesText(serviceMinutes(s, staffID)), "remove_href": remove})
		if s.RequiresServiceID != "" && s.RequiresMode == requiresOnlyAfter {
			c["rule_note"] = "Follow-ups show once you have had " + catalogName(avail.Catalog, s.RequiresServiceID) + "."
		} else if s.RequiresServiceID != "" {
			lead := set.TestLeadHours
			if s.RequiresLeadHours != nil {
				lead = *s.RequiresLeadHours
			}
			c["rule_note"] = "Some of these services need a quick test visit at least " + strconv.FormatInt(lead, 10) +
				" hours before. You pick its time on the next step."
		}
	}
	c["services"] = lines
	if len(canon) < maxServices && !customer {
		var add []map[string]any
		for _, e := range offeredEntries(avail.Catalog) {
			if !chosen[e.ID] {
				add = append(add, map[string]any{"name": e.Name, "href": slotsHref(append(append([]string(nil), canon...), e.ID), staffValue, grid.Date, "")})
			}
		}
		if len(add) > 0 {
			c["add"] = add
		}
	}
	return placeBlock(p, "sbk_slots", c)
}

// peopleLinks is Anyone and the people who do every chosen service, each a
// link that keeps the services and the day.
func peopleLinks(people []availPerson, chosen int64, services []string, date, postcode, mode string) []map[string]any {
	out := []map[string]any{{"name": "Anyone", "href": slotsHrefMode(services, "", date, "", postcode, mode), "current": chosen == 0}}
	for _, pe := range people {
		if mode == modeVideo && !(pe.Video && offersVideo(pe.EntryID)) {
			continue // no link, or not offered by video: not a choice
		}
		out = append(out, map[string]any{"name": pe.Name, "href": slotsHrefMode(services, strconv.FormatInt(pe.ID, 10), date, "", postcode, mode),
			"current": chosen == pe.ID})
	}
	return out
}

// postcodeStep is the content of the step that asks for the postcode of a
// visit at the customer's address.
func postcodeStep(services []string, name, staff, problem string) map[string]any {
	form := map[string]any{"action": pathSlots, "service": strings.Join(services, ","), "service_name": name}
	if staff != "" {
		form["staff"] = staff
	}
	c := map[string]any{"steps": flowSteps(1, false), "postcode_form": form}
	if problem != "" {
		c["problem"] = problem
	}
	return c
}

// outsideNotice tells a customer outside every published area to ask for a
// call back. Only the outward half of the postcode is shown.
func outsideNotice(p sdk.PageContext, set settings, clean, back string) sdk.PageContext {
	text := ""
	if o := outward(clean); o != "" {
		text = "Sorry, " + o + " is outside the areas we cover."
		if set.ContactEmail == "" && telDigits(set.Phone) == "" {
			text += " Ask us to call you back."
		}
	}
	return noticeWith(p, set, "outside_area", back, "Try another postcode", text)
}

// chooseServices is the page with no service chosen yet: the menu as links.
func chooseServices(p sdk.PageContext, set settings, problem string) sdk.PageContext {
	var out availability
	if err := dbJSON(catalogSQL, &out); err != nil {
		return notice(p, set, "error", "", "")
	}
	return placeChoose(p, set, out.Catalog, problem)
}

// serviceSummaries are the one-line descriptions of the service entries by
// id. A failed read gives none: the list is shown without them.
func serviceSummaries() map[string]string {
	out := map[string]string{}
	entries, err := listEntries(serviceSchema)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if s, _ := e.Attributes["summary"].(string); strings.TrimSpace(s) != "" {
			out[e.ID] = clip(strings.TrimSpace(s), 160)
		}
	}
	return out
}

// offeredEntries drops the services that take a payment while the Stripe keys
// are not set: the chooser does not offer them.
func offeredEntries(catalog []catalogEntry) []catalogEntry {
	paid := false
	for _, e := range catalog {
		paid = paid || e.takesPayment()
	}
	if !paid || loadStripeKeys().ready() {
		return catalog
	}
	kept := make([]catalogEntry, 0, len(catalog))
	for _, e := range catalog {
		if !e.takesPayment() {
			kept = append(kept, e)
		}
	}
	return kept
}

// onlineBookable reports whether every service can be booked online: it is
// bookable online, and when it takes a payment the Stripe keys are set. The
// keys are read only when some service takes a payment.
func onlineBookable(services []availService) bool {
	var keys *stripeKeys
	for _, s := range services {
		if !s.BookableOnline {
			return false
		}
		if s.PaymentMode == "none" {
			continue
		}
		if keys == nil {
			k := loadStripeKeys()
			keys = &k
		}
		if !keys.ready() {
			return false
		}
	}
	return true
}

func placeChoose(p sdk.PageContext, set settings, catalog []catalogEntry, problem string) sdk.PageContext {
	catalog = offeredEntries(catalog)
	if len(catalog) == 0 {
		return notice(p, set, "no_services", "", "")
	}
	summaries := serviceSummaries()
	list := make([]map[string]any, 0, len(catalog))
	visits := false
	for _, e := range catalog {
		visits = visits || e.Location == locCustomer
		meta := minutesText(e.Minutes)
		if e.PriceCents != nil && *e.PriceCents > 0 {
			meta += " · " + moneyLabel(*e.PriceCents, set.Currency)
		}
		list = append(list, map[string]any{"id": e.ID, "name": e.Name, "minutes_text": minutesText(e.Minutes),
			"description": summaries[e.ID], "meta": meta, "href": slotsHref([]string{e.ID}, "", "", "")})
	}
	c := map[string]any{"steps": flowSteps(1, false), "choose": list, "choose_action": pathSlots, "ask_postcode": visits}
	if problem != "" {
		c["problem"] = problem
	}
	return placeBlock(p, "sbk_slots", c)
}

// catalogName is the name of the service in the catalogue, else "the first
// appointment".
func catalogName(catalog []catalogEntry, id string) string {
	for _, e := range catalog {
		if e.ID == id {
			return e.Name
		}
	}
	return "the first appointment"
}
