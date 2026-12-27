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
// product, $5 hold minutes, $6 the first moment a day cannot be held yet.
//
// It follows bookSQL's capacity rule: the N session rows are locked in id order
// (two holds that overlap lock them in the same order, so they cannot
// deadlock), each claim_seq is bumped guarded by the value read, and the
// purchase and its N held bookings exist only when every guard passed
// (count(ls) = count(want)). A stale guard writes nothing and answers "retry".
// The hold is capacity only: nothing is paid or spent here.
//
// Reasons: ok, retry, dates (not 1 to 14 distinct dates), product, closed (a
// date has no open day in the room), already, full.
const daysHoldSQL = `WITH want AS (SELECT DISTINCT d::date AS d FROM jsonb_array_elements_text($2::jsonb) d),
 pr AS (SELECT id, COALESCE(credits, 1) AS credits, validity_days, price_cents, currency FROM cb_products
         WHERE id = $4::bigint AND active AND kind = 'drop-in' AND applies_to = 'kind:day'),
 c AS (SELECT id FROM cb_customers WHERE id = $1::bigint AND anonymised_at IS NULL),
 s AS (SELECT s.id, s.starts_at, s.ends_at, s.capacity, s.claim_seq, ` + spacesLeftExpr + ` AS spaces_left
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
 lk AS MATERIALIZED (SELECT x.id FROM cb_sessions x WHERE x.id IN (SELECT id FROM s) AND (SELECT reason FROM why) = 'ok' ORDER BY x.id FOR UPDATE),
 ls AS (UPDATE cb_sessions x SET claim_seq = x.claim_seq + 1 FROM s
         WHERE x.id = s.id AND x.id IN (SELECT id FROM lk) AND x.claim_seq = s.claim_seq AND x.capacity > s.capacity - s.spaces_left RETURNING x.id),
 p AS (INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, credits, validity_days)
        SELECT $1::bigint, pr.id, pr.price_cents * (SELECT count(*) FROM s), pr.currency, 'stripe', 'pending', pr.credits * (SELECT count(*) FROM s), pr.validity_days
          FROM pr WHERE (SELECT count(*) FROM ls) = (SELECT count(*) FROM want) AND (SELECT count(*) FROM want) > 0 RETURNING id),
 b AS (INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, first_class, status, source, purchase_id, hold_id, hold_expires_at)
        SELECT s.id, $1::bigint, s.starts_at, s.ends_at, false, 'held', 'card', p.id, p.id, now() + make_interval(mins => $5::int + 5) FROM s, p RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM p) THEN 'ok' WHEN (SELECT reason FROM why) = 'ok' THEN 'retry' ELSE (SELECT reason FROM why) END,
  'purchase_id', (SELECT id FROM p), 'full', COALESCE((SELECT jsonb_agg(s.starts_at ORDER BY s.starts_at) FROM s WHERE s.spaces_left < 1), '[]'::jsonb))`

