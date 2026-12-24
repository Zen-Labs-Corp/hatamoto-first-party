package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func courseEventBody(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "course_events", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(raw))
}

// orderRig is the stripe webhook rig plus a model of course orders and
// enrolments (member -> course -> "active" | "revoked" | "comp").
type orderRig struct {
	*stripeHookRig
	m        *model
	orders   map[int64]*orderView
	enrolled map[[2]int64]string
	students []string
	joins    []int64
	attaches int
}

func newOrderRig(t *testing.T) *orderRig {
	t.Helper()
	r := &orderRig{stripeHookRig: newStripeHookRig(t), orders: map[int64]*orderView{}, enrolled: map[[2]int64]string{}}
	r.m = r.applied.m
	withSite(r.h)
	r.h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `","sender_name":"The School"}`
	r.m.segments = append(r.m.segments, &segmentRow{ID: 1, Kind: "list", Slug: "news", Name: "News", DefaultOn: true})
	r.h.db[sqlOrderByID] = func(a []any) (string, int64, error) {
		o := r.orders[argInt(a, 0)]
		if o == nil {
			return "null", 0, nil
		}
		return mustJSON(o), 0, nil
	}
	enrol := func(o *orderView) int {
		n := 0
		for _, c := range o.Courses {
			k := [2]int64{o.MemberID, c}
			if st := r.enrolled[k]; st == "" || st == "revoked" || st == "timed" {
				r.enrolled[k] = "order"
				n++
			}
		}
		return n
	}
	r.h.db[sqlGrantOrder] = func(a []any) (string, int64, error) {
		o := r.orders[argInt(a, 0)]
		if o == nil || o.Status != argStr(a, 7) || (o.SessionID != "" && o.SessionID != argStr(a, 2)) {
			return `{"granted":0,"courses":0}`, 0, nil
		}
		total, tax, at := argInt(a, 4), argInt(a, 5), argTime(a, 6)
		o.Status, o.MemberID, o.SessionID, o.PaymentIntentID, o.AmountTotal, o.Tax, o.PaidAt = "paid", argInt(a, 1), argStr(a, 2), argStr(a, 3), &total, &tax, &at
		return mustJSON(map[string]int{"granted": 1, "courses": enrol(o)}), 0, nil
	}
	r.h.db[sqlHoldOrder] = func(a []any) (string, int64, error) {
		o := r.orders[argInt(a, 0)]
		if o == nil || o.Status != "open" || (o.SessionID != "" && o.SessionID != argStr(a, 2)) {
			return "[]", 0, nil
		}
		o.Status, o.MemberID, o.SessionID = "held", argInt(a, 1), argStr(a, 2)
		return mustJSON([]int64{o.ID}), 0, nil
	}
	r.h.db[sqlExpireOrder] = func(a []any) (string, int64, error) {
		o := r.orders[argInt(a, 0)]
		if o == nil || o.Status != "open" || (o.SessionID != "" && o.SessionID != argStr(a, 1)) {
			return "", 0, nil
		}
		o.Status = "expired"
		return "", 1, nil
	}
	r.h.db[sqlAttachHeld] = func(a []any) (string, int64, error) {
		r.attaches++
		var ids []int64
		for _, o := range r.orders {
			if o.MemberID == argInt(a, 0) && o.Status == "held" {
				o.Status = "paid"
				enrol(o)
				ids = append(ids, o.ID)
			}
		}
		return mustJSON(ids), 0, nil
	}
	r.h.db[sqlInsertStudent] = func(a []any) (string, int64, error) {
		if r.m.byEmail(argStr(a, 0)) != nil {
			return "[]", 0, nil
		}
		r.m.nextID++
		t := argTime(a, 1)
		row := &memberRow{ID: r.m.nextID, Email: argStr(a, 0), Name: argStr(a, 3), Status: "active", Source: "enrol", AddedBy: "form", Created: t, LastActive: t, Confirmed: &t, CheckoutRef: argStr(a, 2)}
		r.m.members = append(r.m.members, row)
		r.students = append(r.students, row.Email)
		return memberCell(row), 1, nil
	}
	r.h.db[sqlJoinDefaultListsFor] = func(a []any) (string, int64, error) {
		r.joins = append(r.joins, argInt(a, 0))
		r.m.joinDefaultLists(argInt(a, 0))
		return "", 1, nil
	}
	return r
}

