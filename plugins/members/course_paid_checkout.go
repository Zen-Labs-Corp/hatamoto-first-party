package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// The paid branch of POST /enrol: one order row, one Stripe Checkout session
// in payment mode. The price, currency and courses are copied from the offer
// row in SQL; no request field names an amount. Nothing is granted here: the
// order is settled by the webhook or by the return page.

const checkoutCourseWait = 8 * time.Second // same budget as checkoutWait

const (
	sqlInsertOrder = `WITH i AS (INSERT INTO course_orders (offer_id, member_id, email, name, courses, amount, currency, newsletter, waiver_at, created_at) ` +
		`SELECT o.id, nullif($2::bigint, 0), $3::text, $4::text, o.courses, o.amount, o.currency, $5::boolean, $6::timestamptz, $7::timestamptz ` +
		`FROM course_offers o WHERE o.id = $1::bigint AND o.open AND o.amount > 0 RETURNING id) ` +
		`SELECT coalesce(jsonb_agg(i.id), '[]'::jsonb) FROM i`
	sqlOrderSession = `UPDATE course_orders SET stripe_session_id = $2 WHERE id = $1::bigint AND status = 'open'`
	sqlOrderAbandon = `UPDATE course_orders SET status = 'expired' WHERE id = $1::bigint AND status = 'open'`

	// sqlCoursesEnrolled counts the courses of a list (a JSON array of ids)
	// the member can open now.
	sqlCoursesEnrolled = `SELECT jsonb_build_object('n', count(*)) FROM course_enrolments e WHERE e.member_id = $1::bigint ` +
		`AND e.course_id IN (SELECT x::bigint FROM jsonb_array_elements_text($2::jsonb) x) AND e.revoked_at IS NULL ` +
		`AND e.starts_at <= $3::timestamptz AND (e.ends_at IS NULL OR e.ends_at > $3::timestamptz)`
)

// enrolPaid starts the Checkout of a paid offer. c is the course (or the
// bundle) the offer is for and c.Offer the offer; origin is the site's.
func enrolPaid(form url.Values, sess *session, cfg settings, c *coursePrice, origin string) sdk.HTTPResponse {
	o := c.Offer
	back := enrolBack(c)
	soon := func() sdk.HTTPResponse {
		return noticePage(http.StatusOK, "Enrolment opens soon", noticeSoon, back)
	}
	tryLater := func() sdk.HTTPResponse {
		return noticePage(http.StatusServiceUnavailable, "Try again later", "Checkout could not be started. Please try again in a moment.", back)
	}
	if o == nil || !cfg.stripeReady() || !o.priceReady() {
		return soon()
	}
	var email, name, customerID string
	var memberID int64
	if sess != nil {
		email, memberID = sess.Email, sess.MemberID
		if o.Kind == "bundle" {
			ids, _ := json.Marshal(o.Courses)
			var have struct {
				N int `json:"n"`
			}
			if err := dbJSON(sqlCoursesEnrolled, &have, memberID, string(ids), timeArg(now())); err != nil {
				logWarn("courses: enrolled " + hostCode(err))
				return tryLater()
			}
			if have.N >= len(o.Courses) {
				return noticePage(http.StatusOK, "Already enrolled", noticeEnrolled, pathAccount)
			}
		}
		plan, err := planOf(memberID)
		if err != nil {
			logWarn("courses: plan " + hostCode(err))
			return tryLater()
		}
		customerID = plan.CustomerID
	} else {
		var ok bool
		if email, ok = normEmail(form.Get("email")); !ok {
			return noticePage(http.StatusUnprocessableEntity, "Check the address", "Enter a valid email address.", back)
		}
		name = studentName(form.Get("name"))
	}
	newsletter := sess == nil && form.Get("newsletter") == "1"
	var waiverAt any
	if cfg.euWaiver() && form.Get("waiver") == "1" {
		waiverAt = timeArg(now())
	}

	var ids []int64
	if err := dbJSON(sqlInsertOrder, &ids, o.ID, memberID, email, name, newsletter, waiverAt, timeArg(now())); err != nil {
		logWarn("courses: order " + hostCode(err))
		return tryLater()
	}
	if len(ids) != 1 {
		return soon()
	}
	orderID := ids[0]
	order := strconv.FormatInt(orderID, 10)

	f := url.Values{
		"mode":                    {"payment"},
		"line_items[0][price]":    {o.PriceID},
		"line_items[0][quantity]": {"1"},
		"payment_method_types[0]": {"card"},
		"allow_promotion_codes":   {"true"},
		// The session stays in the Price's currency, which the order records.
		"adaptive_pricing[enabled]":                      {"false"},
		"metadata[hm_course_order]":                      {order},
		"metadata[hm_course_offer]":                      {strconv.FormatInt(o.ID, 10)},
		"payment_intent_data[metadata][hm_course_order]": {order},
		// The braces are Stripe's placeholder and stay literal.
		"success_url": {origin + "/welcome?session_id={CHECKOUT_SESSION_ID}"},
		"cancel_url":  {origin + back},
	}
	if memberID != 0 {
		f.Set("client_reference_id", strconv.FormatInt(memberID, 10))
	}
	if customerID != "" {
		f.Set("customer", customerID)
	} else {
		f.Set("customer_email", email)
	}
	if cfg.StripeTax {
		f.Set("automatic_tax[enabled]", "true")
		if customerID != "" {
			f.Set("customer_update[address]", "auto")
			f.Set("customer_update[name]", "auto")
		}
	}

	var out struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	err := stripeCall(cfg, "POST", "/v1/checkout/sessions", f, courseIdem("checkout", order), newDeadline(checkoutCourseWait), &out)
	switch {
	case err != nil:
		logWarn("courses: checkout " + err.Error())
	case !checkoutURLOK(out.URL) || !checkoutSessionRe.MatchString(out.ID):
		logWarn("courses: checkout unexpected answer")
	default:
		if err := dbExec(sqlOrderSession, orderID, out.ID); err != nil {
			// The webhook still settles the order: it matches an empty session id.
			logWarn("courses: order session " + hostCode(err))
		}
		return leavePage("You are leaving for secure checkout", "You will pay on Stripe. Card details never reach this site.", out.URL, "Continue to secure checkout")
	}
	if err := dbExec(sqlOrderAbandon, orderID); err != nil {
		logWarn("courses: order abandon " + hostCode(err))
	}
	return tryLater()
}
