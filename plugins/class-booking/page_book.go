package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// The booking pages: /signin, /book and /account. Each puts one section on the
// page (placeSection); pageFilter in page.go routes the three paths here.
//
// Content of the sections (the contract with sections/*.html). Every value is
// a string, a bool or a list of such maps; times are already in the studio
// zone.
//
// class_signin: screen "form" | "sent" | "continue" | "signed_in";
//   ft (time token), next, minutes; t (continue only); email, csrf (signed_in).
//
// class_book: screen "none" | "closed" | "signin" | "terms" | "confirm" |
//   "pay" | "booked" | "waitlist" | "cancel". Always: class, when, meta.
//   closed: text, href, link. signin: ft, next, minutes, rule.
//   signin_site (site sign-in mode): href, link; a link, no form.
//   terms: csrf, session, label, terms_path, back ("waitlist" or "").
//   confirm: csrf, session, expect, source_line, rule. pay: text.
//   booked: greeting, line, credits, ics_url, first_class, reminder.
//   waitlist: state "join" | "listed" | "closed", csrf, session, booked_line,
//   text (why it is closed), button, position, cutoff_line, pay_line.
//   cancel: csrf, session, late ("1" or "0"), rule.
//   days, details, days_booked: desk days, see days_book.go.
//   room, room_details, room_booked: an hourly room, see hourly_book.go.
//
// class_account: screen "signin" (as class_signin "form") | "signin_site" (href,
//   link) | "account"; site (true in site sign-in mode: no sign-out); name,
//   membership, classes_left, credits, arrival [{room, lines}] (desk days only),
//   upcoming [{when, class, room,
//   cancel_href, note, attendees}], saved [{csrf, id, label}] (only when the
//   customer saved people), past [{when, class, status}], waitlist [{when, class,
//   position, href}], csrf, data_href.

const (
	pathBook    = "/book"
	pathSignin  = "/signin"
	pathAccount = "/account"

	typeSignin  = "class_signin"
	typeBook    = "class_book"
	typeAccount = "class_account"

	accountDataHref = "/p/class-booking/account/data"
)

// bookSteps are the values of the step query key a /book screen reads.
var bookSteps = map[string]bool{"terms": true, "confirm": true, "pay": true, "waitlist": true, "cancel": true, "booked": true, "signin": true, "places": true, "age": true, "included_party": true, "credits": true, "attendees": true, "card": true, "days": true, "details": true}

// bookPageFilter fills the section of /signin, /book or /account. It fails
// open: a settings, session or database error leaves the page as it was.
func bookPageFilter(p sdk.PageContext) sdk.PageContext {
	s, err := loadSettings()
	if err != nil {
		logStep("page settings", err)
		return p
	}
	if s.siteSignin() && p.Path == pathSignin {
		return p // the site's sign-in page is the provider's
	}
	sess, cookies, err := currentCustomer(p.Cookies[sessionCookieName], lazyVisitor(), s)
	if err != nil {
		logStep("page session", err)
		return p
	}
	key, err := signingKey()
	if err != nil {
		logStep("page key", err)
		return p
	}
	var typ string
	var content map[string]any
	switch p.Path {
	case pathSignin:
		typ, content = typeSignin, signinContent(p.Query, sess, s, key)
	case pathBook:
		typ = typeBook
		if content, err = bookContent(p.Query, sess, s, key); err != nil {
			logStep("page book", err)
			return p
		}
	case pathAccount:
		typ = typeAccount
		if content, err = accountContent(sess, s, key); err != nil {
			logStep("page account", err)
			return p
		}
	default:
		return p
	}
	out := placeSection(p, typ, content)
	if len(cookies) > 0 {
		out.SetCookies = append(append([]sdk.SetCookie(nil), p.SetCookies...), cookies...)
	}
	return out
}

// placeSection puts a section on the page: it fills the first block of the
// type, else the first block with the placeholder anchor (keeping id and
// title), else it appends one block. p is not changed.
func placeSection(p sdk.PageContext, typ string, content map[string]any) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	at := -1
	for i, b := range blocks {
		if b.Type == typ {
			at = i
			break
		}
		if at < 0 && b.Fields["anchor"] == placeholderAnchor {
			at = i
		}
	}
	if at < 0 {
		p.Blocks = append(blocks, sdk.Block{ID: mainBlockID, Type: typ, Content: content})
		return p
	}
	b := blocks[at]
	blocks[at] = sdk.Block{ID: b.ID, Type: typ, Title: b.Title, Content: content}
	p.Blocks = blocks
	return p
}

// signinFields are the fields of the sign-in form of any section.
func signinFields(next string, s settings, key []byte) map[string]any {
	return map[string]any{
		"screen": "form", "ft": formToken(key), "next": cleanNext(next), "minutes": strconv.Itoa(s.SigninLinkMinutes),
	}
}

// siteSigninHref is the link to the site's own sign-in page that returns to
// back (a path cleanNext accepts).
func siteSigninHref(back string) string {
	href := pathSignin
	if to := cleanNext(back); to != "" {
		href += "?from=" + url.QueryEscape(to)
	}
	return href
}

func signinContent(q map[string]string, sess *customerSession, s settings, key []byte) map[string]any {
	c := signinFields(q["next"], s, key)
	switch t := q["t"]; {
	case validTokenShape(t):
		c["screen"], c["t"] = "continue", t
	case sess != nil:
		c["screen"], c["email"], c["csrf"] = "signed_in", sess.Email, sess.CSRF
	case q["step"] == "sent":
		c["screen"] = "sent"
	case q["step"] == "deleted":
		c["notice"] = "Your account was deleted."
	}
	return c
}

