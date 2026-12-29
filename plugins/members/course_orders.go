package main

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// Course orders: what a paid Checkout does once Stripe says it is paid. The
// webhook and the return page both call applyCourseCompleted, in either
// order; the order row's status guards every step, so an order is granted,
// held or mailed once.

// courseHeldKey is the kv flag that says some order is held for a member to
// verify: without it a verified sign-in makes no order query.
const courseHeldKey = "course_orders_held"

// courseSession is the part of a Checkout session the course branch reads.
type courseSession struct {
	ID            string `json:"id"`
	Mode          string `json:"mode"`
	PaymentStatus string `json:"payment_status"`
	PaymentIntent string `json:"payment_intent"`
	Currency      string `json:"currency"`
	AmountTotal   int64  `json:"amount_total"`
	// ClientRef is the member id the server put on a Checkout it started for a
	// signed-in member; the buyer cannot set it.
	ClientRef    string `json:"client_reference_id"`
	TotalDetails struct {
		AmountTax int64 `json:"amount_tax"`
	} `json:"total_details"`
	Metadata struct {
		Order string `json:"hm_course_order"`
		Offer string `json:"hm_course_offer"`
	} `json:"metadata"`
}

// courseOrderOf decodes a Checkout session object. ok is true only for a
// payment-mode session that carries a course order id. It makes no host call.
func courseOrderOf(raw json.RawMessage) (cs courseSession, orderID int64, ok bool) {
	if json.Unmarshal(raw, &cs) != nil || cs.Mode != "payment" {
		return cs, 0, false
	}
	id, err := strconv.ParseInt(cs.Metadata.Order, 10, 64)
	if err != nil || id <= 0 {
		return cs, 0, false
	}
	return cs, id, true
}

// sqlCertRestore is a CTE that follows the enrolment CTE e: a student whose
// enrolment comes back (a repurchase after a refund) gets the withdrawn
// certificate of that course back, with its code, instead of none for ever.
const sqlCertRestore = `k AS (UPDATE course_certificates SET revoked_at = NULL WHERE revoked_at IS NOT NULL ` +
	`AND (member_id, course_id) IN (SELECT member_id, course_id FROM e)) `

const (
	// sqlGrantOrder moves an order from $8 to paid and enrols its member, in one
	// statement: a replay or the webhook and return racing grants once, and a
	// refunded or expired order never grants.
	sqlGrantOrder = `WITH o AS (UPDATE course_orders SET status = 'paid', member_id = $2::bigint, stripe_session_id = $3::text, ` +
		`payment_intent_id = nullif($4::text, ''), amount_total = $5::bigint, tax = $6::bigint, paid_at = $7::timestamptz ` +
		`WHERE id = $1::bigint AND status = $8::text AND (stripe_session_id IS NULL OR stripe_session_id = $3::text) RETURNING id, member_id, courses), ` +
		`e AS (INSERT INTO course_enrolments (member_id, course_id, source, order_id, starts_at) SELECT o.member_id, c.id, 'order', o.id, $7::timestamptz ` +
		`FROM o JOIN course_map c ON c.id = ANY (o.courses) ON CONFLICT (member_id, course_id) DO UPDATE SET source = 'order', order_id = excluded.order_id, ` +
		`revoked_at = NULL, ends_at = NULL, starts_at = excluded.starts_at ` +
		`WHERE course_enrolments.revoked_at IS NOT NULL OR course_enrolments.ends_at IS NOT NULL RETURNING member_id, course_id), ` +
		sqlCertRestore +
		`SELECT jsonb_build_object('granted', (SELECT count(*) FROM o), 'courses', (SELECT count(*) FROM e))`

	// sqlHoldOrder parks a paid order whose address belongs to a member nobody
	// has verified: it answers the order id when this call parked it.
	sqlHoldOrder = `WITH h AS (UPDATE course_orders SET status = 'held', member_id = $2::bigint, stripe_session_id = $3::text, ` +
		`payment_intent_id = nullif($4::text, ''), amount_total = $5::bigint, tax = $6::bigint, paid_at = $7::timestamptz ` +
		`WHERE id = $1::bigint AND status = 'open' AND (stripe_session_id IS NULL OR stripe_session_id = $3::text) RETURNING id) ` +
		`SELECT coalesce(jsonb_agg(h.id), '[]'::jsonb) FROM h`

	sqlExpireOrder = `UPDATE course_orders SET status = 'expired' WHERE id = $1::bigint AND status = 'open' AND (stripe_session_id IS NULL OR stripe_session_id = $2::text)`

	sqlOrderByID = `SELECT coalesce((SELECT jsonb_build_object('id', o.id, 'offer_id', o.offer_id, 'member_id', coalesce(o.member_id, 0), 'email', o.email, ` +
		`'name', o.name, 'courses', o.courses, 'amount', o.amount, 'currency', o.currency, 'status', o.status, 'newsletter', o.newsletter, ` +
		`'stripe_session_id', coalesce(o.stripe_session_id, ''), 'payment_intent_id', coalesce(o.payment_intent_id, ''), 'waiver_at', o.waiver_at, ` +
		`'paid_at', o.paid_at, 'amount_total', o.amount_total, 'tax', o.tax, 'title', f.title, ` +
		`'entity_id', coalesce((SELECT c.entity_id FROM course_map c WHERE c.id = o.courses[1] AND cardinality(o.courses) = 1), '')) ` +
		`FROM course_orders o JOIN course_offers f ON f.id = o.offer_id WHERE o.id = $1::bigint), 'null'::jsonb)`

	// sqlAttachHeld grants the held orders of a member who just verified their
	// address, and answers their ids.
	sqlAttachHeld = `WITH o AS (UPDATE course_orders SET status = 'paid' WHERE member_id = $1::bigint AND status = 'held' RETURNING id, member_id, courses), ` +
		`e AS (INSERT INTO course_enrolments (member_id, course_id, source, order_id, starts_at) SELECT o.member_id, c.id, 'order', o.id, $2::timestamptz ` +
		`FROM o JOIN course_map c ON c.id = ANY (o.courses) ON CONFLICT (member_id, course_id) DO UPDATE SET source = 'order', order_id = excluded.order_id, ` +
		`revoked_at = NULL, ends_at = NULL, starts_at = excluded.starts_at ` +
		`WHERE course_enrolments.revoked_at IS NOT NULL OR course_enrolments.ends_at IS NOT NULL RETURNING member_id, course_id), ` +
		sqlCertRestore +
		`SELECT coalesce(jsonb_agg(o.id), '[]'::jsonb) FROM o`
)

