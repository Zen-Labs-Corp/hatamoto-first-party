package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// refundRig is the order rig plus the refund statements and a Stripe fake.
type refundRig struct {
	*orderRig
	st        *stripeFake
	ends      int
	partial   map[int64]int64
	openOrder bool
}

func newRefundRig(t *testing.T) *refundRig {
	t.Helper()
	r := &refundRig{orderRig: newOrderRig(t), partial: map[int64]int64{}}
	r.h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `","sender_name":"The School","courses_enabled":"on"}`
	r.st = useStripe(t)
	r.h.db[sqlOrderIDByIntent] = func(a []any) (string, int64, error) {
		for _, o := range r.orders {
			if o.PaymentIntentID == argStr(a, 0) {
				return `{"id":` + strconv.FormatInt(o.ID, 10) + `}`, 0, nil
			}
		}
		return "null", 0, nil
	}
	r.h.db[sqlAnyOpenOrder] = func([]any) (string, int64, error) {
		for _, o := range r.orders {
			if o.Status == "open" {
				return "true", 0, nil
			}
		}
		return "false", 0, nil
	}
	r.h.db[sqlEndOrder] = func(a []any) (string, int64, error) {
		o := r.orders[argInt(a, 0)]
		if o == nil || (o.Status != "open" && o.Status != "held" && o.Status != "paid") {
			return `{"ended":0,"member_id":null}`, 0, nil
		}
		r.ends++
		o.Status = argStr(a, 1)
		for _, c := range o.Courses {
			k := [2]int64{o.MemberID, c}
			if r.enrolled[k] == "order" {
				r.enrolled[k] = "revoked"
			}
		}
		return `{"ended":1,"member_id":` + strconv.FormatInt(o.MemberID, 10) + `}`, 0, nil
	}
	r.h.db[sqlPartialRefund] = func(a []any) (string, int64, error) {
		r.partial[argInt(a, 0)] = argInt(a, 1)
		return "", 1, nil
	}
	return r
}

// paid adds a paid order 1 of member 1 for course 4 with intent pi_c1 and
// the matching enrolment.
func (r *refundRig) paid(mod func(*orderView)) *orderView {
	r.member(1, "ana@example.com", "active")
	total := int64(8900)
	o := r.order(func(o *orderView) {
		o.MemberID, o.Status, o.PaymentIntentID, o.AmountTotal = 1, "paid", "pi_c1", &total
		if mod != nil {
			mod(o)
		}
	})
	for _, c := range o.Courses {
		r.enrolled[[2]int64{1, c}] = "order"
	}
	return o
}

func (r *refundRig) refundCalls() int {
	n := 0
	for _, c := range r.st.calls {
		if strings.HasSuffix(c.url, "/v1/refunds") {
			n++
		}
	}
	return n
}

func TestCourseChargeRefundedFull(t *testing.T) {
	r := newRefundRig(t)
	r.paid(nil)
	status, out := r.post(t, courseEventBody(t, "charge_refunded_full"))
	if status != 200 || out != `{"status":"ok"}` {
		t.Fatalf("%d %s", status, out)
	}
	if r.orders[1].Status != "refunded" || r.enrolled[[2]int64{1, 4}] != "revoked" {
		t.Errorf("order %+v enrolments %v", r.orders[1], r.enrolled)
	}
	if r.events("refund") != 1 || len(r.h.mails) != 1 || r.h.mails[0]["subject"] != "Refund: Basics" || !r.seen["evt_r1"] {
		t.Errorf("events %v mails %d seen %v", r.m.events, len(r.h.mails), r.seen)
	}
	if len(r.st.calls) != 0 {
		t.Errorf("stripe calls %d", len(r.st.calls))
	}
	// A replay changes nothing more.
	if status, out := r.post(t, courseEventBody(t, "charge_refunded_full")); status != 200 || out != `{"status":"duplicate"}` || len(r.h.mails) != 1 {
		t.Errorf("replay %d %s", status, out)
	}
	assertNoSecrets(t, r.h.logs, testStripeKey, testStripeSecret)
}