// bookViewSQL reads everything the /book screens need in one statement; null
// when the session does not exist. $1 session, $2 customer (0 for none), $3
// class category, $4 allow desk, $5 terms version, $6 the first moment a
// session cannot be booked yet, $7 time zone, $8 the visitor's level, $9 the
// visitor's tiers (a JSON array). The class's booking rule shows as booking,
// members_only and included, the same expressions bookSQL decides with; its
// age range as min_age and max_age, the customer's saved attendees as saved,
// the session's local date as session_day (the day ages are counted on) and
// the first names of the customer's own booking as booking_attendees.
var bookViewSQL = `WITH s AS (SELECT s.id, s.kind, s.class_id, s.class_name, s.instructor_name, r.name AS room_name, s.starts_at, s.ends_at, s.status, s.capacity,
   ` + spacesLeftExpr + ` AS spaces_left FROM cb_sessions s JOIN cb_rooms r ON r.id = s.room_id WHERE s.id = $1::bigint),
 ` + ruleCTE("$1::bigint") + `,
 mem AS (` + usableMembershipSQL("1") + `),
 lot AS (` + usableLotSQL("1") + `),
 bk AS (SELECT id, status, source, first_class, purchase_id, membership_id, attendee_count FROM cb_bookings
   WHERE session_id = $1::bigint AND customer_id = $2::bigint AND status IN ('held', 'booked') LIMIT 1),
 wl AS (SELECT (SELECT count(*) FROM cb_waitlist x WHERE x.session_id = w.session_id AND (x.created_at, x.id) < (w.created_at, w.id)) + 1 AS pos
   FROM cb_waitlist w WHERE w.session_id = $1::bigint AND w.customer_id = $2::bigint),
 mb AS (SELECT p.allowance_count IS NULL AS unlimited, p.allowance_count - (SELECT COALESCE(sum(u.attendee_count), 0) FROM cb_bookings u WHERE u.membership_id = m.id
       AND u.status IN ('held', 'booked', 'attended', 'no_show', 'late_cancelled')
       AND u.starts_at >= (date_trunc(p.allowance_period, (SELECT starts_at FROM s) AT TIME ZONE $7::text) AT TIME ZONE $7::text)
       AND u.starts_at < ((date_trunc(p.allowance_period, (SELECT starts_at FROM s) AT TIME ZONE $7::text) + ('1 ' || p.allowance_period)::interval) AT TIME ZONE $7::text)) AS classes_left
   FROM cb_memberships m JOIN cb_products p ON p.id = m.product_id WHERE m.id = (SELECT membership_id FROM bk))
SELECT CASE WHEN EXISTS (SELECT 1 FROM s) THEN jsonb_build_object(
 'kind', (SELECT kind FROM s), 'class_id', (SELECT class_id FROM s), 'class_name', (SELECT class_name FROM s), 'instructor_name', (SELECT instructor_name FROM s),
 'room_name', (SELECT room_name FROM s), 'starts_at', (SELECT starts_at FROM s), 'ends_at', (SELECT ends_at FROM s),
 'status', (SELECT status FROM s), 'capacity', (SELECT capacity FROM s), 'spaces_left', (SELECT spaces_left FROM s),
 'opens_ok', (SELECT starts_at FROM s) < $6::timestamptz,
 'booking_id', (SELECT id FROM bk), 'booking_status', (SELECT status FROM bk), 'booking_source', (SELECT source FROM bk), 'booking_first_class', COALESCE((SELECT first_class FROM bk), false),
 'booking_unlimited', (SELECT unlimited FROM mb), 'booking_classes_left', (SELECT classes_left FROM mb),
 'credit_left', (SELECT sum(k.delta) FROM cb_credits k WHERE k.customer_id = $2::bigint AND k.kind = 'session' AND k.purchase_id IS NOT DISTINCT FROM (SELECT purchase_id FROM bk)),
 'credit_size', (SELECT sum(k.delta) FILTER (WHERE k.delta > 0 AND k.reason IN ('purchase', 'adjust')) FROM cb_credits k WHERE k.customer_id = $2::bigint AND k.kind = 'session' AND k.purchase_id IS NOT DISTINCT FROM (SELECT purchase_id FROM bk)),
 'min_age', (SELECT min_age FROM cr), 'max_age', (SELECT max_age FROM cr),
 'saved', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', z.id, 'first_name', z.first_name, 'dob', z.dob) ORDER BY z.last_used_at DESC, z.id)
   FROM (SELECT * FROM cb_saved_attendees WHERE customer_id = $2::bigint ORDER BY last_used_at DESC, id LIMIT 20) z), '[]'::jsonb),
 'session_day', ((SELECT starts_at FROM s) AT TIME ZONE $7::text)::date,
 'booking_attendees', COALESCE((SELECT jsonb_agg(a.first_name ORDER BY a.position) FROM cb_attendees a WHERE a.booking_id = (SELECT id FROM bk)), '[]'::jsonb),
 'booking_attendee_count', COALESCE((SELECT attendee_count FROM bk), 1),
 'waitlist_pos', (SELECT pos FROM wl), 'waitlist_count', (SELECT count(*) FROM cb_waitlist WHERE session_id = $1::bigint),
 'terms_ok', EXISTS (SELECT 1 FROM cb_terms_acceptances t WHERE t.customer_id = $2::bigint AND t.version = $5::int),
 'booking', COALESCE((SELECT booking FROM cr), 'open'),
 'members_only', ` + ruleMembersOnly("$8::text", tiersArray("$9")) + ` IS TRUE,
 'included_tier', (SELECT t FROM unnest((SELECT included_tiers FROM cr)) t WHERE t = ANY(` + tiersArray("$9") + `) ORDER BY t LIMIT 1),
 'source', (SELECT CASE WHEN ` + ruleIncluded(tiersArray("$9")) + ` THEN 'included' WHEN EXISTS (SELECT 1 FROM mem) THEN 'membership' WHEN EXISTS (SELECT 1 FROM lot) THEN 'credit' WHEN $4::boolean THEN 'desk' END),
 'mem_unlimited', (SELECT unlimited FROM mem), 'mem_left', (SELECT allowance_count - used FROM mem), 'lot_left', (SELECT lot_left FROM lot),
 'needs_category', EXISTS (SELECT 1 FROM cb_memberships m JOIN cb_products p ON p.id = m.product_id WHERE m.customer_id = $2::bigint AND m.status = 'active' AND p.applies_to LIKE 'category:%')
   OR EXISTS (SELECT 1 FROM cb_credits k JOIN cb_purchases pu ON pu.id = k.purchase_id JOIN cb_products pr ON pr.id = pu.product_id WHERE k.customer_id = $2::bigint AND pr.applies_to LIKE 'category:%')
 ) END`

