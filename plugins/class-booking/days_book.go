package main

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

// The /book screens of a desk-day hold, reached with step=days (the picked
// dates, a Continue form), step=details (terms and payment of a hold) and
// step=booked with hold=<token> (the booking). The token is signed
// (signID "hold") and names the pending purchase of the hold. Content keys:
//
// class_book screen "days": dates [{label, hours}], summary, cancel_line,
//   dates_value (comma list), ft, csrf or guest (email and honeypot), can_hold.
// screen "details": dates, summary, cancel_line, held_line, hold, ft, csrf,
//   terms {label, path} (until the terms were accepted), open_url (the stored
//   Checkout link), pay_label, credits (button text), desk (button text),
//   change_href, notice.
// screen "days_booked": dates [{label, hours, ics_url}], room, arrival (the
//   verified owner only, a list of lines), arrival_note (guest or anonymous), waiting.
//
// Arrival text is read only for a verified session that owns the purchase; it
// is never put into content for anyone else.

// holdNotices are the lines a step sent back with (the e query key).
var holdNotices = map[string]string{
	"terms": "Please accept the house rules to continue.",
	"pay":   "Payment is not available right now. Please try again.",
	"busy":  "Too many people are booking right now. Please try again in a moment.",
}

// holdViewSQL reads a hold and its bookings, whatever state they are in. $1
// purchase, $2 terms version. The bookings are those of the purchase; once the
// hold was paid with day credits they belong to the credit lots, and are the
// customer's day bookings made by that one statement (they share its
// updated_at). Null when there is no such purchase of a day product.
const holdViewSQL = `WITH p AS (SELECT pu.id, pu.customer_id, pu.status, pu.currency, pu.product_id, pu.created_at, pu.checkout_url, pu.checkout_expires_at
     FROM cb_purchases pu JOIN cb_products pr ON pr.id = pu.product_id WHERE pu.id = $1::bigint AND pr.applies_to = 'kind:day'),
 bk AS (SELECT b.id, b.status, b.starts_at, b.ends_at, b.hold_expires_at, b.allowance_used, b.card_amount, s.room_id FROM cb_bookings b JOIN cb_sessions s ON s.id = b.session_id
          WHERE b.hold_id = $1::bigint AND s.kind = 'day')
SELECT (SELECT jsonb_build_object('customer_id', c.id, 'signed_in', c.signed_in_at IS NOT NULL, 'status', p.status,
    'product', pr.name, 'unit_cents', pr.price_cents, 'currency', p.currency,
    'checkout_url', CASE WHEN p.checkout_expires_at > now() THEN p.checkout_url END,
    'terms_ok', EXISTS (SELECT 1 FROM cb_terms_acceptances t WHERE t.customer_id = c.id AND t.version = $2::int),
    'day_credits', COALESCE((SELECT sum(k.delta) FROM cb_credits k JOIN cb_purchases lp ON lp.id = k.purchase_id JOIN cb_products lr ON lr.id = lp.product_id
        WHERE k.customer_id = c.id AND k.kind = 'session' AND lp.status IS DISTINCT FROM 'refunded' AND lr.applies_to = 'kind:day'
          AND (k.expires_at IS NULL OR k.expires_at > now())), 0),
    'cancel_hours', COALESCE((SELECT r.cancel_hours FROM cb_rules r WHERE r.kind = 'day' AND r.room_id = (SELECT room_id FROM bk ORDER BY starts_at LIMIT 1) ORDER BY r.active DESC, r.id LIMIT 1), 14),
    'bookings', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', bk.id, 'status', bk.status, 'starts_at', bk.starts_at, 'ends_at', bk.ends_at,
        'hold_expires_at', bk.hold_expires_at, 'room', rm.name, 'arrival', COALESCE(rm.arrival_text, ''),
        'allowance_used', bk.allowance_used, 'card_amount', bk.card_amount) ORDER BY bk.starts_at, bk.id)
        FROM bk JOIN cb_rooms rm ON rm.id = bk.room_id), '[]'::jsonb))
  FROM p JOIN cb_customers c ON c.id = p.customer_id AND c.anonymised_at IS NULL JOIN cb_products pr ON pr.id = p.product_id)`

// holdView is what holdViewSQL answers.
type holdView struct {
	CustomerID  int64         `json:"customer_id"`
	SignedIn    bool          `json:"signed_in"`
	Status      string        `json:"status"`
	Product     string        `json:"product"`
	UnitCents   int           `json:"unit_cents"`
	Currency    string        `json:"currency"`
	CheckoutURL string        `json:"checkout_url"`
	TermsOK     bool          `json:"terms_ok"`
	DayCredits  int           `json:"day_credits"`
	CancelHours int           `json:"cancel_hours"`
	Bookings    []holdBooking `json:"bookings"`
}

