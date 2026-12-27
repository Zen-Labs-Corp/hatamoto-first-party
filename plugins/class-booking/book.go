package main

import (
	"errors"
	"time"

	"hatamoto.dev/sdk"
)

// usableMembershipSQL selects the usable membership of the customer, best
// first: active, period not over, applying to the class category, and either
// unlimited or below its allowance in the local week or month of the session.
// A limited membership counts the attendees of the bookings that held, took or
// forfeited a place, and the party of n (an SQL expression) must fit what is
// left. It reads the CTE s and the arguments $2 customer, $3 category and $7
// time zone.
func usableMembershipSQL(n string) string {
	return `SELECT mm.id, mm.unlimited, mm.allowance_count, mm.used FROM (
  SELECT m.id, p.allowance_count IS NULL AS unlimited, p.allowance_count,
    (SELECT COALESCE(sum(u.attendee_count), 0) FROM cb_bookings u WHERE u.membership_id = m.id
       AND u.status IN ('held', 'booked', 'attended', 'no_show', 'late_cancelled')
       AND u.starts_at >= (date_trunc(p.allowance_period, (SELECT starts_at FROM s) AT TIME ZONE $7::text) AT TIME ZONE $7::text)
       AND u.starts_at < ((date_trunc(p.allowance_period, (SELECT starts_at FROM s) AT TIME ZONE $7::text) + ('1 ' || p.allowance_period)::interval) AT TIME ZONE $7::text)) AS used
  FROM cb_memberships m JOIN cb_products p ON p.id = m.product_id
  WHERE m.customer_id = $2::bigint AND m.status = 'active' AND (m.current_period_end IS NULL OR m.current_period_end > now())
    AND CASE WHEN (SELECT kind FROM s) = 'day' THEN p.applies_to = 'kind:day'
      ELSE p.applies_to = 'all' OR ($3::text <> '' AND p.applies_to = 'category:' || $3::text) END) mm
 WHERE mm.unlimited OR mm.used + ` + n + ` <= mm.allowance_count ORDER BY mm.unlimited DESC, mm.id LIMIT 1`
}

// usableLotSQL selects the credit lot of the customer that expires first. A
// lot is the credits of one purchase (no purchase: credits given by hand,
// valid for every class); it is usable when something is left, it does not
// expire before the session starts, and its product applies to the class. One
// lot must cover all n credits (an SQL expression); a party never spans lots.
// A day session (kind 'day') takes only the lots and memberships of a kind:day
// product, and a class never takes those; a hand-given lot is class-only.
// It reads the CTE s (with its kind) and the arguments $2 customer and $3 category.
func usableLotSQL(n string) string {
	return `SELECT k.purchase_id, min(k.expires_at) FILTER (WHERE k.delta > 0) AS expires_at, sum(k.delta) AS lot_left
  FROM cb_credits k LEFT JOIN cb_purchases pu ON pu.id = k.purchase_id LEFT JOIN cb_products pr ON pr.id = pu.product_id
 WHERE k.customer_id = $2::bigint AND k.kind = 'session'
   AND (pu.status IS DISTINCT FROM 'refunded')
   AND CASE WHEN (SELECT kind FROM s) = 'day' THEN k.purchase_id IS NOT NULL AND pr.applies_to = 'kind:day'
     ELSE k.purchase_id IS NULL OR pr.applies_to = 'all' OR ($3::text <> '' AND pr.applies_to = 'category:' || $3::text) END
 GROUP BY k.purchase_id
HAVING sum(k.delta) >= ` + n + ` AND (min(k.expires_at) FILTER (WHERE k.delta > 0) IS NULL OR min(k.expires_at) FILTER (WHERE k.delta > 0) > (SELECT starts_at FROM s))
 ORDER BY 2 NULLS LAST, 1 NULLS LAST LIMIT 1`
}