// bookView is what bookViewSQL answers.
type bookView struct {
	// Kind is the session's kind: class or day.
	Kind           string    `json:"kind"`
	ClassID        *string   `json:"class_id"`
	ClassName      string    `json:"class_name"`
	InstructorName string    `json:"instructor_name"`
	RoomName       string    `json:"room_name"`
	StartsAt       time.Time `json:"starts_at"`
	EndsAt         time.Time `json:"ends_at"`
	Status         string    `json:"status"`
	Capacity       int       `json:"capacity"`
	SpacesLeft     int       `json:"spaces_left"`
	OpensOK        bool      `json:"opens_ok"`

	// Booking is the class's rule: open or none. MembersOnly is the who rule
	// failing for this visitor; IncludedTier is the tier the class is
	// included for.
	Booking      string  `json:"booking"`
	MembersOnly  bool    `json:"members_only"`
	IncludedTier *string `json:"included_tier"`

	// MinAge and MaxAge are the class's age range; Saved the customer's saved
	// attendees; SessionDay the session's local date ("2006-01-02").
	MinAge     *int            `json:"min_age"`
	MaxAge     *int            `json:"max_age"`
	Saved      []savedAttendee `json:"saved"`
	SessionDay string          `json:"session_day"`

	BookingID          int64    `json:"booking_id"`
	BookingStatus      *string  `json:"booking_status"`
	BookingSource      string   `json:"booking_source"`
	BookingFirstClass  bool     `json:"booking_first_class"`
	BookingAttendees   []string `json:"booking_attendees"`
	BookingCount       int      `json:"booking_attendee_count"`
	BookingUnlimited   bool     `json:"booking_unlimited"`
	BookingClassesLeft *int     `json:"booking_classes_left"`
	CreditLeft         *int     `json:"credit_left"`
	CreditSize         *int     `json:"credit_size"`

	WaitlistPos   *int `json:"waitlist_pos"`
	WaitlistCount int  `json:"waitlist_count"`
	TermsOK       bool `json:"terms_ok"`

	Source        string `json:"source"`
	MemUnlimited  bool   `json:"mem_unlimited"`
	MemLeft       *int   `json:"mem_left"`
	LotLeft       *int   `json:"lot_left"`
	NeedsCategory bool   `json:"needs_category"`

	// RefundLine is what a card-paid desk day gets back when cancelled in
	// time; set by bookContent, not read from the database.
	RefundLine string `json:"-"`
}

// loadBookView reads the view. The class category matters only to a customer
// who holds something bound to a category, so the entry is looked up (one
// entities call) and the view read again only then.
func loadBookView(session int64, customer int64, s settings, level string, tiers []string) (*bookView, error) {
	level, tiers = visitorArgs(level, tiers)
	read := func(category string) (*bookView, error) {
		var v *bookView
		err := dbJSON(bookViewSQL, &v, session, customer, category, s.PayAtDesk, s.TermsVersion,
			opensBefore(s, now()).UTC().Format(time.RFC3339), s.Loc.String(), level, tiers)
		return v, err
	}
	v, err := read("")
	if err != nil || v == nil || !v.NeedsCategory || v.ClassID == nil {
		return v, err
	}
	if cat := classCategory(*v.ClassID); cat != "" {
		return read(cat)
	}
	return v, nil
}

// spotsText says the places left in words: "3 spots left", "Full".
func spotsText(left int) string {
	switch {
	case left <= 0:
		return "Full"
	case left == 1:
		return "1 spot left"
	}
	return strconv.Itoa(left) + " spots left"
}

// ordinal is 1st, 2nd, 3rd, 4th, 11th, 21st.
func ordinal(n int) string {
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return strconv.Itoa(n) + suffix
}

func hoursText(h int) string {
	if h == 1 {
		return "1 hour"
	}
	return strconv.Itoa(h) + " hours"
}

// cancelRuleLine is the line under the Book button. A class that starts
// before the free window is over says so instead of promising free cancelling.
func cancelRuleLine(s settings, start, at time.Time) string {
	if s.LateCancelRule == "free" {
		return "Cancellation is always free."
	}
	if !cancelDeadline(start, s).After(at) {
		return "It's less than " + hoursText(s.CancelWindowHours) + " before class, so cancelling counts as a late cancel."
	}
	return "Free cancellation until " + hoursText(s.CancelWindowHours) + " before class."
}