type holdBooking struct {
	ID          int64      `json:"id"`
	Status      string     `json:"status"`
	StartsAt    time.Time  `json:"starts_at"`
	EndsAt      time.Time  `json:"ends_at"`
	HoldExpires *time.Time `json:"hold_expires_at"`
	Room        string     `json:"room"`
	Arrival     string     `json:"arrival"`
	// AllowanceUsed is the plan days the booking spent (0 or 1), CardAmount
	// what is paid by card for it; nil on a booking made before plans.
	AllowanceUsed int  `json:"allowance_used"`
	CardAmount    *int `json:"card_amount"`
}

// alive is whether the hold can still be paid: pending, and every booking held
// with its hold not lapsed.
func (v *holdView) alive(at time.Time) bool {
	if v.Status != "pending" || len(v.Bookings) == 0 {
		return false
	}
	for _, b := range v.Bookings {
		if b.Status != "held" || b.HoldExpires == nil || !b.HoldExpires.After(at) {
			return false
		}
	}
	return true
}

// again is the strip with the dates of the hold ticked, for "pick again".
func (v *holdView) again(loc *time.Location) string {
	days := make([]string, len(v.Bookings))
	for i, b := range v.Bookings {
		days[i] = b.StartsAt.In(loc).Format(dayLayout)
	}
	return dayPassPath(days)
}

// dayLines is the dates of a list of bookings, each with its hours.
func dayLines(bs []holdBooking, loc *time.Location, key []byte, ics bool) []map[string]any {
	out := make([]map[string]any, 0, len(bs))
	for _, b := range bs {
		l := map[string]any{"label": b.StartsAt.In(loc).Format("Mon 2 Jan"), "hours": b.StartsAt.In(loc).Format("15:04") + " to " + b.EndsAt.In(loc).Format("15:04")}
		if ics {
			l["ics_url"] = "/p/class-booking/ics/" + signID(key, "ics", b.ID)
		}
		out = append(out, l)
	}
	return out
}

// daysBookContent builds /book for a hold or for step=days. It never fails a
// render on bad input: an unknown token is "This hold has ended."
func daysBookContent(q map[string]string, sess *customerSession, s settings, key []byte) (map[string]any, error) {
	ended := func(href string) map[string]any {
		return map[string]any{"screen": "closed", "class": "Desk days", "when": "", "text": "This hold has ended.", "href": href, "link": "Pick your days again"}
	}
	if q["hold"] == "" {
		return daysStepContent(q, sess, s, key)
	}
	pid, ok := verifyID(key, "hold", q["hold"])
	if !ok {
		return ended(pathDayPass), nil
	}
	var v *holdView
	if err := dbJSON(holdViewSQL, &v, pid, s.TermsVersion); err != nil {
		return nil, err
	}
	if v == nil {
		return ended(pathDayPass), nil
	}
	// Only the owner sees a hold: the signed-in customer it belongs to, or
	// anyone with the token while its customer never signed in (a guest).
	owner := sess != nil && sess.CustomerID == v.CustomerID
	switch {
	case sess != nil && !owner:
		return ended(pathDayPass), nil
	case sess == nil && v.SignedIn:
		href := "/signin"
		if s.siteSignin() {
			href = siteSigninHref("/account")
		}
		return map[string]any{"screen": "closed", "class": "Desk days", "when": "", "text": "Sign in to see this booking.", "href": href, "link": "Sign in"}, nil
	}
	at := now()
	if q["step"] == "booked" {
		return daysBookedContent(v, sess, owner, s, key), nil
	}
	if !v.alive(at) {
		return ended(v.again(s.Loc)), nil
	}
	return daysDetailsContent(q, v, sess, s, key, at), nil
}

// daysStepContent is step=days: the picked dates, and the form that holds them.
func daysStepContent(q map[string]string, sess *customerSession, s settings, key []byte) (map[string]any, error) {
	picked := pickedDates(q)
	if len(picked) == 0 {
		return map[string]any{"screen": "closed", "class": "Desk days", "when": "", "text": "Pick your days first.", "href": pathDayPass, "link": "See the desk days"}, nil
	}
	list := make([]string, 0, len(picked))
	for d := range picked {
		list = append(list, d)
	}
	sort.Strings(list)
	rows := make([]map[string]any, 0, len(list))
	for _, d := range list {
		t, err := time.ParseInLocation(dayLayout, d, s.Loc)
		if err != nil {
			continue
		}
		rows = append(rows, map[string]any{"label": t.Format("Mon 2 Jan"), "hours": ""})
	}
	c := map[string]any{"screen": "days", "dates": rows, "dates_value": strings.Join(list, ","), "ft": formToken(key)}
	price, err := loadDayPrice()
	if err != nil {
		return nil, err
	}
	if price != nil {
		c["summary"] = strconv.Itoa(len(list)) + " " + dayWord(len(list)) + ", " + money(price.PriceCents*len(list), price.Currency)
		c["can_hold"] = true
		if aq := quoteFor("day", sess, len(list), price.PriceCents, s); aq.applies(price.PriceCents * len(list)) {
			withAllowance(c, quoteLines(aq, "day", len(list), s))
			delete(c, "summary")
		}
	}
	if sess != nil {
		c["csrf"] = sess.CSRF
	} else if !s.siteSignin() {
		c["guest"] = true
	}
	return c, nil
}