// bookSQL gives one place of a session to a customer, or says why not. Args:
// $1 session, $2 customer, $3 class category, $4 allow desk, $5 terms version,
// $6 opens before, $7 time zone, $8 waitlist id (0 = direct booking), $9
// cutoff minutes (0 = none), $10 expected source (” = any), $11 desk (staff
// walk-in), $12 add anyway, $13 actor role, $14 actor id, $15 desk product (0 =
// none named): the product a public desk booking owes, kept for the roster and
// Paid at desk, $16 the visitor's level and $17 the visitor's tiers (a JSON
// array), both read by the server from the access provider, and $18 a
// waitlist entry that was included when it joined (promotion has no visitor),
// and $19 the attendees, a JSON array of {first_name, dob} built by
// parseAttendees ('[]' = one place for the customer themself). A promotion
// ($8 > 0) reads the attendees of its waitlist entry instead, never $19.
//
// A booking takes n places, n = the number of attendees (at least 1), all or
// none: every insert (the booking, its attendees, the saved attendees, the
// credit row) hangs off b, which only exists when the claim_seq guard passed
// for n places. The class's age range (min_age, max_age of its rule) is checked
// on the session's local date: a class with an age range needs named attendees
// who all fit it, else "age". Not enough places for n is "places" ("full" is
// none left). One credit lot must hold n credits, a membership n classes of its
// allowance; else the next source applies.
//
// The class's booking rule (cb_class_rules) applies to every booking except a
// desk walk-in ($11): "none" is closed, a who rule the visitor fails is
// members_only (a promotion, $8 > 0, was checked when it joined), and a
// visitor with an included tier, or an included waitlist entry, takes the
// source included: no membership class, no credit, nothing owed. An included
// booking holds at most includedMaxPlaces people, else included_party.
//
// A desk booking is the front desk's walk-in: it skips the terms and the
// booking horizon ($6) and is allowed until the class ends, and it writes an
// audit row for the actor ($13, $14). With $12 as well it ignores the capacity
// (the owner adds one more person; the audit detail says over_capacity) but
// still bumps claim_seq guarded by the value it read. All four are false or ”
// for every other caller, which then behaves as before.
//
// "closed" is: session missing, not scheduled, started, not open yet ($6),
// inside the cutoff when $9 > 0, customer missing or anonymised, or $8 > 0 and
// that waitlist entry is not this customer's for this session.
//
// The capacity rule, for every lane (book, promotion, pay's hold, desk
// walk-in): a statement that gives a place away, or lowers the capacity of a
// session, bumps cb_sessions.claim_seq guarded by the value it read; a
// statement that spends a credit or an allowance bumps cb_customers.spend_seq
// the same way. Under READ COMMITTED a concurrent winner changed the row, so
// Postgres re-checks the guard on the new row version, the stale value fails,
// the statement inserts nothing and the caller retries with a fresh snapshot.
// A count in a CTE alone is not safe: it reads the snapshot.
var bookSQL = `WITH s AS (SELECT s.id, s.kind, s.starts_at, s.ends_at, s.capacity, s.claim_seq, s.status, ` + spacesLeftExpr + ` AS spaces_left FROM cb_sessions s WHERE s.id = $1::bigint),
 c AS (SELECT id, spend_seq FROM cb_customers WHERE id = $2::bigint AND anonymised_at IS NULL),
 ` + ruleCTE("$1::bigint") + `,
 att AS (SELECT CASE WHEN $8::bigint > 0 THEN COALESCE((SELECT w.attendees FROM cb_waitlist w WHERE w.id = $8::bigint AND w.customer_id = $2::bigint), '[]'::jsonb) ELSE $19::jsonb END AS a),
 n AS (SELECT GREATEST(jsonb_array_length(a), 1) AS n FROM att),
 mem AS (` + usableMembershipSQL("(SELECT n FROM n)") + `),
 lot AS (` + usableLotSQL("(SELECT n FROM n)") + `),
 pick AS (SELECT CASE WHEN NOT $11::boolean AND ($18::boolean OR ` + ruleIncluded(tiersArray("$17")) + `) THEN 'included' WHEN EXISTS (SELECT 1 FROM mem) THEN 'membership' WHEN EXISTS (SELECT 1 FROM lot) THEN 'credit' WHEN $4::boolean THEN 'desk' END AS source),
 why AS (SELECT CASE
    WHEN NOT EXISTS (SELECT 1 FROM s) OR (SELECT status FROM s) <> 'scheduled'
      OR CASE WHEN $11::boolean THEN (SELECT ends_at FROM s) <= now() ELSE (SELECT starts_at FROM s) <= now() OR (SELECT starts_at FROM s) >= $6::timestamptz END
      OR ($9::int > 0 AND (SELECT starts_at FROM s) - make_interval(mins => $9::int) <= now())
      OR NOT EXISTS (SELECT 1 FROM c)
      OR (NOT $11::boolean AND ` + ruleNone + `)
      OR ($8::bigint > 0 AND NOT EXISTS (SELECT 1 FROM cb_waitlist w WHERE w.id = $8::bigint AND w.session_id = $1::bigint AND w.customer_id = $2::bigint)) THEN 'closed'
    WHEN EXISTS (SELECT 1 FROM cb_bookings a WHERE a.session_id = $1::bigint AND a.customer_id = $2::bigint
      AND (a.status IN ('held', 'booked') OR ($11::boolean AND a.status IN ('attended', 'no_show')))) THEN 'already'
    WHEN NOT $11::boolean AND $8::bigint = 0 AND ` + ruleMembersOnly("$16::text", tiersArray("$17")) + ` THEN 'members_only'
    WHEN NOT $11::boolean AND NOT EXISTS (SELECT 1 FROM cb_terms_acceptances t WHERE t.customer_id = $2::bigint AND t.version = $5::int) THEN 'terms'
    WHEN NOT $11::boolean AND ` + ruleAgeRefused("(SELECT a FROM att)", "((SELECT starts_at FROM s) AT TIME ZONE $7::text)::date") + ` THEN 'age'
    WHEN NOT $11::boolean AND ($18::boolean OR ` + ruleIncluded(tiersArray("$17")) + ` IS TRUE) AND (SELECT n FROM n) > ` + includedMaxPlaces + ` THEN 'included_party'
    WHEN NOT ($11::boolean AND $12::boolean) AND (SELECT spaces_left FROM s) < 1 THEN 'full'
    WHEN NOT ($11::boolean AND $12::boolean) AND (SELECT spaces_left FROM s) < (SELECT n FROM n) THEN 'places'
    WHEN (SELECT source FROM pick) IS NULL THEN 'no_payment'
    WHEN $10::text <> '' AND (SELECT source FROM pick) <> $10::text THEN 'changed'
    ELSE 'ok' END AS reason),
 ls AS (UPDATE cb_sessions x SET claim_seq = x.claim_seq + 1 FROM s WHERE x.id = s.id AND x.claim_seq = s.claim_seq
    AND (($11::boolean AND $12::boolean) OR x.capacity >= s.capacity - s.spaces_left + (SELECT n FROM n)) AND (SELECT reason FROM why) = 'ok' RETURNING x.id),
 lc AS (UPDATE cb_customers y SET spend_seq = y.spend_seq + 1, last_seen_at = now() FROM c WHERE y.id = c.id AND y.spend_seq = c.spend_seq AND EXISTS (SELECT 1 FROM ls) RETURNING y.id),
 b AS (INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, first_class, status, source, purchase_id, membership_id, desk_product_id, attendee_count)
    SELECT s.id, $2::bigint, s.starts_at, s.ends_at,
      NOT EXISTS (SELECT 1 FROM cb_bookings o WHERE o.customer_id = $2::bigint AND o.status IN ('booked', 'attended', 'no_show')),
      'booked', pick.source,
      CASE WHEN pick.source = 'credit' THEN (SELECT purchase_id FROM lot) END,
      CASE WHEN pick.source = 'membership' THEN (SELECT id FROM mem) END,
      CASE WHEN pick.source = 'desk' AND $15::bigint > 0 THEN $15::bigint END,
      (SELECT n FROM n)
    FROM s, pick WHERE EXISTS (SELECT 1 FROM lc) RETURNING id, source, purchase_id, first_class, attendee_count),
 ab AS (INSERT INTO cb_attendees (booking_id, position, first_name, dob)
    SELECT b.id, e.ord, e.v->>'first_name', (e.v->>'dob')::date FROM b, att, jsonb_array_elements(att.a) WITH ORDINALITY e(v, ord) RETURNING id),
 sv AS (INSERT INTO cb_saved_attendees (customer_id, first_name, dob)
    SELECT $2::bigint, e->>'first_name', (e->>'dob')::date FROM b, att, jsonb_array_elements(att.a) e
    WHERE (SELECT count(*) FROM cb_saved_attendees z WHERE z.customer_id = $2::bigint) < 20
    ON CONFLICT (customer_id, lower(first_name), dob) DO UPDATE SET last_used_at = now() RETURNING id),
 k AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, booking_id, expires_at)
    SELECT $2::bigint, -b.attendee_count, 'booking', b.purchase_id, b.id, (SELECT expires_at FROM lot) FROM b WHERE b.source = 'credit' RETURNING id),
 w AS (DELETE FROM cb_waitlist WHERE id = $8::bigint AND EXISTS (SELECT 1 FROM b) RETURNING id),
 au AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id, detail)
    SELECT $13::text, $14::text, 'walkin', 'booking', b.id, CASE WHEN (SELECT spaces_left FROM s) < 1 THEN 'over_capacity' ELSE '' END
    FROM b WHERE $11::boolean RETURNING id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT CASE WHEN $8::bigint > 0 THEN 'waitlist_promoted' ELSE 'booked' END, b.id FROM b
    ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM b) THEN 'booked' WHEN (SELECT reason FROM why) = 'ok' THEN 'retry' ELSE (SELECT reason FROM why) END,
  'booking_id', (SELECT id FROM b), 'source', (SELECT source FROM b), 'first_class', COALESCE((SELECT first_class FROM b), false))`