// order adds an open order 1 of two courses (4, 5) for ana@example.com.
func (r *orderRig) order(mod func(*orderView)) *orderView {
	o := &orderView{ID: 1, OfferID: 1, Email: "ana@example.com", Name: "Ana", Courses: []int64{4}, Amount: 8900, Currency: "EUR", Status: "open", Title: "Basics"}
	if mod != nil {
		mod(o)
	}
	r.orders[o.ID] = o
	return o
}

func (r *orderRig) member(id int64, email, status string) *memberRow {
	row := &memberRow{ID: id, Email: email, Status: status, Created: t0, LastActive: t0}
	r.m.members = append(r.m.members, row)
	if id > r.m.nextID {
		r.m.nextID = id
	}
	return row
}

func (r *orderRig) events(kind string) int {
	n := 0
	for _, e := range r.m.events {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

func (r *orderRig) post(t *testing.T, body string) (int, string) {
	t.Helper()
	return postHook(t, signedHook(body))
}

func TestCourseWebhookGrantsSignedInOrder(t *testing.T) {
	r := newOrderRig(t)
	r.member(1, "ana@example.com", "active")
	r.order(func(o *orderView) { o.MemberID = 1; o.Courses = []int64{4, 5} })
	status, out := r.post(t, courseEventBody(t, "checkout_completed"))
	if status != 200 || out != `{"status":"ok"}` {
		t.Fatalf("%d %s", status, out)
	}
	o := r.orders[1]
	if o.Status != "paid" || o.SessionID != "cs_test_c1" || o.PaymentIntentID != "pi_c1" || *o.AmountTotal != 8900 || *o.Tax != 0 || !o.PaidAt.Equal(t0) {
		t.Errorf("order %+v", o)
	}
	if r.enrolled[[2]int64{1, 4}] != "order" || r.enrolled[[2]int64{1, 5}] != "order" {
		t.Errorf("enrolments %v", r.enrolled)
	}
	if r.events("enrol") != 1 || len(r.h.mails) != 1 || !r.seen["evt_c1"] {
		t.Fatalf("events %v mails %d seen %v", r.m.events, len(r.h.mails), r.seen)
	}
	if r.m.events[0].Ref != "order:1" {
		t.Errorf("event ref %q", r.m.events[0].Ref)
	}
	mail := r.h.mails[0]
	text := mail["text"].(string)
	if mail["subject"] != "Receipt: Basics" || !strings.Contains(text, "Paid: EUR 89.00") || !strings.Contains(text, "You can withdraw until "+t0.AddDate(0, 0, 14).Format(courseDateLayout)) {
		t.Errorf("receipt %v", mail)
	}
	if len(r.applied.subs) != 0 || len(r.applied.checks) != 0 {
		t.Error("the subscription path ran")
	}
	assertNoSecrets(t, r.h.logs, testStripeKey, testStripeSecret)
}

func TestCourseWebhookReplayAndSecondEvent(t *testing.T) {
	r := newOrderRig(t)
	r.member(1, "ana@example.com", "active")
	r.order(func(o *orderView) { o.MemberID = 1 })
	body := courseEventBody(t, "checkout_completed")
	r.post(t, body)
	calls := len(r.h.dbCalls())
	if status, out := r.post(t, body); status != 200 || out != `{"status":"duplicate"}` || len(r.h.dbCalls()) != calls+1 {
		t.Fatalf("replay: %d %s, %d new calls", status, out, len(r.h.dbCalls())-calls)
	}
	// The same session under another event id grants once.
	status, out := r.post(t, strings.Replace(body, "evt_c1", "evt_c9", 1))
	if status != 200 || out != `{"status":"ok"}` || r.events("enrol") != 1 || len(r.h.mails) != 1 {
		t.Errorf("second event: %d %s events %d mails %d", status, out, r.events("enrol"), len(r.h.mails))
	}
}

func TestCourseWebhookNewAddressBecomesStudent(t *testing.T) {
	r := newOrderRig(t)
	r.order(func(o *orderView) { o.Newsletter = false })
	status, _ := r.post(t, courseEventBody(t, "checkout_completed"))
	if status != 200 || len(r.students) != 1 {
		t.Fatalf("%d students %v", status, r.students)
	}
	m := r.m.byEmail("ana@example.com")
	if m == nil || m.Status != "active" || m.Source != "enrol" || m.Name != "Ana" || m.CheckoutRef != hashHex("cs_test_c1") {
		t.Fatalf("member %+v", m)
	}
	if len(r.m.memberSegs) != 0 || len(r.m.consents) != 0 {
		t.Errorf("lists %v consents %v without the newsletter", r.m.memberSegs, r.m.consents)
	}
	if r.enrolled[[2]int64{m.ID, 4}] != "order" || r.orders[1].Status != "paid" || r.orders[1].MemberID != m.ID || len(r.h.mails) != 1 {
		t.Errorf("enrolments %v order %+v", r.enrolled, r.orders[1])
	}
	if r.events("signup") != 1 || r.events("enrol") != 1 {
		t.Errorf("events %v", r.m.events)
	}
}

func TestCourseWebhookNewsletterTick(t *testing.T) {
	r := newOrderRig(t)
	r.order(func(o *orderView) { o.Newsletter = true })
	r.post(t, courseEventBody(t, "checkout_completed"))
	if r.m.byEmail("ana@example.com") == nil {
		t.Fatal("no student")
	}
	if len(r.m.memberSegs) != 0 || len(r.joins) != 0 || len(r.m.consents) != 1 || r.m.consents[0].How != "enrol" || r.m.consents[0].Confirmed {
		t.Errorf("lists %v consents %v", r.m.memberSegs, r.m.consents)
	}
}

func TestCourseWebhookExistingAddressIsHeld(t *testing.T) {
	r := newOrderRig(t)
	r.member(1, "ana@example.com", "active")
	r.order(nil)
	status, out := r.post(t, courseEventBody(t, "checkout_completed"))
	if status != 200 || out != `{"status":"ok"}` {
		t.Fatalf("%d %s", status, out)
	}
	o := r.orders[1]
	if o.Status != "held" || o.MemberID != 1 || len(r.enrolled) != 0 {
		t.Fatalf("order %+v enrolments %v", o, r.enrolled)
	}
	if r.h.kv[courseHeldKey] != "1" {
		t.Errorf("kv %v", r.h.kv)
	}
	if len(r.h.mails) != 1 || len(r.m.tokens) != 1 || r.m.tokens[0].Purpose != "signin" || r.m.tokens[0].From != "/account" {
		t.Fatalf("mails %d tokens %+v", len(r.h.mails), r.m.tokens)
	}
	text := r.h.mails[0]["text"].(string)
	if !strings.Contains(text, "Open this link to add Basics to your account:") || !strings.Contains(text, "https://site.example.com/p/members/verify?t=") {
		t.Errorf("held receipt %q", text)
	}
	if r.events("enrol") != 0 || r.m.members[0].Name != "" || len(r.m.sessions) != 0 || len(r.m.memberSegs) != 0 {
		t.Errorf("the existing member changed")
	}
	// A second event for the same session mails nothing more.
	r.post(t, strings.Replace(courseEventBody(t, "checkout_completed"), "evt_c1", "evt_c9", 1))
	if len(r.h.mails) != 1 {
		t.Errorf("%d mails after a second event", len(r.h.mails))
	}
}

func TestCourseWebhookPendingMemberGetsConfirmLink(t *testing.T) {
	r := newOrderRig(t)
	r.member(1, "ana@example.com", "pending")
	r.order(nil)
	r.post(t, courseEventBody(t, "checkout_completed"))
	if len(r.m.tokens) != 1 || r.m.tokens[0].Purpose != "confirm" || r.orders[1].Status != "held" {
		t.Errorf("tokens %+v order %+v", r.m.tokens, r.orders[1])
	}
}

func TestAttachCourseOrders(t *testing.T) {
	r := newOrderRig(t)
	r.member(1, "ana@example.com", "active")
	r.order(func(o *orderView) { o.Status = "held"; o.MemberID = 1; o.Courses = []int64{4, 5} })
	calls := len(r.h.dbCalls())
	attachCourseOrders(1)
	if len(r.h.dbCalls()) != calls || r.attaches != 0 {
		t.Fatal("a db call without the held flag")
	}
	r.h.kv[courseHeldKey] = "1"
	attachCourseOrders(1)
	if r.attaches != 1 || r.orders[1].Status != "paid" || r.enrolled[[2]int64{1, 4}] != "order" || r.enrolled[[2]int64{1, 5}] != "order" || r.events("enrol") != 1 {
		t.Errorf("attach: %+v %v %v", r.orders[1], r.enrolled, r.m.events)
	}
	attachCourseOrders(1)
	if r.events("enrol") != 1 {
		t.Error("a second sign-in granted again")
	}
	attachCourseOrders(2)
	r.h.hostErr[sdk.FnKVGet] = &sdk.HostError{Code: sdk.ErrUnavailable}
	attachCourseOrders(1)
}

func TestCourseWebhookEnrolmentKinds(t *testing.T) {
	r := newOrderRig(t)
	r.member(1, "ana@example.com", "active")
	r.enrolled[[2]int64{1, 4}] = "comp"
	r.enrolled[[2]int64{1, 5}] = "revoked"
	r.order(func(o *orderView) { o.MemberID = 1; o.Courses = []int64{4, 5} })
	r.post(t, courseEventBody(t, "checkout_completed"))
	if r.enrolled[[2]int64{1, 4}] != "comp" || r.enrolled[[2]int64{1, 5}] != "order" {
		t.Errorf("enrolments %v", r.enrolled)
	}
}

func TestCourseWebhookRefundedOrderNeverGrants(t *testing.T) {
	r := newOrderRig(t)
	r.member(1, "ana@example.com", "active")
	r.order(func(o *orderView) { o.MemberID = 1; o.Status = "refunded"; o.SessionID = "cs_test_c1" })
	status, _ := r.post(t, courseEventBody(t, "checkout_completed"))
	if status != 200 || len(r.enrolled) != 0 || r.orders[1].Status != "refunded" || len(r.h.mails) != 0 || r.events("enrol") != 0 {
		t.Errorf("%d %v %+v", status, r.enrolled, r.orders[1])
	}
}

func TestCourseWebhookAmountMustMatchOrder(t *testing.T) {
	body := courseEventBody(t, "checkout_completed")
	for name, c := range map[string]struct {
		from, to string
		ok       bool
	}{
		"same":           {"", "", true},
		"tax on top":     {`"amount_total":8900,"total_details":{"amount_tax":0}`, `"amount_total":10591,"total_details":{"amount_tax":1691}`, true},
		"promo discount": {`"amount_total":8900`, `"amount_total":4450`, true},
		"dearer price":   {`"amount_total":8900`, `"amount_total":9900`, false},
		"other currency": {`"currency":"eur"`, `"currency":"usd"`, false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newOrderRig(t)
			r.member(1, "ana@example.com", "active")
			r.order(func(o *orderView) { o.MemberID = 1 })
			b := body
			if c.from != "" {
				b = strings.Replace(b, c.from, c.to, 1)
			}
			status, _ := r.post(t, b)
			granted := r.orders[1].Status == "paid" && r.enrolled[[2]int64{1, 4}] == "order"
			if status != 200 || granted != c.ok {
				t.Errorf("status %d granted %v want %v order %+v", status, granted, c.ok, r.orders[1])
			}
		})
	}
}

func TestCourseWebhookIgnored(t *testing.T) {
	// A payment session that is not a course order: the subscription path
	// ignores it and no course SQL runs.
	r := newOrderRig(t)
	body := strings.Replace(courseEventBody(t, "checkout_completed"), `"metadata":{"hm_course_order":"1","hm_course_offer":"1"}`, `"metadata":{}`, 1)
	status, out := r.post(t, body)
	if status != 200 || out != `{"status":"ignored"}` {
		t.Errorf("no order id: %d %s", status, out)
	}
	for _, c := range r.h.dbCalls() {
		if c.sql != sqlEventSeen {
			t.Errorf("course SQL for a session without an order: %.60s", c.sql)
		}
	}
	// Another session id than the order holds: ignored and not recorded.
	r.member(1, "ana@example.com", "active")
	r.order(func(o *orderView) { o.MemberID = 1; o.SessionID = "cs_test_other" })
	status, out = r.post(t, courseEventBody(t, "checkout_completed"))
	if status != 200 || out != `{"status":"ignored"}` || r.seen["evt_c1"] || len(r.enrolled) != 0 {
		t.Errorf("session mismatch: %d %s", status, out)
	}
	// Not paid yet: ignored, not recorded, a later event may complete it.
	status, out = r.post(t, strings.Replace(courseEventBody(t, "checkout_completed"), `"payment_status":"paid"`, `"payment_status":"unpaid"`, 1))
	if status != 200 || out != `{"status":"ignored"}` || r.seen["evt_c1"] {
		t.Errorf("unpaid: %d %s", status, out)
	}
	// An order that does not exist.
	r2 := newOrderRig(t)
	if status, out = r2.post(t, courseEventBody(t, "checkout_completed")); status != 200 || out != `{"status":"ignored"}` || r2.seen["evt_c1"] {
		t.Errorf("unknown order: %d %s", status, out)
	}
}

func TestCourseWebhookExpired(t *testing.T) {
	r := newOrderRig(t)
	r.order(nil)
	status, out := r.post(t, courseEventBody(t, "checkout_expired"))
	if status != 200 || out != `{"status":"ok"}` || r.orders[1].Status != "expired" || !r.seen["evt_c2"] {
		t.Fatalf("%d %s %+v", status, out, r.orders[1])
	}
	if len(r.h.mails) != 0 || len(r.enrolled) != 0 {
		t.Error("an expired session granted or mailed")
	}
	// A paid order is not expired by a late event.
	r2 := newOrderRig(t)
	r2.order(func(o *orderView) { o.Status = "paid"; o.SessionID = "cs_test_c1" })
	r2.post(t, courseEventBody(t, "checkout_expired"))
	if r2.orders[1].Status != "paid" {
		t.Errorf("status %s", r2.orders[1].Status)
	}
}

func TestCourseWebhookTrouble(t *testing.T) {
	r := newOrderRig(t)
	r.member(1, "ana@example.com", "active")
	r.order(func(o *orderView) { o.MemberID = 1 })
	r.h.db[sqlGrantOrder] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "boom ana@example.com"}
	}
	status, out := r.post(t, courseEventBody(t, "checkout_completed"))
	if status != 503 || r.seen["evt_c1"] || strings.Contains(out, "boom") {
		t.Errorf("%d %s", status, out)
	}
	assertNoSecrets(t, r.h.logs)
	for _, l := range r.h.logs {
		if strings.Contains(l, "@") {
			t.Errorf("log %q", l)
		}
	}
}