// grantOutcome says what applyCourseCompleted found or did. Held: the order
// waits for its member to verify the address. Granted: the member holds the
// courses.
type grantOutcome struct {
	OrderID, MemberID int64
	Held, Granted     bool
	Waiver            bool // the buyer asked to start at once
	Title, Email      string
	EntityID          string // the course entry of a one-course order
	PaidAt            time.Time
}

func orderByID(id int64) (*orderView, error) {
	var o *orderView
	err := dbJSON(sqlOrderByID, &o, id)
	return o, err
}

// applyCourseCompleted settles the order of a finished Checkout session. It
// is idempotent: a session that is not paid yet is errNotOurs (a later event
// may complete it), an order that has left "open" answers what it holds.
func applyCourseCompleted(cs courseSession, orderID int64, at time.Time) (grantOutcome, error) {
	var out grantOutcome
	if cs.PaymentStatus != "paid" && cs.PaymentStatus != "no_payment_required" {
		return out, errNotOurs
	}
	o, err := orderByID(orderID)
	if err != nil {
		return out, err
	}
	if o == nil || (o.SessionID != "" && o.SessionID != cs.ID) {
		return out, errNotOurs
	}
	out = grantOutcome{OrderID: o.ID, MemberID: o.MemberID, Title: o.Title, Email: o.Email, EntityID: o.EntityID, Waiver: o.WaiverAt != nil, PaidAt: at}
	if o.PaidAt != nil {
		out.PaidAt = *o.PaidAt
	}
	if o.Status != "open" {
		out.Held, out.Granted = o.Status == "held", o.Status == "paid"
		return out, nil
	}
	// Promo codes may lower the price, tax is added on top of it: the net
	// amount may fall short of the order but never exceed it, and the
	// currency must be the order's.
	if net := cs.AmountTotal - cs.TotalDetails.AmountTax; !strings.EqualFold(cs.Currency, o.Currency) || net < 0 || net > o.Amount {
		logWarn("courses: PAID SESSION MISMATCH, nothing granted, order " + strconv.FormatInt(orderID, 10) + " session " + cs.ID + " currency " + strings.ToLower(cs.Currency) + " expected " + strings.ToLower(o.Currency))
		return out, errNotOurs
	}
	cfg, err := loadSettings()
	if err != nil {
		return out, err
	}

	memberID := o.MemberID
	var m *member
	trusted := memberID > 0
	if !trusted {
		email, ok := normEmail(o.Email)
		if !ok {
			return out, errNotOurs
		}
		ref := hashHex(cs.ID)
		if m, err = memberByEmail(email); err != nil {
			return out, err
		}
		if m == nil {
			if m, err = insertStudent(email, o.Name, ref); err != nil {
				return out, err
			}
			if m != nil {
				trusted = true
				newCourseStudent(m, o.Newsletter)
			} else if m, err = memberByEmail(email); err != nil || m == nil {
				return out, errRetry
			}
		}
		if !trusted {
			// The Checkout may have made this member a moment ago in the other path.
			if err = dbJSON(sqlCheckoutOwner, &trusted, m.ID, ref); err != nil {
				return out, err
			}
		}
		memberID = m.ID
	}
	out.MemberID = memberID
	args := []any{orderID, memberID, cs.ID, cs.PaymentIntent, cs.AmountTotal, cs.TotalDetails.AmountTax, timeArg(at)}
	total, tax := cs.AmountTotal, cs.TotalDetails.AmountTax
	o.AmountTotal, o.Tax, o.PaidAt = &total, &tax, &at

	if !trusted {
		var held []int64
		if err := dbJSON(sqlHoldOrder, &held, args...); err != nil {
			return out, err
		}
		out.Held = true
		if len(held) == 1 {
			holdCourseOrder(m, *o, cfg)
		}
		return out, nil
	}
	var res struct {
		Granted int `json:"granted"`
	}
	if err := dbJSON(sqlGrantOrder, &res, append(args, "open")...); err != nil {
		return out, err
	}
	if res.Granted != 1 {
		// Another path moved the order first: say what it holds now.
		if again, err := orderByID(orderID); err == nil && again != nil {
			out.Held, out.Granted = again.Status == "held", again.Status == "paid"
		}
		return out, nil
	}
	out.Granted = true
	logEvent(memberID, "enrol", "order:"+strconv.FormatInt(orderID, 10))
	mailCourseReceipt(*o, cfg, "")
	return out, nil
}

