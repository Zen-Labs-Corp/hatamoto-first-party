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
	// Payment steps.
	"pay":            "Your details are saved. Complete the payment to keep your table.",
	"agree":          "Please tick the box to agree to the no-show fee.",
	"option":         "Please choose one of the prices.",
	"call":           "We cannot take this payment online. Please call us to book.",
	"paycancelled":   "Payment was not completed. Your table is still held for a few minutes.",
	"rebook":         "This change needs a different deposit or guarantee. Cancel this booking and book again.",
	"gift":           "That gift card code is not valid, has no balance left or has expired.",
	"giftlimit":      "Too many gift card codes tried. Please try again later.",
	"giftopen":       "A payment is already open for this booking. Finish it or wait for it to expire before using a gift card.",
	"giftnotdeposit": "A gift card pays a deposit or a prepaid experience.",
	"qty":            "Please split the party so the numbers add up to the number of guests.",
	"nochange":       "Experiences cannot be changed online. Cancel and book again, or call us.",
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
	var pick []map[string]any
	tables := true
	if p.Query["exp"] == "" {
		pick, tables = expPicker(f)
	}
	noTables := len(pick) > 0 && !tables
	expMode := p.Query["exp"] != "" || noTables
	if f.Party > s.PartyMax {
		q := url.Values{"date": {f.Date.String()}, "party": {strconv.Itoa(f.Party)}}
		if expMode {
			return notice(p, s, "large_group", pathEnquire+"?"+q.Encode(), "Ask about a larger group")
		}
		return notice(p, s, "large", pathEnquire+"?"+q.Encode(), "Ask about private dining")
	}
	key, err := hmacKey()
	if err != nil {
		return p
	}
	if noTables {
		return placeBlock(p, "tb_slots", map[string]any{
			"venue": flowName(s, true), "date": f.Date.String(), "party": f.Party, "party_max": s.PartyMax, "area": f.Area,
			"ft": formToken(key), "message": stepText(p.Query["step"]),
			"experiences": pick, "pick_heading": "Choose an experience", "no_tables": true,
		})
	}
	v, err := loadDay(f.Date, s, 0)
	if err != nil {
		logStep("page", err)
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
	var x *expView
	if code := p.Query["exp"]; code != "" {
		var ok bool
		if !experienceCodeRe.MatchString(code) {
			return notice(p, s, "exp_gone", pathReserve, "Back to booking")
		}
		if x, ok = loadExperience(code, s); !ok {
			return notice(p, s, "exp_gone", pathReserve, "Back to booking")
		}
		if sv := experienceTimes(x, v, f, s); len(sv) > 0 {
			services = append(services, sv...)
		}
	} else {
		// Read once per page. A host error shows the times without a payment line.
		rules, err := loadRules()
		if err != nil {
			logStep("page rules", err)
		}
		for _, st := range listTimes(v, f.Party, f.Area, s) {
			times := make([]map[string]any, len(st.Times))
			for i, t := range st.Times {
				times[i] = map[string]any{"time": t.In(s.Loc).Format("15:04")}
			}
			sv := map[string]any{"id": st.Service.ID, "name": st.Service.Name, "times": times}
			addPlanLines(sv, planFor(rules, st.Service.ID, st.Times[0], f.Party, s), st.Times[0], s)
			services = append(services, sv)
		}
	}
	c := map[string]any{
		"venue": venueName(s), "date": f.Date.String(), "party": f.Party, "party_max": s.PartyMax, "area": f.Area,
		"areas": areas, "ft": formToken(key), "message": stepText(p.Query["step"]),
		"empty_text":   "No tables are free for that date and party. Please try another day or time.",
		"enquire_text": fmt.Sprintf("%d or more?", s.PartyMax+1),
		"enquire_href": pathEnquire + "?" + url.Values{"date": {f.Date.String()}, "party": {strconv.Itoa(s.PartyMax + 1)}}.Encode(),
	}
	if len(pick) > 0 {
		c["experiences"], c["pick_heading"] = pick, "Choose an experience"
	}
	if x != nil {
		c["venue"] = flowName(s, true)
		c["empty_text"] = "No times are free for that date and party. Please try another day."
		c["exp"], c["exp_name"], c["exp_facts"] = x.Code, x.Name, expFacts(x, s)
		delete(c, "areas")
		delete(c, "enquire_href")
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

// addPlanLines puts the payment line and the free-cancellation line of a plan
// on a service of the times list. A plan of none adds nothing.
func addPlanLines(sv map[string]any, plan payPlan, start time.Time, s engineSettings) {
	var line string
	switch plan.Kind {
	case "guarantee":
		line = "Card guarantee " + amountText(plan.PerGuest, plan.Currency) + " per guest"
	case "deposit":
		line = "Deposit " + amountText(plan.PerGuest, plan.Currency) + " per guest"
	case "prepaid":
		line = "Paid in full when you book"
	default:
		return
	}
	sv["pay_line"] = line
	hours := int(start.Sub(plan.CancelBy).Hours())
	if hours <= 0 {
		sv["cancel_line"] = "Free to cancel until the time of your booking"
	} else {
		sv["cancel_line"] = fmt.Sprintf("Free to cancel until %d h before your time", hours)
	}
}

// expFacts is the line under an experience's name: price, guests, length.
func expFacts(x *expView, s engineSettings) string {
	length := fmt.Sprintf("%d min", x.Minutes)
	if x.Minutes%60 == 0 {
		length = fmt.Sprintf("%d h", x.Minutes/60)
	}
	price := amountText(x.PerPerson, s.Currency) + " per guest"
	if len(x.Options) > 0 {
		low := x.PerPerson
		if !x.HasBase {
			low = x.Options[0].Cents
		}
		for _, o := range x.Options {
			low = min(low, o.Cents)
		}
		price = "From " + amountText(low, s.Currency) + " per guest"
	}
	return fmt.Sprintf("%s, %d to %d guests, %s", price, x.GuestsMin, min(x.GuestsMax, s.PartyMax), length)
}

// expPickSQL reads the online experience codes in name order and whether some
// service has no online experience (so it takes plain table bookings).
const expPickSQL = `SELECT jsonb_build_object(
 'codes', COALESCE((SELECT jsonb_agg(code ORDER BY name, id) FROM tb_experiences WHERE online), '[]'::jsonb),
 'tables', EXISTS (SELECT 1 FROM tb_services s WHERE NOT EXISTS (SELECT 1 FROM tb_experiences e WHERE e.service_id = s.id AND e.online)))`

// expPicker lists the online, sellable experiences for /reserve and reports
// whether some service takes plain table bookings. On any error it returns nil,
// true: the table page as before.
func expPicker(f flowParams) (list []map[string]any, tables bool) {
	var r struct {
		Codes  []string `json:"codes"`
		Tables bool     `json:"tables"`
	}
	if err := dbJSON(expPickSQL, &r); err != nil {
		logStep("page experiences", err)
		return nil, true
	}
	if len(r.Codes) == 0 {
		return nil, r.Tables
	}
	cards, err := listExpCards()
	if err != nil {
		logStep("page experiences", err)
		return nil, true
	}
	online := map[string]bool{}
	for _, c := range r.Codes {
		online[c] = true
	}
	for _, c := range cards {
		if !online[c.Code] {
			continue
		}
		q := url.Values{"exp": {c.Code}, "date": {f.Date.String()}, "party": {strconv.Itoa(f.Party)}}
		list = append(list, map[string]any{"code": c.Code, "name": c.Name, "summary": c.Summary,
			"facts": pickFacts(c), "href": pathReserve + "?" + q.Encode()})
	}
	return list, r.Tables
}

// pickFacts is the line under an experience in the picker: price, guests, length.
func pickFacts(c expCardView) string {
	var parts []string
	if c.Price != "" {
		parts = append(parts, "From "+c.Price+" per guest")
	}
	for _, v := range []string{c.Guests, c.Duration} {
		if v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, ", ")
}

// experienceTimes lists the start times of an experience on the searched day,
// by the engine's availability for the experience's own length and area. It is
// one entry, or none when the party does not fit the experience or no time is
// free.
func experienceTimes(x *expView, v dayView, f flowParams, s engineSettings) []map[string]any {
	if f.Party < x.GuestsMin || f.Party > min(x.GuestsMax, s.PartyMax) {
		return nil
	}
	var svc *service
	for i := range v.Services {
		if v.Services[i].ID == x.ServiceID {
			svc = &v.Services[i]
		}
	}
	area, ok := experienceArea(x, v)
	if svc == nil || !ok {
		return nil
	}
	own := *svc
	own.Turn = [4]int{x.Minutes, x.Minutes, x.Minutes, x.Minutes}
	var times []map[string]any
	var first time.Time
	for _, hhmm := range x.Times {
		at := experienceStart(x, f.Date, hhmm, s.Loc)
		if at.IsZero() || !bookable(at, s) || !v.countsAllow(own, at, f.Party) || len(v.candidates(own, at, f.Party, area)) == 0 {
			continue
		}
		if first.IsZero() {
			first = at
		}
		times = append(times, map[string]any{"time": hhmm})
	}
	if len(times) == 0 {
		return nil
	}
	sv := map[string]any{"id": x.ServiceID, "name": "Available times", "times": times}
	if plan, ok := expPlan(x, "", first, f.Party, s); ok {
		addPlanLines(sv, plan, first, s)
	}
	return []map[string]any{sv}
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
	if b.Pays() && b.DetailsSaved && payStepCodes[p.Query["step"]] {
		return pagePay(p, s, b, t)
	}
	c := map[string]any{
		"venue": flowName(s, b.ExperienceCode != ""), "t": t, "when_label": whenLabel(b.Starts(), s.Loc),
		"party_label": partyLabel(b),
		"until_label": "until " + b.Ends().In(s.Loc).Format("15:04"),
		"diet_text":   fmt.Sprintf("We keep dietary notes only for this booking and delete them %d days after your visit.", s.DietDays),
		"message":     stepText(p.Query["step"]),
	}
	if b.Pays() {
		c["submit_text"], c["pay_note"] = "Continue to payment", payNote(b, s)
	}
	if b.ConfirmText != "" {
		c["confirm_text"] = b.ConfirmText
	}
	if b.ExperienceCode != "" {
		x, ok := loadExperience(b.ExperienceCode, s)
		if !ok {
			return notice(p, s, "error", "", "")
		}
		if x.ConfirmText != "" {
			c["confirm_exp_text"] = x.ConfirmText
		}
		if b.PayKind == "prepaid" && len(x.Options) > 0 {
			c["qty"] = qtyBlock(x, b, s)
		}
	}
	return placeBlock(p, "tb_details", c)
}

// qtyBlock is the content of the guests-per-price rows: the whole party on the
// default row, none on the others.
func qtyBlock(x *expView, b *bookingView, s engineSettings) map[string]any {
	cur := b.Currency
	if cur == "" {
		cur = s.Currency
	}
	rows := qtyRows(x)
	def := qtyDefault(rows, x)
	list := make([]map[string]any, 0, len(rows))
	for i, r := range rows {
		label := r.Label
		if label == "" {
			label = "Standard"
		}
		val := 0
		if i == def {
			val = b.Party
		}
		list = append(list, map[string]any{"name": r.Key, "label": label, "price_text": amountText(r.Cents, cur) + " each", "value": val})
	}
	return map[string]any{"rows": list, "max": b.Party, "hint": fmt.Sprintf("%d guests in all. You see the total before you pay.", b.Party)}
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
		var started bool
		if b.Pays() && b.DetailsSaved && dbJSON(paymentStartedSQL, &started, b.ID) == nil && started {
			return notice(p, s, "paid_pending", pathConfirmed+"?"+url.Values{"t": {t}}.Encode(), "Refresh")
		}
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
	if lines := payLines(b, s); len(lines) > 0 {
		c["pay_lines"] = lines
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