func TestCourseWebhookBadSignatureStill400(t *testing.T) {
	r := newOrderRig(t)
	r.order(nil)
	req := hookRequest(courseEventBody(t, "checkout_completed"), "t=1,v1=00")
	if status, _ := postHook(t, req); status != 400 || len(r.h.dbCalls()) != 0 {
		t.Errorf("%d", status)
	}
}

func TestCourseOrderOfIsPure(t *testing.T) {
	h := newFakeHost(t)
	var ev stripeEvent
	if err := json.Unmarshal([]byte(courseEventBody(t, "checkout_completed")), &ev); err != nil {
		t.Fatal(err)
	}
	cs, id, ok := courseOrderOf(ev.Data.Object)
	if !ok || id != 1 || cs.ID != "cs_test_c1" || cs.PaymentIntent != "pi_c1" || cs.AmountTotal != 8900 || cs.Metadata.Offer != "1" {
		t.Fatalf("%+v %d %v", cs, id, ok)
	}
	for name, raw := range map[string]string{
		"subscription": `{"id":"cs_test_a1","mode":"subscription","metadata":{"hm_course_order":"1"}}`,
		"no order":     `{"id":"cs_test_a1","mode":"payment","metadata":{}}`,
		"bad order":    `{"id":"cs_test_a1","mode":"payment","metadata":{"hm_course_order":"x"}}`,
		"zero order":   `{"id":"cs_test_a1","mode":"payment","metadata":{"hm_course_order":"0"}}`,
		"not json":     `[`,
	} {
		if _, _, ok := courseOrderOf(json.RawMessage(raw)); ok {
			t.Errorf("%s accepted", name)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("host calls: %v", h.calls)
	}
}

func TestCourseOrderSQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlGrantOrder, sqlHoldOrder, sqlExpireOrder, sqlOrderByID, sqlAttachHeld} {
		assertGuardWords(t, q)
	}
}