// bookContent builds the section of /book: it reads the session and the
// customer's state, then picks the screen.
func bookContent(q map[string]string, sess *customerSession, s settings, key []byte) (map[string]any, error) {
	if q["step"] == "room" || roomHoldToken(q["hold"], key) {
		return roomBookContent(q, sess, s, key)
	}
	if q["hold"] != "" || q["step"] == "days" {
		return daysBookContent(q, sess, s, key)
	}
	id, ok := parseSessionID(q["session"])
	if !ok || strconv.FormatInt(id, 10) != q["session"] {
		return map[string]any{"screen": "none", "text": "Pick a class on the schedule to book a spot.", "href": "/schedule", "link": "See the schedule"}, nil
	}
	var customer int64
	var level string
	var tiers []string
	if sess != nil {
		customer, level, tiers = sess.CustomerID, sess.Level, sess.Tiers
	}
	v, err := loadBookView(id, customer, s, level, tiers)
	if err != nil {
		return nil, err
	}
	if v != nil && v.Kind == "day" {
		// A desk day cancels by its rule's window, and a card-paid one in time
		// goes back to the card (days_cancel.go).
		if s, _, err = windowFor(id, s); err != nil {
			return nil, err
		}
		if v.BookingSource == "card" && v.BookingID != 0 {
			if v.RefundLine, err = cardRefundLine(v.BookingID); err != nil {
				return nil, err
			}
		}
	}
	return payStep(bookScreen(v, id, q["step"], sess, s, key, now()), v, id, q, sess, s), nil
}

// bookScreen picks the screen: closed, signin, booked (or cancel), terms,
// waitlist, pay, confirm.
func bookScreen(v *bookView, id int64, step string, sess *customerSession, s settings, key []byte, at time.Time) map[string]any {
	if !bookSteps[step] {
		step = ""
	}
	if v == nil {
		return map[string]any{"screen": "closed", "text": "We could not find that class.", "href": "/schedule", "link": "See the schedule"}
	}
	sid := strconv.FormatInt(id, 10)
	start := v.StartsAt.In(s.Loc)
	full := v.SpacesLeft <= 0
	c := map[string]any{
		"class": v.ClassName,
		"when":  start.Format("Mon 2 Jan, 15:04") + " to " + v.EndsAt.In(s.Loc).Format("15:04"),
		"meta":  joinMeta(v.InstructorName, v.RoomName, spotsText(v.SpacesLeft)),
	}
	set := func(screen string, kv ...any) map[string]any {
		c["screen"] = screen
		for i := 0; i+1 < len(kv); i += 2 {
			c[kv[i].(string)] = kv[i+1]
		}
		return c
	}
	closed := func(text string) map[string]any {
		return set("closed", "text", text, "href", "/schedule", "link", "See the schedule")
	}
	switch {
	case v.Status != "scheduled":
		return closed("This class was cancelled.")
	case !v.StartsAt.After(at):
		return closed("This class has already started.")
	case v.Booking == "none" && sess == nil:
		return closed("No booking needed for this class.")
	case !v.OpensOK:
		return closed("Booking for this class is not open yet.")
	}
	if sess == nil {
		next := bookPath(id, "")
		if step == "waitlist" || full {
			next = bookPath(id, "waitlist")
		}
		if s.siteSignin() {
			return set("signin_site", "href", siteSigninHref(next), "link", "Sign in to book")
		}
		f := signinFields(next, s, key)
		return set("signin", "ft", f["ft"], "next", f["next"], "minutes", f["minutes"], "rule", cancelRuleLine(s, start, at))
	}
	csrf := sess.CSRF
	if v.BookingStatus != nil {
		if step == "cancel" {
			late := cancelIsLate(start, at, s)
			lateVal := "0"
			if late {
				lateVal = "1"
			}
			rule := cancelText(late, v.BookingSource, v.BookingUnlimited, s, start)
			if v.RefundLine != "" && (!late || s.LateCancelRule == "free") {
				rule += " " + v.RefundLine
			}
			return set("cancel", "csrf", csrf, "session", sid, "late", lateVal,
				"rule", rule,
				"line", start.Format("Mon 15:04")+" "+v.ClassName)
		}
		return set("booked", bookedFields(v, sess, s, key, start, at)...)
	}
	if v.Booking == "none" && v.WaitlistPos == nil {
		return closed("No booking needed for this class.")
	}
	if v.MembersOnly {
		return closed("This class is for members.")
	}
	back := ""
	if full {
		back = "waitlist"
	}
	if !v.TermsOK {
		return set("terms", "csrf", csrf, "session", sid, "back", back,
			"label", "I accept the waiver and terms (version "+strconv.Itoa(s.TermsVersion)+")", "terms_path", s.TermsPath, "name", sess.Name)
	}
	if full {
		return waitlistScreen(v, set, csrf, sid, s, start, at, step)
	}
	if v.Source == "" {
		return set("pay", "text", "You need a class pack or membership to book this class. Please contact us.")
	}
	screen := set("confirm", "csrf", csrf, "session", sid, "expect", v.Source, "source_line", payLine(v), "rule", cancelRuleLine(s, start, at))
	if attendeePicker(v, s) {
		for k, f := range attendeeFields(v, s, step) {
			screen[k] = f
		}
		if step == "places" && waitlistOpen(v, s, start, at) {
			screen["waitlist_join"] = true
		}
	}
	return screen
}

// attendeePicker is whether the booking screens ask who is coming: the studio
// lets a booking hold more than one person, or the class has an age range.
func attendeePicker(v *bookView, s settings) bool {
	return s.MaxAttendees > 1 || v.MinAge != nil || v.MaxAge != nil
}

// ageRangeText says the class's age range in words: "ages 10 to 12".
func ageRangeText(v *bookView) string {
	switch {
	case v.MinAge != nil && v.MaxAge != nil:
		return "ages " + strconv.Itoa(*v.MinAge) + " to " + strconv.Itoa(*v.MaxAge)
	case v.MinAge != nil:
		return "ages " + strconv.Itoa(*v.MinAge) + " and over"
	case v.MaxAge != nil:
		return "ages up to " + strconv.Itoa(*v.MaxAge)
	}
	return ""
}