// bookArgs are the arguments of bookSQL.
type bookArgs struct {
	Session, Customer int64
	Category          string
	AllowDesk         bool
	TermsVersion      int
	OpensBefore       time.Time
	TZ                string
	WaitlistID        int64
	CutoffMinutes     int
	Expect            string
	// Desk marks a staff walk-in, AddAnyway lets it exceed the capacity, and
	// ActorRole and ActorID name the staff member for the audit row.
	Desk, AddAnyway    bool
	ActorRole, ActorID string
	// DeskProduct is the product a public desk booking owes; 0 = none named.
	DeskProduct int64
	// Level and Tiers are the visitor's, read by the server (no level is
	// public). Included is the snapshot of a waitlist entry that joined with
	// an included tier. None of them ever comes from a form.
	Level    string
	Tiers    []string
	Included bool
	// Attendees are the named people of the booking, from parseAttendees
	// (never straight from a form); none = one place for the customer. A
	// promotion ignores it: the waitlist entry holds its own.
	Attendees []attendee
}

// bookResult is what bookSQL answers. Reason is one of booked, closed,
// already, members_only, terms, age, included_party, full, places, no_payment, changed, or
// (from bookSeat) busy.
type bookResult struct {
	Reason     string `json:"reason"`
	BookingID  int64  `json:"booking_id"`
	Source     string `json:"source"`
	FirstClass bool   `json:"first_class"`
}