func TestCourseChargeRefundedPartialKeepsAccess(t *testing.T) {
	r := newRefundRig(t)
	r.paid(nil)
	status, out := r.post(t, courseEventBody(t, "charge_refunded_partial"))
	if status != 200 || out != `{"status":"ok"}` {
		t.Fatalf("%d %s", status, out)
	}
	if r.orders[1].Status != "paid" || r.enrolled[[2]int64{1, 4}] != "order" || r.partial[1] != 2000 || len(r.h.mails) != 0 || r.ends != 0 {
		t.Errorf("order %+v enrolments %v partial %v", r.orders[1], r.enrolled, r.partial)
	}
}

func TestCourseChargeRefundedBeforeCompletion(t *testing.T) {
	r := newRefundRig(t)
	r.member(1, "ana@example.com", "active")
	r.order(func(o *orderView) { o.MemberID = 1 })
	r.st.answers["GET "+stripeAPI+"/v1/checkout/sessions?payment_intent=pi_c1&limit=1"] = [2]string{"200", `{"data":[{"id":"cs_test_c1","metadata":{"hm_course_order":"1","hm_course_offer":"1"}}]}`}
	if status, out := r.post(t, courseEventBody(t, "charge_refunded_full")); status != 200 || out != `{"status":"ok"}` || r.orders[1].Status != "refunded" {
		t.Fatalf("refund: %d %s %+v", status, out, r.orders[1])
	}
	// The completed event now arrives: nothing is granted.
	status, _ := r.post(t, courseEventBody(t, "checkout_completed"))
	if status != 200 || len(r.enrolled) != 0 || r.orders[1].Status != "refunded" || r.events("enrol") != 0 {
		t.Errorf("%d enrolments %v order %+v", status, r.enrolled, r.orders[1])
	}
}

func TestCourseChargeRefundedIgnored(t *testing.T) {
	t.Run("unknown intent and no open order", func(t *testing.T) {
		r := newRefundRig(t)
		r.paid(func(o *orderView) { o.PaymentIntentID = "pi_other" })
		status, out := r.post(t, courseEventBody(t, "charge_refunded_full"))
		if status != 200 || out != `{"status":"ignored"}` || len(r.st.calls) != 0 || r.seen["evt_r1"] {
			t.Errorf("%d %s calls %d seen %v", status, out, len(r.st.calls), r.seen)
		}
	})
	t.Run("an open order but the session is not ours", func(t *testing.T) {
		r := newRefundRig(t)
		r.order(nil)
		r.st.answers["GET "+stripeAPI+"/v1/checkout/sessions?payment_intent=pi_c1&limit=1"] = [2]string{"200", `{"data":[]}`}
		status, out := r.post(t, courseEventBody(t, "charge_refunded_full"))
		if status != 200 || out != `{"status":"ignored"}` || r.orders[1].Status != "open" || r.seen["evt_r1"] {
			t.Errorf("%d %s", status, out)
		}
	})
	for name, c := range map[string]struct {
		mod     func(*orderView)
		session string
	}{
		"a foreign session with the same order id": {func(o *orderView) { o.SessionID = "cs_mine" }, `{"id":"cs_foreign","metadata":{"hm_course_order":"1","hm_course_offer":"1"}}`},
		"a foreign session for another offer":      {nil, `{"id":"cs_foreign","metadata":{"hm_course_order":"1","hm_course_offer":"9"}}`},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRefundRig(t)
			r.member(1, "ana@example.com", "active")
			r.order(func(o *orderView) {
				o.MemberID = 1
				if c.mod != nil {
					c.mod(o)
				}
			})
			r.st.answers["GET "+stripeAPI+"/v1/checkout/sessions?payment_intent=pi_c1&limit=1"] = [2]string{"200", `{"data":[` + c.session + `]}`}
			status, out := r.post(t, courseEventBody(t, "charge_refunded_full"))
			if status != 200 || out != `{"status":"ignored"}` || r.orders[1].Status != "open" || r.ends != 0 || len(r.h.mails) != 0 {
				t.Errorf("%d %s order %+v ends %d", status, out, r.orders[1], r.ends)
			}
		})
	}
	t.Run("no payment intent makes no host call", func(t *testing.T) {
		r := newRefundRig(t)
		body := strings.Replace(courseEventBody(t, "charge_refunded_full"), `"payment_intent":"pi_c1"`, `"payment_intent":null`, 1)
		status, out := r.post(t, body)
		if status != 200 || out != `{"status":"ignored"}` {
			t.Fatalf("%d %s", status, out)
		}
		for _, c := range r.h.dbCalls() {
			t.Errorf("db call %.60s", c.sql)
		}
	})
}