// attendeeItem is one saved attendee of the picker: the label shows the age on
// the session's date, and one outside the class's age range is disabled.
func attendeeItem(a savedAttendee, v *bookView) map[string]any {
	item := map[string]any{"id": a.ID, "label": a.FirstName, "disabled": false}
	dob, err1 := time.Parse(dateLayout, a.DOB)
	day, err2 := time.Parse(dateLayout, v.SessionDay)
	if err1 != nil || err2 != nil {
		return item
	}
	age := ageOn(dob, day)
	item["label"] = a.FirstName + " (" + strconv.Itoa(age) + ")"
	if (v.MinAge != nil && age < *v.MinAge) || (v.MaxAge != nil && age > *v.MaxAge) {
		item["disabled"] = true
		item["note"] = "this class is for " + ageRangeText(v) + ", " + a.FirstName + " can't book"
	}
	return item
}

// stepNotice is the line a failed booking step puts above the picker.
func stepNotice(step string, s settings) string {
	switch step {
	case "places":
		return "Not enough places left for everyone. Book for fewer people or join the waitlist."
	case "age":
		return "Someone is outside the age range of this class."
	case "included_party":
		return "This class is included for one person per booking. Book for one person."
	case "credits":
		return "A booking for several people takes one credit or membership class for each person."
	case "card":
		return "A card payment books one place. For several people, pay at the desk or use credits."
	case "attendees":
		return "Check the names and dates of birth (at most " + strconv.Itoa(s.MaxAttendees) + " people)."
	}
	return ""
}

// pickerMax is the most people the picker offers: one when the class is
// included for this visitor (includedMaxPlaces), else max_attendees.
func pickerMax(v *bookView, s settings) int {
	if v.Source == "included" {
		return 1
	}
	return s.MaxAttendees
}

// attendeeFields are the fields the picker adds to the confirm screen and the
// waitlist join screen: the saved attendees, the most people, one empty row
// for a new one, and the notice of the step.
func attendeeFields(v *bookView, s settings, step string) map[string]any {
	items := make([]map[string]any, 0, len(v.Saved))
	for _, a := range v.Saved {
		items = append(items, attendeeItem(a, v))
	}
	f := map[string]any{"picker": true, "attendees": items, "max": pickerMax(v, s), "new_rows": 1}
	if n := stepNotice(step, s); n != "" {
		f["notice"] = n
	}
	if step == "credits" {
		f["credits_href"] = "/pricing"
	}
	return f
}

// waitlistOpen is whether this customer may join the waitlist of the class:
// the cutoff has not passed, the list has room and they could pay with a
// membership, a credit or the class being included.
func waitlistOpen(v *bookView, s settings, start, at time.Time) bool {
	cutoff := start.Add(-time.Duration(s.WaitlistCutoffMinutes) * time.Minute)
	return v.WaitlistPos == nil && !(s.WaitlistCutoffMinutes > 0 && !cutoff.After(at)) && v.WaitlistCount < s.WaitlistMax &&
		(v.Source == "membership" || v.Source == "credit" || v.Source == "included")
}

func joinMeta(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}

// payLine says what the booking will use.
func payLine(v *bookView) string {
	switch v.Source {
	case "included":
		return includedLine(v) + ", so there's nothing to pay."

	case "membership":
		if v.MemUnlimited || v.MemLeft == nil {
			return "It uses your membership, so there's nothing to pay."
		}
		return "It uses one class from your membership (" + strconv.Itoa(max(*v.MemLeft-1, 0)) + " left after this one)."
	case "credit":
		left := 0
		if v.LotLeft != nil {
			left = *v.LotLeft
		}
		return "It uses one credit (" + strconv.Itoa(max(left-1, 0)) + " left after this one)."
	}
	return "You pay at the desk."
}

// includedLine is "Included in Family plus": the tier that makes the class
// free for this visitor, in words.
func includedLine(v *bookView) string {
	if v.IncludedTier == nil {
		return "Included with your membership"
	}
	words := strings.Split(*v.IncludedTier, "-")
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return "Included in " + strings.Join(words, " ")
}

// waitlistScreen is the full-class screen: join, listed, or why not.
func waitlistScreen(v *bookView, set func(string, ...any) map[string]any, csrf, sid string, s settings, start, at time.Time, step string) map[string]any {
	booked := joinMeta(v.InstructorName, strconv.Itoa(v.Capacity)+" of "+strconv.Itoa(v.Capacity)+" booked")
	cutoff := start.Add(-time.Duration(s.WaitlistCutoffMinutes) * time.Minute)
	cutoffLine := "If a spot opens before " + cutoff.Format("15:04") + " we book you in and email you."
	switch {
	case v.WaitlistPos != nil:
		return set("waitlist", "state", "listed", "csrf", csrf, "session", sid, "booked_line", booked,
			"position", "You're "+ordinal(*v.WaitlistPos)+" on the waitlist.", "cutoff_line", cutoffLine)
	case s.WaitlistCutoffMinutes > 0 && !cutoff.After(at):
		return set("waitlist", "state", "closed", "booked_line", booked, "text", "The waitlist for this class is closed.")
	case v.WaitlistCount >= s.WaitlistMax:
		return set("waitlist", "state", "closed", "booked_line", booked, "text", "The waitlist for this class is full.")
	case v.Source != "membership" && v.Source != "credit" && v.Source != "included":
		return set("waitlist", "state", "closed", "booked_line", booked,
			"text", "The waitlist is for members and class pack holders. Please contact us.")
	}
	pay := "It uses one credit when a spot opens."
	if v.Source == "included" {
		pay = includedLine(v) + ", so there's nothing to pay."
	}
	if v.Source == "membership" {
		pay = "It uses your membership, so there's nothing to pay."
		if !v.MemUnlimited && v.MemLeft != nil {
			pay = "It uses one class from your membership."
		}
	}
	screen := set("waitlist", "state", "join", "csrf", csrf, "session", sid, "booked_line", booked,
		"button", "Join the waitlist (you're "+ordinal(v.WaitlistCount+1)+")", "cutoff_line", cutoffLine, "pay_line", pay)
	if attendeePicker(v, s) {
		for k, f := range attendeeFields(v, s, step) {
			screen[k] = f
		}
	}
	return screen
}