// loadDayPrice is the day pass on sale, nil when there is none.
func loadDayPrice() (*dayPrice, error) {
	id, err := dayProduct()
	if err != nil || id == 0 {
		return nil, err
	}
	var price *dayPrice
	err = dbJSON(`SELECT to_jsonb(x) FROM (SELECT name, price_cents, currency FROM cb_products WHERE id = $1::bigint) x`, &price, id)
	return price, err
}

// daysDetailsContent is step=details of a live hold.
func daysDetailsContent(q map[string]string, v *holdView, sess *customerSession, s settings, key []byte, at time.Time) map[string]any {
	n := len(v.Bookings)
	covered, cardCents := 0, 0
	for _, b := range v.Bookings {
		if b.AllowanceUsed > 0 {
			covered++
		}
		if b.CardAmount != nil {
			cardCents += *b.CardAmount
		} else {
			cardCents += v.UnitCents
		}
	}
	total := money(cardCents, v.Currency)
	first := v.Bookings[0]
	end := *first.HoldExpires
	for _, b := range v.Bookings {
		if b.HoldExpires.Before(end) {
			end = *b.HoldExpires
		}
	}
	held := end.Add(-5 * time.Minute) // the last five minutes are for a payment on its way
	c := map[string]any{
		"screen": "details", "dates": dayLines(v.Bookings, s.Loc, key, false),
		"summary":     strconv.Itoa(n) + " " + dayWord(n) + ", " + total,
		"cancel_line": dayCancelLine(v.CancelHours, []dayStripRow{{StartsAt: first.StartsAt}}, s),
		"held_line":   "Held until " + held.In(s.Loc).Format("15:04") + ".",
		"hold":        q["hold"], "ft": formToken(key), "pay_label": "Pay " + total,
		"change_href": v.again(s.Loc),
	}
	if covered > 0 {
		c["summary"] = strconv.Itoa(n) + " " + dayWord(n)
		lines := []map[string]string{{"label": strconv.Itoa(covered) + " desk " + dayWord(covered) + " from your plan", "value": ""}}
		if covered < n {
			lines = append(lines, map[string]string{"label": strconv.Itoa(n-covered) + " " + dayWord(n-covered) + " by card", "value": total})
		}
		withAllowance(c, append(lines, map[string]string{"label": "To pay", "value": total}))
		if covered == n {
			c["pay_label"] = "Book days"
		}
	} else if cardCents != v.UnitCents*n {
		c["summary"] = strconv.Itoa(n) + " " + dayWord(n)
		withAllowance(c, []map[string]string{{"label": "At member rate", "value": total}})
	}
	if sess != nil {
		c["csrf"] = sess.CSRF
		if v.DayCredits >= n {
			c["credits"] = "Use " + strconv.Itoa(n) + " day " + creditWord(n)
		}
		if s.PayAtDesk {
			c["desk"] = "Pay at the desk"
		}
	}
	if !v.TermsOK {
		c["terms"] = map[string]any{"label": "I accept the house rules (version " + strconv.Itoa(s.TermsVersion) + ")", "path": s.TermsPath}
	}
	if v.CheckoutURL != "" {
		c["open_url"] = v.CheckoutURL
	}
	if m := holdNotices[q["e"]]; m != "" {
		c["notice"] = m
	}
	return c
}

func creditWord(n int) string {
	if n == 1 {
		return "credit"
	}
	return "credits"
}

// daysBookedContent is step=booked. A paid hold says "You're booked" with
// its dates and calendar links; arrival text only for the verified owner. A
// hold not yet paid says so (the payment can be seconds behind the return).
func daysBookedContent(v *holdView, sess *customerSession, owner bool, s settings, key []byte) map[string]any {
	var booked []holdBooking
	for _, b := range v.Bookings {
		if b.Status == "booked" || b.Status == "attended" {
			booked = append(booked, b)
		}
	}
	if len(booked) == 0 {
		if v.Status == "pending" && len(v.Bookings) > 0 {
			return map[string]any{"screen": "days_booked", "waiting": "We are waiting for the payment."}
		}
		return map[string]any{"screen": "closed", "class": "Desk days", "when": "", "text": "This hold has ended.", "href": pathDayPass, "link": "Pick your days again"}
	}
	c := map[string]any{"screen": "days_booked", "dates": dayLines(booked, s.Loc, key, true), "room": booked[0].Room}
	switch {
	case owner && sess != nil:
		if lines := arrivalLines(arrivalText(booked[0].Arrival, s)); len(lines) > 0 {
			c["arrival"] = lines
		}
	default:
		c["arrival_note"] = "Your booking details are in your email."
	}
	return c
}

// arrivalLines splits arrival text into its non-empty lines, one paragraph
// each: the text is plain, never markup, and the template escapes it.
func arrivalLines(text string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}