func refundPost(t *testing.T, user string, id string) (int, map[string]any) {
	t.Helper()
	u := asOwner
	switch user {
	case "editor":
		u = asEditor
	case "none":
		u = nil
	}
	return adminPost(t, "/admin/courses/orders/{id}/refund", map[string]string{"id": id}, u, `{}`)
}

func TestOwnerRefund(t *testing.T) {
	r := newRefundRig(t)
	r.paid(nil)
	r.st.answers["POST "+stripeAPI+"/v1/refunds"] = [2]string{"200", `{"id":"re_1"}`}
	for _, u := range []string{"editor", "none"} {
		if code, _ := refundPost(t, u, "1"); code != 403 {
			t.Errorf("%s: %d", u, code)
		}
	}
	if len(r.st.calls) != 0 {
		t.Fatal("a refused caller reached Stripe")
	}
	code, out := refundPost(t, "owner", "1")
	if code != 200 || out["ok"] != true {
		t.Fatalf("%d %v", code, out)
	}
	c := r.st.calls[0]
	if f := c.form(); c.method != "POST" || f.Get("payment_intent") != "pi_c1" || f.Get("metadata[hm_course_order]") != "1" || f.Get("amount") != "" {
		t.Errorf("refund call %s %v", c.method, f)
	}
	if k := c.headers["Idempotency-Key"]; k != "hm-course-refund-1" {
		t.Errorf("key %q", k)
	}
	if r.orders[1].Status != "refunded" || r.enrolled[[2]int64{1, 4}] != "revoked" || r.events("refund") != 1 || len(r.h.mails) != 1 {
		t.Errorf("order %+v enrolments %v events %v mails %d", r.orders[1], r.enrolled, r.m.events, len(r.h.mails))
	}
	// A second refund is a conflict and never reaches Stripe.
	if code, _ := refundPost(t, "owner", "1"); code != http.StatusConflict || len(r.st.calls) != 1 {
		t.Errorf("second refund: %d, calls %d", code, len(r.st.calls))
	}
	if code, _ := refundPost(t, "owner", "9"); code != http.StatusConflict {
		t.Errorf("unknown order: %d", code)
	}
	assertNoSecrets(t, r.h.logs, testStripeKey, testStripeSecret)
}

func TestOwnerRefundStripeRefuses(t *testing.T) {
	r := newRefundRig(t)
	r.paid(nil)
	r.st.answers["POST "+stripeAPI+"/v1/refunds"] = [2]string{"400", `{"error":{"message":"` + testStripeKey + `"}}`}
	code, out := refundPost(t, "owner", "1")
	if code != 200 || out["ok"] != false || out["reason"] != "refused" {
		t.Fatalf("%d %v", code, out)
	}
	if r.orders[1].Status != "paid" || r.enrolled[[2]int64{1, 4}] != "order" || len(r.h.mails) != 0 {
		t.Errorf("order changed: %+v", r.orders[1])
	}
	r.st.answers["POST "+stripeAPI+"/v1/refunds"] = [2]string{"503", ``}
	if _, out := refundPost(t, "owner", "1"); out["reason"] != "down" {
		t.Errorf("down: %v", out)
	}
	assertNoSecrets(t, r.h.logs, testStripeKey, testStripeSecret)
}