// bookedFields are the fields of the "You're booked" screen.
func bookedFields(v *bookView, sess *customerSession, s settings, key []byte, start, at time.Time) []any {
	greeting := "See you " + start.Weekday().String() + "."
	if name := strings.TrimSpace(sess.Name); name != "" {
		greeting = "See you " + start.Weekday().String() + ", " + name + "."
	}
	credits := ""
	switch {
	case v.BookingSource == "credit" && v.CreditLeft != nil && v.CreditSize != nil && *v.CreditSize > *v.CreditLeft:
		credits = "Credits left " + strconv.Itoa(*v.CreditLeft) + " of " + strconv.Itoa(*v.CreditSize)
	case v.BookingSource == "credit" && v.CreditLeft != nil:
		credits = "Credits left " + strconv.Itoa(*v.CreditLeft)
	case v.BookingSource == "membership" && !v.BookingUnlimited && v.BookingClassesLeft != nil:
		credits = "Classes left this period " + strconv.Itoa(max(*v.BookingClassesLeft, 0))
	}
	reminder := "Reminder email the day before."
	// The reminder is due six hours before midnight of the class day; when
	// that has passed already it goes out at once.
	l := start.In(s.Loc)
	if due := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, s.Loc).Add(-6 * time.Hour); !due.After(at) {
		reminder = "Reminder email today."
	}
	if s.LateCancelRule != "free" {
		if d := cancelDeadline(start, s); d.After(at) {
			reminder += " Cancel free until " + d.In(s.Loc).Format("Mon 15:04") + "."
		}
	}
	line := start.Format("Mon 15:04")
	if m := joinMeta(v.RoomName, v.InstructorName); m != "" {
		line += "  " + m
	}
	firstClass := ""
	if v.BookingFirstClass {
		firstClass = "Please arrive 10 minutes early for your first visit."
	}
	who := ""
	if v.BookingCount > 1 && len(v.BookingAttendees) > 0 {
		who = "For " + strings.Join(v.BookingAttendees, ", ")
	}
	icsURL := "/p/class-booking/ics/" + signID(key, "ics", v.BookingID)
	out := []any{"greeting", greeting, "line", line, "credits", credits, "first_class", firstClass,
		"reminder", reminder, "ics_url", icsURL}
	if who != "" {
		out = append(out, "who", who)
	}
	return out
}

// accountViewSQL reads the customer's account in one statement. $1 customer,
// $2 time zone.
const accountViewSQL = `SELECT jsonb_build_object(
 'membership', (SELECT jsonb_build_object('name', p.name, 'renews', m.current_period_end, 'price_cents', p.price_cents, 'currency', p.currency,
     'status', m.status, 'cancel_at_period_end', m.cancel_at_period_end,
     'portal', EXISTS (SELECT 1 FROM cb_customers pc WHERE pc.id = m.customer_id AND pc.stripe_customer_id IS NOT NULL AND pc.stripe_customer_mode = (SELECT mode FROM cb_stripe_state)),
     'unlimited', p.allowance_count IS NULL, 'period', p.allowance_period,
     'classes_left', p.allowance_count - (SELECT COALESCE(sum(u.attendee_count), 0) FROM cb_bookings u WHERE u.membership_id = m.id
       AND u.status IN ('held', 'booked', 'attended', 'no_show', 'late_cancelled')
       AND u.starts_at >= (date_trunc(p.allowance_period, now() AT TIME ZONE $2::text) AT TIME ZONE $2::text)
       AND u.starts_at < ((date_trunc(p.allowance_period, now() AT TIME ZONE $2::text) + ('1 ' || p.allowance_period)::interval) AT TIME ZONE $2::text)),
     'allowance', COALESCE((SELECT jsonb_agg(jsonb_build_object('kind', g.kind, 'unlimited', g.quantity IS NULL,
         'units_left', COALESCE(l.units_left, 0),
         'units_of', COALESCE(l.units_of, CASE WHEN g.kind = 'hour' THEN g.quantity * 60 ELSE g.quantity END, 0),
         'expires_at', l.expires_at) ORDER BY g.kind)
       FROM cb_plan_grants g LEFT JOIN LATERAL (SELECT sum(k.delta) AS units_left, sum(k.delta) FILTER (WHERE k.delta > 0 AND k.reason <> 'cancel') AS units_of,
           min(k.expires_at) FILTER (WHERE k.delta > 0) AS expires_at
         FROM cb_credits k JOIN cb_purchases lp ON lp.id = k.purchase_id
        WHERE k.customer_id = m.customer_id AND k.kind = g.kind AND lp.membership_id = m.id
        GROUP BY k.purchase_id HAVING sum(k.delta) > 0 AND min(k.expires_at) FILTER (WHERE k.delta > 0) > now()
        ORDER BY min(k.expires_at) FILTER (WHERE k.delta > 0), k.purchase_id LIMIT 1) l ON true
       WHERE g.product_id = m.product_id), '[]'::jsonb),
     'active', m.status = 'active' AND (m.current_period_end IS NULL OR m.current_period_end > now()),
     'member_info', CASE WHEN m.status = 'active' AND (m.current_period_end IS NULL OR m.current_period_end > now()) THEN p.member_info END)
   FROM cb_memberships m JOIN cb_products p ON p.id = m.product_id
   WHERE m.customer_id = $1::bigint AND (m.status = 'past_due' OR (m.status = 'active' AND (m.current_period_end IS NULL OR m.current_period_end > now()))) ORDER BY m.id DESC LIMIT 1),
 'credits', COALESCE((SELECT sum(k.delta) FROM cb_credits k WHERE k.customer_id = $1::bigint AND k.kind = 'session' AND (k.expires_at IS NULL OR k.expires_at > now())), 0),
 'receipts', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.paid_at DESC, x.id DESC) FROM (SELECT pu.id, pu.paid_at, COALESCE(pr.name, 'Room booking') AS name, pu.amount_cents, pu.currency
     FROM cb_purchases pu LEFT JOIN cb_products pr ON pr.id = pu.product_id WHERE pu.customer_id = $1::bigint AND pu.status = 'paid' AND pu.paid_at IS NOT NULL
     ORDER BY pu.paid_at DESC, pu.id DESC LIMIT 20) x), '[]'::jsonb),
 'saved_attendees', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.last_used_at DESC, x.id) FROM (SELECT z.id, z.first_name, z.last_used_at,
       date_part('year', age((now() AT TIME ZONE $2::text)::date, z.dob))::int AS age
     FROM cb_saved_attendees z WHERE z.customer_id = $1::bigint ORDER BY z.last_used_at DESC, z.id LIMIT 20) x), '[]'::jsonb),
 'upcoming', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.starts_at) FROM (SELECT b.id AS booking_id, b.session_id, b.room_id, s.kind, COALESCE(s.class_name, '') AS class_name, r.name AS room_name, b.starts_at, COALESCE(s.ends_at, b.ends_at) AS ends_at, b.status, b.attendee_count,
       (SELECT string_agg(a.first_name, ', ' ORDER BY a.position) FROM cb_attendees a WHERE a.booking_id = b.id) AS attendees,
       h.cancel_window_hours, EXISTS (SELECT 1 FROM cb_purchases pu WHERE pu.id = b.purchase_id AND pu.status = 'paid' AND pu.method <> 'stripe') AS desk_paid
     FROM cb_bookings b LEFT JOIN cb_sessions s ON s.id = b.session_id JOIN cb_rooms r ON r.id = COALESCE(s.room_id, b.room_id) LEFT JOIN cb_room_hours h ON h.room_id = b.room_id
     WHERE b.customer_id = $1::bigint AND b.status IN ('held', 'booked', 'attended', 'late_cancelled') AND b.starts_at > now() ORDER BY b.starts_at LIMIT 20) x), '[]'::jsonb),
 'past', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.starts_at DESC) FROM (SELECT b.id AS booking_id, b.room_id, COALESCE(s.class_name, '') AS class_name, r.name AS room_name, b.starts_at, COALESCE(s.ends_at, b.ends_at) AS ends_at, b.status
     FROM cb_bookings b LEFT JOIN cb_sessions s ON s.id = b.session_id JOIN cb_rooms r ON r.id = COALESCE(s.room_id, b.room_id)
     WHERE b.customer_id = $1::bigint AND (b.status IN ('attended', 'no_show', 'late_cancelled', 'booked') AND b.starts_at <= now())
     ORDER BY b.starts_at DESC LIMIT 10) x), '[]'::jsonb),
 'waitlist', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.starts_at) FROM (SELECT w.session_id, s.class_name, s.starts_at,
       (SELECT count(*) FROM cb_waitlist y WHERE y.session_id = w.session_id AND (y.created_at, y.id) < (w.created_at, w.id)) + 1 AS pos
     FROM cb_waitlist w JOIN cb_sessions s ON s.id = w.session_id
     WHERE w.customer_id = $1::bigint AND s.starts_at > now() ORDER BY s.starts_at LIMIT 20) x), '[]'::jsonb))`