// newCourseStudent records what a student made by an order or a free enrolment
// chose: the newsletter wish and the signup event. The address is not proven
// yet, so the wish is an unconfirmed consent; the first verified sign-in
// confirms it and joins the default lists (sqlConfirmEnrolWish).
func newCourseStudent(m *member, newsletter bool) {
	if newsletter {
		if err := recordConsent(m.ID, "signup", consentTextVersion, pathEnrol, "enrol", false); err != nil {
			logWarn("courses: consent " + hostCode(err))
		}
	}
	logEvent(m.ID, "signup", "enrol")
}

// holdCourseOrder flags that an order waits and mails the receipt with a
// sign-in link, which attaches the order once the address is verified.
func holdCourseOrder(m *member, o orderView, cfg settings) {
	if err := callHost(sdk.FnKVSet, map[string]any{"key": courseHeldKey, "value": "1"}, nil); err != nil {
		logWarn("courses: held flag " + hostCode(err))
	}
	link := ""
	if m != nil && (m.Status == "pending" || m.Status == "active") && rateAllow(m.Email) {
		purpose := "signin"
		if m.Status == "pending" {
			purpose = "confirm"
		}
		base, err := siteBase()
		if err == nil {
			var raw string
			if raw, err = newSignInToken(m.ID, purpose, pathAccount); err == nil {
				link = base + "/p/members/verify?t=" + url.QueryEscape(raw)
			}
		}
		if err != nil {
			logWarn("courses: link " + hostCode(err))
		}
	}
	mailCourseReceipt(o, cfg, link)
}

// mailCourseReceipt sends the receipt of a paid order to the address on it.
func mailCourseReceipt(o orderView, cfg settings, link string) {
	var until time.Time
	if o.WaiverAt == nil && cfg.euWaiver() && o.PaidAt != nil {
		until = o.PaidAt.AddDate(0, 0, 14)
	}
	_ = sendCourseMail(o.Email, receiptMail(o, o.Title, o.WaiverAt != nil, until, link), cfg)
}

// attachCourseOrders grants the orders held for a member who just verified
// their address. Without the held flag it makes no query. It logs errors and
// never blocks the sign-in.
func attachCourseOrders(memberID int64) {
	var kv struct {
		Found bool `json:"found"`
	}
	if err := callHost(sdk.FnKVGet, map[string]any{"key": courseHeldKey}, &kv); err != nil || !kv.Found {
		return
	}
	var ids []int64
	if err := dbJSON(sqlAttachHeld, &ids, memberID, timeArg(now())); err != nil {
		logWarn("signin: course orders " + hostCode(err))
		return
	}
	for _, id := range ids {
		logEvent(memberID, "enrol", "order:"+strconv.FormatInt(id, 10))
	}
}