func TestBundleRefundKeepsOtherEnrolments(t *testing.T) {
	r := newRefundRig(t)
	r.paid(func(o *orderView) { o.Courses = []int64{4, 5} })
	r.enrolled[[2]int64{1, 6}] = "comp"
	r.st.answers["POST "+stripeAPI+"/v1/refunds"] = [2]string{"200", `{"id":"re_1"}`}
	if code, out := refundPost(t, "owner", "1"); code != 200 || out["ok"] != true {
		t.Fatalf("%d %v", code, out)
	}
	if r.enrolled[[2]int64{1, 4}] != "revoked" || r.enrolled[[2]int64{1, 5}] != "revoked" || r.enrolled[[2]int64{1, 6}] != "comp" {
		t.Errorf("enrolments %v", r.enrolled)
	}
}

func TestOwnerRefundHeldOrderWithoutIntent(t *testing.T) {
	r := newRefundRig(t)
	r.paid(func(o *orderView) { o.Status, o.PaymentIntentID = "held", "" })
	if code, out := refundPost(t, "owner", "1"); code != 200 || out["ok"] != true || len(r.st.calls) != 0 || r.orders[1].Status != "refunded" {
		t.Fatalf("%d %v calls %d", code, out, len(r.st.calls))
	}
}

func TestAdminOrdersList(t *testing.T) {
	r := newRefundRig(t)
	r.h.db[sqlAdminOrders] = func(a []any) (string, int64, error) {
		if argStr(a, 0) != "" && argStr(a, 0) != "paid" {
			t.Errorf("status arg %v", a)
		}
		return `[{"id":1,"created_at":"2027-01-01T12:00:00Z","email":"ana@example.com","title":"Basics","amount":8900,"currency":"EUR","tax":1700,"amount_total":10600,` +
			`"status":"paid","waiver":true,"refunded_amount":0},{"id":2,"created_at":"2027-01-01T12:00:00Z","email":"b@example.com","title":"Basics","amount":8900,"currency":"EUR","tax":null,"amount_total":null,"status":"open","waiver":false,"refunded_amount":0}]`, 0, nil
	}
	if code, _ := adminGet(t, "/admin/courses/orders", asEditor, nil); code != 403 {
		t.Errorf("editor: %d", code)
	}
	if code, _ := adminGet(t, "/admin/courses/orders", nil, nil); code != 403 {
		t.Errorf("signed out: %d", code)
	}
	code, out := adminGet(t, "/admin/courses/orders", asOwner, map[string][]string{"status": {"paid"}})
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	rows := out["orders"].([]any)
	a, b := rows[0].(map[string]any), rows[1].(map[string]any)
	if a["amount"] != "89.00" || a["tax"] != "17.00" || a["amount_total"] != "106.00" || a["can_refund"] != true || a["waiver"] != true || b["can_refund"] != false || b["tax"] != "" {
		t.Errorf("rows %v %v", a, b)
	}
	if code, _ := adminGet(t, "/admin/courses/orders", asOwner, map[string][]string{"status": {"nope"}}); code != 400 {
		t.Errorf("bad status: %d", code)
	}
}

func TestCourseRefundSQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlOrderIDByIntent, sqlAnyOpenOrder, sqlEndOrder, sqlPartialRefund, sqlAdminOrders} {
		assertGuardWords(t, q)
	}
}

// TestEndOrderRevokesCertificate: the statement that ends an order marks the
// certificate of the course.
func TestEndOrderRevokesCertificate(t *testing.T) {
	for _, want := range []string{"UPDATE course_certificates c SET revoked_at = $4::timestamptz"} {
		if !strings.Contains(sqlEndOrder, want) {
			t.Errorf("sqlEndOrder lacks %q", want)
		}
	}
}