type accountView struct {
	Membership *struct {
		Name        string             `json:"name"`
		Renews      *time.Time         `json:"renews"`
		PriceCents  int                `json:"price_cents"`
		Currency    string             `json:"currency"`
		Unlimited   bool               `json:"unlimited"`
		Period      string             `json:"period"`
		ClassesLeft *int               `json:"classes_left"`
		Status      string             `json:"status"`
		CancelAtEnd bool               `json:"cancel_at_period_end"`
		Portal      bool               `json:"portal"`
		Allowance   []accountAllowance `json:"allowance"`
		// Active is a plan that is active with its period not over: the only
		// one that is shown member info and the event code.
		Active bool `json:"active"`
		// MemberInfo is the plan's owner text, null unless the plan is active.
		MemberInfo *string `json:"member_info"`
	} `json:"membership"`
	Credits  int `json:"credits"`
	Receipts []struct {
		PaidAt      time.Time `json:"paid_at"`
		Name        string    `json:"name"`
		AmountCents int64     `json:"amount_cents"`
		Currency    string    `json:"currency"`
	} `json:"receipts"`
	Upcoming []struct {
		BookingID int64     `json:"booking_id"`
		SessionID *int64    `json:"session_id"`
		RoomID    *int64    `json:"room_id"`
		Kind      string    `json:"kind"`
		ClassName string    `json:"class_name"`
		RoomName  string    `json:"room_name"`
		StartsAt  time.Time `json:"starts_at"`
		EndsAt    time.Time `json:"ends_at"`
		Status    string    `json:"status"`
		Count     int       `json:"attendee_count"`
		Attendees string    `json:"attendees"`
		// CancelHours is the room's own window; DeskPaid says the booking was paid at the desk.
		CancelHours *int `json:"cancel_window_hours"`
		DeskPaid    bool `json:"desk_paid"`
	} `json:"upcoming"`
	Saved []struct {
		ID        int64  `json:"id"`
		FirstName string `json:"first_name"`
		Age       int    `json:"age"`
	} `json:"saved_attendees"`
	Past []struct {
		BookingID int64     `json:"booking_id"`
		RoomID    *int64    `json:"room_id"`
		ClassName string    `json:"class_name"`
		RoomName  string    `json:"room_name"`
		StartsAt  time.Time `json:"starts_at"`
		EndsAt    time.Time `json:"ends_at"`
		Status    string    `json:"status"`
	} `json:"past"`
	Waitlist []struct {
		SessionID int64     `json:"session_id"`
		ClassName string    `json:"class_name"`
		StartsAt  time.Time `json:"starts_at"`
		Pos       int       `json:"pos"`
	} `json:"waitlist"`
}