func TestCourseReceiptUntilDate(t *testing.T) {
	r := newOrderRig(t)
	useClock(t, time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC))
	r.member(1, "ana@example.com", "active")
	r.order(func(o *orderView) { o.MemberID = 1 })
	r.post(t, courseEventBody(t, "checkout_completed"))
	if text := r.h.mails[0]["text"].(string); !strings.Contains(text, "You can withdraw until 15 May 2026 from your account: https://site.example.com/account") {
		t.Errorf("receipt %q", text)
	}
	// Waiver ticked: the receipt says so and no withdrawal line shows.
	r2 := newOrderRig(t)
	r2.member(1, "ana@example.com", "active")
	r2.order(func(o *orderView) { w := t0; o.MemberID = 1; o.WaiverAt = &w })
	r2.post(t, courseEventBody(t, "checkout_completed"))
	if text := r2.h.mails[0]["text"].(string); !strings.Contains(text, "lose the 14-day right to withdraw") || strings.Contains(text, "You can withdraw until") {
		t.Errorf("waiver receipt %q", text)
	}
}

func TestCourseWebhookNewAddressEmptyName(t *testing.T) {
	r := newOrderRig(t)
	r.order(func(o *orderView) { o.Name = ""; o.Newsletter = false })
	status, _ := r.post(t, courseEventBody(t, "checkout_completed"))
	if status != 200 {
		t.Fatalf("status %d", status)
	}
	m := r.m.byEmail("ana@example.com")
	if m == nil || m.Name != "" || r.orders[1].Status != "paid" {
		t.Fatalf("member %+v order %+v", m, r.orders[1])
	}
}

func TestCourseWebhookFailedNewStudentSettlesOnRetry(t *testing.T) {
	r := newOrderRig(t)
	r.order(func(o *orderView) { o.Name = ""; o.Newsletter = false })
	inner := r.h.db[sqlInsertStudent]
	fail := true
	r.h.db[sqlInsertStudent] = func(a []any) (string, int64, error) {
		if fail {
			return "", 0, &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "null value"}
		}
		return inner(a)
	}
	body := courseEventBody(t, "checkout_completed")
	if status, _ := r.post(t, body); status != 503 || r.seen["evt_c1"] || r.orders[1].Status != "open" {
		t.Fatalf("first delivery: %d seen %v order %+v", status, r.seen, r.orders[1])
	}
	fail = false
	if status, _ := r.post(t, body); status != 200 || r.orders[1].Status != "paid" || r.m.byEmail("ana@example.com") == nil {
		t.Fatalf("retry: %d order %+v", status, r.orders[1])
	}
	assertNoSecrets(t, r.h.logs)
}