// activeDayBookingSQL is whether customer $1 holds or has booked one of the
// dates $2 in room $3: the state cb_bookings_active_key guards.
const activeDayBookingSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM cb_bookings b JOIN cb_sessions s ON s.id = b.session_id
  WHERE b.customer_id = $1::bigint AND b.status IN ('held', 'booked') AND s.kind = 'day' AND s.room_id = $3::bigint
    AND s.occurs_on IN (SELECT d::date FROM jsonb_array_elements_text($2::jsonb) d)))`

// dayHold is what daysHoldSQL answers.
type dayHold struct {
	Reason     string      `json:"reason"`
	PurchaseID int64       `json:"purchase_id"`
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
		err := dbJSON(daysHoldSQL, &res, customer, dates, room, product, s.HoldMinutes, horizon)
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

// Limits of the anonymous hold. An address is not proven, so the holds of a
// guest are counted on their own (never against the sign-in mail budget), cover
// few dates, and only so many unpaid guest days may be held at once.
var (
	guestMaxDates      = 3
	guestHoldsPerEmail = 3
	guestHoldsPerHour  = 30
	guestHeldCap       = 20
)

// guestHoldKey is the counter of the guest holds of the whole site.
const guestHoldKey = "guest-holds"

// guestHeldSQL counts the live held days of customers who never signed in.
const guestHeldSQL = `SELECT to_jsonb(count(*)) FROM cb_bookings b JOIN cb_customers c ON c.id = b.customer_id
  WHERE b.status = 'held' AND b.hold_expires_at > now() AND c.signed_in_at IS NULL`

// guestHoldAllowed counts one guest hold attempt for the address and for the
// site in the current hour, and reports whether both are within their caps. It
// fails closed. The sign-in counters are not touched.
func guestHoldAllowed(email string) bool {
	key, err := signingKey()
	if err != nil {
		logStep("days guest key", err)
		return false
	}
	w := rateWindow()
	n, err := counterBump("h"+addressKey(key, email, w), w)
	if err != nil || n > guestHoldsPerEmail {
		if err != nil {
			logStep("days guest counter", err)
		}
		return false
	}
	all, err := counterBump(guestHoldKey, w)
	if err != nil {
		logStep("days guest counter", err)
		return false
	}
	return all <= guestHoldsPerHour
}

// guestCustomerSQL keeps the customer of an address (a new address gets an
// unverified row, a known one is left as it is) without a sign-in token. $1
// email, $2 the email key. It answers the id and whether the customer has
// signed in before.
const guestCustomerSQL = `WITH c AS (INSERT INTO cb_customers (email, email_key) VALUES ($1::text, $2::text)
   ON CONFLICT ON CONSTRAINT cb_customers_email_key DO UPDATE SET email = EXCLUDED.email, email_key = COALESCE(cb_customers.email_key, EXCLUDED.email_key)
   RETURNING id, signed_in_at)
SELECT jsonb_build_object('id', (SELECT id FROM c), 'verified', (SELECT signed_in_at IS NOT NULL FROM c))`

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
		id, res := guestCustomer(v, dates, s)
		if res != nil {
			return *res
		}
		customer = id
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
		q := url.Values{"dates": {strings.Join(dates, ",")}, "full": {"1"}}
		return privateNoStore(see303("/day-pass", q, cookies...))
	case "already":
		return privateNoStore(see303("/account", nil, cookies...))
	}
	return seeDayPass(dates, hold.Reason, cookies...)
}

// guestCustomer is the customer of a visitor without a session in own mode:
// found or made from the address of the form, unverified. An address that
// signed in before gets a sign-in link instead of a hold (a guest never holds
// for a verified customer). A non-nil response is the answer to give.
func guestCustomer(v url.Values, dates []string, s settings) (int64, *sdk.HTTPResponse) {
	reply := func(e string) (int64, *sdk.HTTPResponse) {
		res := seeDayPass(dates, e)
		return 0, &res
	}
	if v.Get("website") != "" {
		return reply("")
	}
	key, err := signingKey()
	if err != nil {
		logStep("days key", err)
		return reply("busy")
	}
	if !tokenFresh(key, v.Get("ft"), signinMinAge) {
		return reply("again")
	}
	email, ok := normEmail(v.Get("email"))
	if !ok {
		return reply("email")
	}
	if !guestHoldAllowed(email) {
		return reply("busy")
	}
	if len(dates) > guestMaxDates {
		return reply("dates")
	}
	var held int
	if err := dbJSON(guestHeldSQL, &held); err != nil || held >= guestHeldCap {
		if err != nil {
			logStep("days guest held", err)
		}
		return reply("busy")
	}
	var c struct {
		ID       int64 `json:"id"`
		Verified bool  `json:"verified"`
	}
	if err := dbJSON(guestCustomerSQL, &c, email, emailKey(key, email)); err != nil || c.ID == 0 {
		logStep("days customer", err)
		return reply("busy")
	}
	if c.Verified {
		if !signinPaused() && signinAllowed(email, s.SigninLinksPerHour) {
			sendSigninLink(email, dayPassPath(dates), s)
		}
		res := privateNoStore(see303("/signin", url.Values{"step": {"sent"}}))
		return 0, &res
	}
	return c.ID, nil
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