// pastStatus is the word a past booking shows.
var pastStatus = map[string]string{
	"booked": "Booked", "attended": "Attended", "no_show": "Missed", "late_cancelled": "Late cancel",
}

// money prints an amount like "EUR 119" or "EUR 119.50".
func money(cents int, currency string) string {
	out := strconv.Itoa(cents / 100)
	if r := cents % 100; r != 0 {
		out += fmt.Sprintf(".%02d", r)
	}
	return currency + " " + out
}

// accountContent builds the section of /account; without a session it is the
// sign-in form.
func accountContent(sess *customerSession, s settings, key []byte) (map[string]any, error) {
	if sess == nil {
		if s.siteSignin() {
			return map[string]any{"screen": "signin_site", "href": siteSigninHref("/account"), "link": "Sign in to see your bookings"}, nil
		}
		f := signinFields("/account", s, key)
		f["screen"] = "signin"
		return f, nil
	}
	var v accountView
	if err := dbJSON(accountViewSQL, &v, sess.CustomerID, s.Loc.String()); err != nil {
		return nil, err
	}
	c := map[string]any{"screen": "account", "name": sess.Name, "csrf": sess.CSRF, "data_href": accountDataHref}
	if s.siteSignin() {
		c["site"] = true // the site's sign-in owns signing out
	}
	if m := v.Membership; m != nil {
		line := "Membership " + m.Name
		if m.Renews != nil {
			if m.CancelAtEnd {
				line += "   Ends " + m.Renews.In(s.Loc).Format("2 Jan")
			} else {
				line += "   Renews " + m.Renews.In(s.Loc).Format("2 Jan") + ", " + money(m.PriceCents, m.Currency)
			}
		}
		c["membership"] = line
		if m.Status == "past_due" {
			c["membership_status"] = "Payment failed: update your card"
		}
		if m.Portal {
			// the link is offered only when billing is set up; the keys are read only here
			if cfg, err := loadStripeConfig(); err != nil {
				logStep("account stripe", err)
			} else if cfg.ready() {
				c["manage_href"] = "/p/class-booking/portal"
			}
		}
		switch {
		case m.Unlimited:
			c["classes_left"] = "Unlimited classes"
		case m.ClassesLeft != nil:
			c["classes_left"] = "Classes left this " + m.Period + " " + strconv.Itoa(max(*m.ClassesLeft, 0))
		}
		if plan := planCard(m.Allowance, m.Renews, m.Active, m.MemberInfo, c["manage_href"] != nil, s); plan != nil {
			c["plan"] = plan
		}
	}
	if v.Credits > 0 {
		c["credits"] = "Credits left " + strconv.Itoa(v.Credits)
	}
	upcoming := []map[string]any{}
	for _, u := range v.Upcoming {
		row := map[string]any{"when": u.StartsAt.In(s.Loc).Format("Mon 15:04"), "class": u.ClassName, "room": u.RoomName, "cancel_href": "", "note": ""}
		if u.RoomID != nil {
			roomUpcomingRow(row, u.BookingID, u.RoomName, u.StartsAt, u.EndsAt, u.Status, u.CancelHours, u.DeskPaid, s, sess, key)
			upcoming = append(upcoming, row)
			continue
		}
		if u.Kind == "day" {
			row["when"] = u.StartsAt.In(s.Loc).Format("Mon 2 Jan") + ", " + u.StartsAt.In(s.Loc).Format("15:04") + " to " + u.EndsAt.In(s.Loc).Format("15:04")
		}
		switch u.Status {
		case "booked":
			row["cancel_href"] = bookPath(*u.SessionID, "cancel")
		case "attended":
			row["note"] = "Checked in"
		case "late_cancelled":
			row["note"] = "Late cancel"
		default:
			row["note"] = "Held"
		}
		if u.Count > 1 && u.Attendees != "" {
			row["attendees"] = "for " + u.Attendees
		}
		upcoming = append(upcoming, row)
	}
	past := []map[string]any{}
	for _, p := range v.Past {
		if p.RoomID != nil {
			past = append(past, map[string]any{"when": roomWhen(p.StartsAt, p.EndsAt, s.Loc), "class": p.RoomName, "status": pastStatus[p.Status]})
			continue
		}
		past = append(past, map[string]any{"when": p.StartsAt.In(s.Loc).Format("Mon 2 Jan"), "class": p.ClassName, "status": pastStatus[p.Status]})
	}
	waiting := []map[string]any{}
	for _, w := range v.Waitlist {
		waiting = append(waiting, map[string]any{"when": w.StartsAt.In(s.Loc).Format("Mon 15:04"), "class": w.ClassName,
			"position": "You're " + ordinal(w.Pos) + " on the waitlist", "href": bookPath(w.SessionID, "waitlist")})
	}
	c["upcoming"], c["past"], c["waitlist"] = upcoming, past, waiting
	arrival, err := accountArrival(sess.CustomerID, s)
	if err != nil {
		return nil, err
	}
	if len(arrival) > 0 {
		c["arrival"] = arrival
	}
	receipts := []map[string]any{}
	for _, p := range v.Receipts {
		receipts = append(receipts, map[string]any{"when": p.PaidAt.In(s.Loc).Format("2 Jan 2006"), "product": p.Name, "amount": formatMoney(p.AmountCents, p.Currency)})
	}
	c["receipts"] = receipts
	if len(v.Saved) > 0 {
		saved := []map[string]any{}
		for _, a := range v.Saved {
			saved = append(saved, map[string]any{"csrf": sess.CSRF, "id": a.ID, "label": a.FirstName + " (" + strconv.Itoa(a.Age) + ")"})
		}
		c["saved"] = saved
	}
	return c, nil
}
