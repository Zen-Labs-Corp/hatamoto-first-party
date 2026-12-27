package main

import (
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

func init() { publicRoute("POST /days/hold", serveDaysHold) }

// maxHoldDates is how many desk days one hold may take.
const maxHoldDates = 14

// maxDatesIn bounds how many entries of a form are looked at before the
// hold's own limit answers "dates".
const maxDatesIn = 60

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// daysHoldSQL holds a set of desk days for a customer in ONE statement, all or
// none. $1 customer, $2 dates (a JSON array of 'YYYY-MM-DD'), $3 room, $4
// product, $5 hold minutes, $6 the first moment a day cannot be held yet, $7
// the currency step (moneyStep).
//
// It follows bookSQL's capacity rule: the N session rows are locked in id order
// (two holds that overlap lock them in the same order, so they cannot
// deadlock), each claim_seq is bumped guarded by the value read, and the
// purchase and its N held bookings exist only when every guard passed
// (count(ls) = count(want)). A stale guard writes nothing and answers "retry".
//
// A customer with a spendable plan (allowanceCTEs) has the first `use` dates,
// by date, covered by it: those bookings are source membership with
// allowance_used 1 and card_amount 0, and a -1 day row on the plan's lot each,
// written here under the guarded spend_seq bump of the statement that read the
// balance. The other dates are card days at the member price. The purchase is
// the card part: member price times the card days. Nothing is paid by card for
// a covered day.
//
// Reasons: ok, retry, dates (not 1 to 14 distinct dates), product, closed (a
// date has no open day in the room), already, full.
var daysHoldSQL = `WITH want AS (SELECT DISTINCT d::date AS d FROM jsonb_array_elements_text($2::jsonb) d),
 pr AS (SELECT id, COALESCE(credits, 1) AS credits, validity_days, price_cents, currency FROM cb_products
         WHERE id = $4::bigint AND active AND kind = 'drop-in' AND applies_to = 'kind:day'),
 c AS (SELECT id FROM cb_customers WHERE id = $1::bigint AND anonymised_at IS NULL),
 s AS (SELECT s.id, s.starts_at, s.ends_at, s.capacity, s.claim_seq, ` + spacesLeftExpr + ` AS spaces_left,
         row_number() OVER (ORDER BY s.starts_at, s.id) AS n
         FROM cb_sessions s JOIN want ON s.occurs_on = want.d
        WHERE s.kind = 'day' AND s.room_id = $3::bigint AND s.status = 'scheduled' AND s.starts_at > now() AND s.starts_at < $6::timestamptz),
 why AS (SELECT CASE
    WHEN (SELECT count(*) FROM want) NOT BETWEEN 1 AND 14 THEN 'dates'
    WHEN NOT EXISTS (SELECT 1 FROM pr) THEN 'product'
    WHEN NOT EXISTS (SELECT 1 FROM c) THEN 'closed'
    WHEN (SELECT count(*) FROM s) <> (SELECT count(*) FROM want) THEN 'closed'
    WHEN EXISTS (SELECT 1 FROM cb_bookings a WHERE a.session_id IN (SELECT id FROM s) AND a.customer_id = $1::bigint AND a.status IN ('held', 'booked')) THEN 'already'
    WHEN EXISTS (SELECT 1 FROM s WHERE spaces_left < 1) THEN 'full'
    ELSE 'ok' END AS reason),
` + allowanceCTEs("day", "day", "$1::bigint", "greatest((SELECT count(*) FROM want), 1)", "COALESCE((SELECT price_cents FROM pr), 0)", "$7", "'online'") + `,
 lk AS MATERIALIZED (SELECT x.id FROM cb_sessions x WHERE x.id IN (SELECT id FROM s) AND (SELECT reason FROM why) = 'ok' ORDER BY x.id FOR UPDATE),
 ls AS (UPDATE cb_sessions x SET claim_seq = x.claim_seq + 1 FROM s
         WHERE x.id = s.id AND x.id IN (SELECT id FROM lk) AND x.claim_seq = s.claim_seq AND x.capacity > s.capacity - s.spaces_left RETURNING x.id),
 held AS (SELECT (SELECT count(*) FROM ls) = (SELECT count(*) FROM want) AND (SELECT count(*) FROM want) > 0 AS all_ok),
 lc AS (UPDATE cb_customers y SET spend_seq = y.spend_seq + 1 FROM c2 WHERE y.id = c2.id AND y.spend_seq = c2.spend_seq
         AND (SELECT use FROM sp) > 0 AND NOT (SELECT unlimited FROM sp) AND (SELECT all_ok FROM held) RETURNING y.id),
 ok AS (SELECT 1 WHERE (SELECT all_ok FROM held) AND ((SELECT use FROM sp) = 0 OR (SELECT unlimited FROM sp) OR EXISTS (SELECT 1 FROM lc))),
 p AS (INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, credits, validity_days)
        SELECT $1::bigint, pr.id, (SELECT member_price FROM sp) * ((SELECT count(*) FROM s) - (SELECT use FROM sp)), pr.currency, 'stripe', 'pending',
               NULLIF(pr.credits * ((SELECT count(*) FROM s) - (SELECT use FROM sp)), 0), pr.validity_days
          FROM pr WHERE EXISTS (SELECT 1 FROM ok) RETURNING id),
 b AS (INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, first_class, status, source, purchase_id, hold_id, hold_expires_at, price_cents, allowance_used, card_amount)
        SELECT s.id, $1::bigint, s.starts_at, s.ends_at, false, 'held', CASE WHEN s.n <= (SELECT use FROM sp) THEN 'membership' ELSE 'card' END, p.id, p.id,
               now() + make_interval(mins => $5::int + 5),
               CASE WHEN s.n <= (SELECT use FROM sp) THEN 0 ELSE (SELECT member_price FROM sp) END,
               CASE WHEN s.n <= (SELECT use FROM sp) THEN 1 ELSE 0 END,
               CASE WHEN s.n <= (SELECT use FROM sp) THEN 0 ELSE (SELECT member_price FROM sp) END
          FROM s, p RETURNING id, session_id, allowance_used),
 kx AS (INSERT INTO cb_credits (customer_id, kind, delta, reason, purchase_id, booking_id, expires_at)
         SELECT $1::bigint, 'day', -1, 'booking', lot.purchase_id, b.id, lot.expires_at FROM b, lot
          WHERE b.allowance_used > 0 AND NOT (SELECT unlimited FROM sp) RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM p) THEN 'ok' WHEN (SELECT reason FROM why) = 'ok' THEN 'retry' ELSE (SELECT reason FROM why) END,
  'purchase_id', (SELECT id FROM p), 'use', (SELECT use FROM sp), 'full', COALESCE((SELECT jsonb_agg(s.starts_at ORDER BY s.starts_at) FROM s WHERE s.spaces_left < 1), '[]'::jsonb))`

// activeDayBookingSQL is whether customer $1 holds or has booked one of the
// dates $2 in room $3: the state cb_bookings_active_key guards.
const activeDayBookingSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM cb_bookings b JOIN cb_sessions s ON s.id = b.session_id
  WHERE b.customer_id = $1::bigint AND b.status IN ('held', 'booked') AND s.kind = 'day' AND s.room_id = $3::bigint
    AND s.occurs_on IN (SELECT d::date FROM jsonb_array_elements_text($2::jsonb) d)))`

// dayHold is what daysHoldSQL answers.
type dayHold struct {
	Reason     string      `json:"reason"`
	PurchaseID int64       `json:"purchase_id"`
	Use        int         `json:"use"`
	Full       []time.Time `json:"full"`
}

// holdDays runs daysHoldSQL until it does not lose a race: "retry" answers and
// a deadlock between overlapping holds are tried again, after bookTries the
// answer is "busy".
func holdDays(customer int64, dates []string, s settings) (dayHold, error) {
	room, err := dayRoom()
	if err != nil {
		return dayHold{}, err
	}
	product, err := dayProduct()
	if err != nil {
		return dayHold{}, err
	}
	if room == 0 {
		return dayHold{Reason: "closed"}, nil
	}
	if product == 0 {
		return dayHold{Reason: "product"}, nil
	}
	if dates == nil {
		dates = []string{}
	}
	horizon := dayHorizon(s, now()).UTC().Format(time.RFC3339)
	for range bookTries {
		var res dayHold
		err := dbJSON(daysHoldSQL, &res, customer, dates, room, product, s.HoldMinutes, horizon, moneyStep(s.Currency))
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "deadlock") {
				continue
			}
			if lostToActiveBooking(err, activeDayBookingSQL, customer, dates, room) {
				return dayHold{Reason: "already"}, nil
			}
			return dayHold{}, err
		}
		if res.Reason != "retry" {
			return res, nil
		}
	}
	return dayHold{Reason: "busy"}, nil
}

// dayHorizon is the first moment a day cannot be held yet: local midnight
// DayStripDays days after the day of t, the span the strip shows.
func dayHorizon(s settings, t time.Time) time.Time {
	l := t.In(s.Loc)
	return time.Date(l.Year(), l.Month(), l.Day()+s.DayStripDays, 0, 0, 0, 0, s.Loc)
}

// dayRoom is the room of the lowest-id active day rule: the one desk room the
// public strip sells. 0 when there is none.
func dayRoom() (int64, error) {
	var id *int64
	err := dbJSON(`SELECT (SELECT room_id FROM cb_rules WHERE kind = 'day' AND active ORDER BY id LIMIT 1)`, &id)
	if err != nil || id == nil {
		return 0, err
	}
	return *id, nil
}

// dayProduct is the day pass on sale: the cheapest active drop-in of the day
// kind. 0 when there is none.
func dayProduct() (int64, error) {
	var id *int64
	err := dbJSON(`SELECT (SELECT id FROM cb_products WHERE kind = 'drop-in' AND active AND applies_to = 'kind:day' ORDER BY price_cents, id LIMIT 1)`, &id)
	if err != nil || id == nil {
		return 0, err
	}
	return *id, nil
}

// guestFormsPerEmail and guestFormsPerHour bound the anonymous form on its own,
// apart from the sign-in mail budget: per address and for the whole site in one
// hour.
var (
	guestFormsPerEmail = 3
	guestFormsPerHour  = 30
)

// guestFormKey is the counter of the anonymous form posts of the whole site.
const guestFormKey = "guest-form"

// guestFormAllowed counts one post of the anonymous form for the address and
// for the site in the current hour, and reports whether both are within their
// caps. It fails closed.
func guestFormAllowed(email string) bool {
	key, err := signingKey()
	if err != nil {
		logStep("days guest key", err)
		return false
	}
	w := rateWindow()
	n, err := counterBump("h"+addressKey(key, email, w), w)
	if err != nil || n > guestFormsPerEmail {
		if err != nil {
			logStep("days guest counter", err)
		}
		return false
	}
	all, err := counterBump(guestFormKey, w)
	if err != nil {
		logStep("days guest counter", err)
		return false
	}
	return all <= guestFormsPerHour
}

// parseDates reads the dates of a form: repeated values or comma lists, each a
// real YYYY-MM-DD, distinct, in order. ok is false for a bad date or more than
// maxHoldDates.
func parseDates(v url.Values) (dates []string, ok bool) {
	seen := map[string]bool{}
	n := 0
	for _, raw := range v["dates"] {
		for _, d := range strings.Split(raw, ",") {
			d = strings.TrimSpace(d)
			if d == "" {
				continue
			}
			if n++; n > maxDatesIn {
				return nil, false
			}
			if _, err := time.Parse(dayLayout, d); err != nil || !dateRe.MatchString(d) {
				return nil, false
			}
			if !seen[d] {
				seen[d] = true
				dates = append(dates, d)
			}
		}
	}
	sort.Strings(dates)
	return dates, len(dates) <= maxHoldDates
}

// seeDayPass sends the visitor back to the strip with the picked dates and an
// optional message key.
func seeDayPass(dates []string, e string, cookies ...sdk.SetCookie) sdk.HTTPResponse {
	q := url.Values{}
	if len(dates) > 0 {
		q.Set("dates", strings.Join(dates, ","))
	}
	if e != "" {
		q.Set("e", e)
	}
	return privateNoStore(see303("/day-pass", q, cookies...))
}

// serveDaysHold is POST /days/hold: the strip's form. action=update only
// redirects to the strip with the picked dates (no write); action=hold holds
// them all or none and sends the buyer on to /book?step=details. A signed-in
// customer needs the csrf value; a visitor without a session (own sign-in
// mode) is a guest: honeypot, time token, an address and the sign-in caps
// apply. In site sign-in mode a visitor without a customer is sent to sign in.
func serveDaysHold(r sdk.HTTPRequest) sdk.HTTPResponse {
	v, status := parseForm(r, siteOrigin())
	if status != 0 {
		return plain(status, http.StatusText(status))
	}
	dates, ok := parseDates(v)
	if !ok {
		return seeDayPass(nil, "dates")
	}
	if v.Get("action") != "hold" {
		return seeDayPass(dates, "")
	}
	s, refuse := publicSettings("days")
	if refuse != nil {
		return *refuse
	}
	back := dayPassPath(dates)
	sess, cookies, err := currentCustomer(r.Cookies[sessionCookieName], lazyVisitor(), s)
	if err != nil {
		logStep("days session", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	var customer int64
	switch {
	case sess != nil:
		if !ctEq(v.Get("csrf"), sess.CSRF) {
			return plain(http.StatusForbidden, "Forbidden")
		}
		customer = sess.CustomerID
	case s.siteSignin():
		return privateNoStore(signinRedirect(s, back))
	default:
		return guestSignin(v, dates, s)
	}
	hold, err := holdDays(customer, dates, s)
	if err != nil {
		logStep("days hold", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	switch hold.Reason {
	case "ok":
		key, err := signingKey()
		if err != nil {
			logStep("days key", err)
			return plain(http.StatusServiceUnavailable, "try again later")
		}
		return privateNoStore(see303("/book", url.Values{"step": {"details"}, "hold": {signID(key, "hold", hold.PurchaseID)}}, cookies...))
	case "full":
		q := url.Values{"dates": {strings.Join(dates, ",")}, "e": {"full"}}
		return privateNoStore(see303("/day-pass", q, cookies...))
	case "already":
		return privateNoStore(see303("/account", nil, cookies...))
	}
	return seeDayPass(dates, hold.Reason, cookies...)
}

// guestSignin answers a visitor without a session in own mode. An address is
// not proven, so nothing is held for it: whoever the address belongs to (a new
// one, one that signed in before, one with days booked) gets the same answer,
// "check your email", and a sign-in link that returns to the strip, where the
// hold is made signed in. The form has its own caps, and a link counts against
// the sign-in budget of its address only when it is sent.
func guestSignin(v url.Values, dates []string, s settings) sdk.HTTPResponse {
	if v.Get("website") != "" {
		return seeDayPass(dates, "")
	}
	key, err := signingKey()
	if err != nil {
		logStep("days key", err)
		return seeDayPass(dates, "busy")
	}
	if !tokenFresh(key, v.Get("ft"), signinMinAge) {
		return seeDayPass(dates, "again")
	}
	email, ok := normEmail(v.Get("email"))
	if !ok {
		return seeDayPass(dates, "email")
	}
	if !guestFormAllowed(email) {
		return seeDayPass(dates, "busy")
	}
	if !signinPaused() && signinAllowed(email, s.SigninLinksPerHour) {
		sendSigninLink(email, dayPassPath(dates), s)
	}
	return privateNoStore(see303("/signin", url.Values{"step": {"sent"}}))
}

// dayPassPath is the strip with the picked dates, as a sign-in may return to it.
func dayPassPath(dates []string) string {
	if len(dates) == 0 {
		return "/day-pass"
	}
	return "/day-pass?dates=" + strings.Join(dates, ",")
}

// sendSigninLink mails a sign-in link that returns to next (a place cleanNext
// allows, else the account). Failures are only logged: the answer is the same
// either way.
func sendSigninLink(email, next string, s settings) {
	origin := siteOrigin()
	if origin == "" {
		logStep("signin link site url", errNoOrigin)
		return
	}
	next = cleanNext(next)
	raw, err := requestLink(email, next, s.SigninLinkMinutes)
	if err != nil {
		logStep("signin link", err)
		return
	}
	link := origin + "/p/class-booking/s/" + raw
	if next != "" {
		link += "?next=" + url.QueryEscape(next)
	}
	subject, text := composeMail("signin_link", mailFacts{
		Studio: s.StudioName, Sign: s.signName(), Minutes: strconv.Itoa(s.SigninLinkMinutes),
		Links: [][2]string{{"Sign in", link}},
	}, loadTemplates()["signin_link"])
	if err := sendMail(email, subject, text); err != nil {
		logStep("signin link mail", err)
	}
}