// bookTries is how often bookSeat repeats a statement that lost a race.
const bookTries = 8

// bookSeat runs bookSQL until it does not lose a race to a concurrent booking:
// the statement answers "retry" when its row versions were stale. After
// bookTries tries the answer is "busy".
func bookSeat(a bookArgs) (bookResult, error) {
	level, tiers := visitorArgs(a.Level, a.Tiers)
	for range bookTries {
		var res bookResult
		err := dbJSON(bookSQL, &res, a.Session, a.Customer, a.Category, a.AllowDesk, a.TermsVersion,
			a.OpensBefore.UTC().Format(time.RFC3339), a.TZ, a.WaitlistID, a.CutoffMinutes, a.Expect,
			a.Desk, a.AddAnyway && a.Desk, a.ActorRole, a.ActorID, a.DeskProduct, level, tiers, a.Included, attendeesArg(a.Attendees))
		if err != nil {
			if lostToActiveBooking(err, activeBookingSQL, a.Session, a.Customer) {
				return bookResult{Reason: "already"}, nil
			}
			return bookResult{}, err
		}
		if res.Reason != "retry" {
			return res, nil
		}
	}
	return bookResult{Reason: "busy"}, nil
}

// activeBookingSQL is whether customer $2 holds session $1 as held or
// booked: the state the unique index cb_bookings_active_key guards.
const activeBookingSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM cb_bookings WHERE session_id = $1::bigint AND customer_id = $2::bigint AND status IN ('held', 'booked')))`

// activeBookingOfSQL is the same for the session and customer of booking $1,
// other than that booking.
const activeBookingOfSQL = `SELECT to_jsonb(EXISTS (SELECT 1 FROM cb_bookings a JOIN cb_bookings o ON o.session_id = a.session_id AND o.customer_id = a.customer_id AND o.id <> a.id WHERE a.id = $1::bigint AND o.status IN ('held', 'booked')))`

// lostToActiveBooking reports whether a failed booking statement lost the race
// to a booking of the same customer on the same session that committed in
// between. The host error carries no SQLSTATE, so it reads the state, never
// the error text: only a database refusal (invalid_argument) is checked, and
// a failed check is not a lost race.
func lostToActiveBooking(err error, sql string, args ...any) bool {
	var he *sdk.HostError
	if !errors.As(err, &he) || he.Code != sdk.ErrInvalidArgument {
		return false
	}
	var held bool
	return dbJSON(sql, &held, args...) == nil && held
}

// attendeesArg is the attendee list as bookSQL's $19: never null.
func attendeesArg(list []attendee) []attendee {
	if list == nil {
		return []attendee{}
	}
	return list
}

// opensBefore is the first moment a session cannot be booked yet: local
// midnight BookingOpensDays days after the day of t. It is the rule the
// schedule page shows ("Booking opens ...").
func opensBefore(s settings, t time.Time) time.Time {
	l := t.In(s.Loc)
	return time.Date(l.Year(), l.Month(), l.Day()+s.BookingOpensDays, 0, 0, 0, 0, s.Loc)
}

// classCategory is the category of a class entry, "" when it is unknown or
// not a short text.
func classCategory(classID string) string {
	var e struct {
		Fields struct {
			Category any `json:"category"`
		} `json:"fields"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": classID}, &e); err != nil {
		return ""
	}
	c, ok := e.Fields.Category.(string)
	if !ok || len([]rune(c)) > 80 {
		return ""
	}
	return plainText(c, false)
}
