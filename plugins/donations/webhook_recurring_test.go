package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// The event builders. Every object carries the gift id like our checkout puts
// it, so any order of arrival can create the subscription row.

func evBody(id, typ string, created int64, obj string) string {
	return `{"id":"` + id + `","type":"` + typ + `","created":` + strconv.FormatInt(created, 10) + `,"data":{"object":` + obj + `}}`
}

func num(n int64) string { return strconv.FormatInt(n, 10) }

func evSession(id string, created int64) string {
	return evBody(id, "checkout.session.completed", created,
		`{"id":"cs_test_1","mode":"subscription","payment_status":"paid","subscription":"sub_1","customer":"cus_1","metadata":{"gift_id":"7","gift_tag":"bb69414481e85f017b2427e3362fda0a"}}`)
}

// evInvoice is an invoice event; newShape picks the API 2025 layout, else the older one.
func evInvoice(id, typ, inv, reason string, created, amount int64, newShape bool) string {
	obj := `{"id":"` + inv + `","customer":"cus_1","billing_reason":"` + reason + `","currency":"gbp","amount_paid":` + num(amount) +
		`,"status_transitions":{"paid_at":` + num(created) + `},"lines":{"data":[{"period":{"end":` + num(created+2592000) + `}}]},`
	if newShape {
		obj += `"parent":{"subscription_details":{"subscription":"sub_1","metadata":{"gift_id":"7","gift_tag":"bb69414481e85f017b2427e3362fda0a"}}}}`
	} else {
		obj += `"subscription":"sub_1","payment_intent":"pi_` + inv + `","subscription_details":{"metadata":{"gift_id":"7","gift_tag":"bb69414481e85f017b2427e3362fda0a"}}}`
	}
	return evBody(id, typ, created, obj)
}

func evInvoicePaid(id, inv, reason string, created, amount int64, newShape bool) string {
	return evInvoice(id, "invoice.paid", inv, reason, created, amount, newShape)
}

func evInvoiceFailed(id, inv string, created int64) string {
	return evInvoice(id, "invoice.payment_failed", inv, "subscription_cycle", created, 1000, false)
}

func evSubUpdated(id, status string, created int64) string {
	return evBody(id, "customer.subscription.updated", created,
		`{"id":"sub_1","status":"`+status+`","customer":"cus_1","start_date":100,"cancel_at_period_end":false,"metadata":{"gift_id":"7","gift_tag":"bb69414481e85f017b2427e3362fda0a"}}`)
}

func evSubDeleted(id string, created, canceledAt int64) string {
	return evBody(id, "customer.subscription.deleted", created,
		`{"id":"sub_1","status":"canceled","customer":"cus_1","start_date":100,"canceled_at":`+num(canceledAt)+`,"metadata":{"gift_id":"7","gift_tag":"bb69414481e85f017b2427e3362fda0a"}}`)
}

func (w *subWorld) deliver(t *testing.T, body string) (int, string) {
	t.Helper()
	return hook(t, body)
}

func TestRecurringOneInstalmentPerInvoice(t *testing.T) {
	w := newSubWorld(t)
	events := []string{
		evSession("evt_s", 100),
		evInvoicePaid("evt_i1", "in_1", "subscription_create", 101, 1000, true),
		evInvoicePaid("evt_i2", "in_2", "subscription_cycle", 200, 1000, false),
	}
	for round := 0; round < 2; round++ { // the second round replays every event
		for _, b := range events {
			if status, out := w.deliver(t, b); status != http.StatusOK {
				t.Fatalf("%d %s", status, out)
			}
			if round == 0 && b == events[0] && len(w.mails) != 0 {
				t.Fatal("the session sent a mail")
			}
		}
	}
	e := w.state()
	if e.Subs != 1 || e.Paid != 2 || e.Instalments != "[in_1 in_2]" || e.Receipts != 2 {
		t.Fatalf("state %+v", e)
	}
	if w.gifts[7].invoice != "in_1" || w.gifts[7].status != "paid" || w.gifts[7].subID == 0 {
		t.Errorf("origin gift %+v", w.gifts[7])
	}
	if w.customer[3] != "cus_1" {
		t.Errorf("donor customer %q", w.customer[3])
	}
	if len(w.stmts0(markPaidSQL)) != 0 {
		t.Error("markPaidSQL ran for a subscription")
	}
}

func (w *subWorld) stmts0(sql string) []call {
	var r []call
	for _, c := range w.calls {
		if c.sql == sql {
			r = append(r, c)
		}
	}
	return r
}

// permute calls f with every permutation of 0..n-1 (Heap's algorithm).
func permute(n int, f func(idx []int)) {
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	var gen func(k int)
	gen = func(k int) {
		if k == 1 {
			f(idx)
			return
		}
		gen(k - 1)
		for i := 0; i < k-1; i++ {
			if k%2 == 0 {
				idx[i], idx[k-1] = idx[k-1], idx[i]
			} else {
				idx[0], idx[k-1] = idx[k-1], idx[0]
			}
			gen(k - 1)
		}
	}
	gen(n)
}

// runOrders delivers the events in every order, each followed by a replay of
// the whole list, and checks the end state against want.
func runOrders(t *testing.T, events []string, want endState) int {
	t.Helper()
	runs := 0
	permute(len(events), func(idx []int) {
		runs++
		w := newSubWorld(t)
		for round := 0; round < 2; round++ {
			for _, i := range idx {
				if status, out := w.deliver(t, events[i]); status != http.StatusOK {
					t.Fatalf("order %v: %d %s", idx, status, out)
				}
			}
		}
		if got := w.state(); got != want {
			t.Fatalf("order %v: state %+v, want %+v", idx, got, want)
		}
	})
	return runs
}

func TestRecurringPermutations(t *testing.T) {
	session := evSession("evt_s", 100)
	in1 := evInvoicePaid("evt_i1", "in_1", "subscription_create", 101, 1000, true)
	in2 := evInvoicePaid("evt_i2", "in_2", "subscription_cycle", 200, 1000, false)
	failed3 := evInvoiceFailed("evt_f3", "in_3", 300)
	pastDue := evSubUpdated("evt_u1", "past_due", 301)
	deleted := evSubDeleted("evt_d", 400, 400)

	cancelled := endState{Subs: 1, Status: "cancelled", CancelledAt: 400, Customer: "cus_1", Instalments: "[in_1 in_2]", Paid: 2, Receipts: 2}
	if n := runOrders(t, []string{session, in1, in2, failed3, pastDue, deleted}, cancelled); n != 720 {
		t.Fatalf("%d orders", n)
	}

	retry := evInvoicePaid("evt_i3", "in_3", "subscription_cycle", 350, 1000, true)
	active := endState{Subs: 1, Status: "active", Customer: "cus_1", Instalments: "[in_1 in_2 in_3]", Paid: 3, Receipts: 3}
	runOrders(t, []string{session, in1, in2, failed3, pastDue, retry}, active)

	// A late "active" never revives a cancelled subscription (ISC-5).
	late := evSubUpdated("evt_u2", "active", 500)
	runOrders(t, []string{session, in1, in2, failed3, deleted, late}, cancelled)
}

func TestRecurringPendingClaimReruns(t *testing.T) {
	w := newSubWorld(t)
	w.deliver(t, evSession("evt_s", 100))
	in1 := evInvoicePaid("evt_i1", "in_1", "subscription_create", 101, 1000, true)
	w.deliver(t, in1)
	w.events["evt_i1"] = "pending" // the claim survived, the finish did not
	if status, out := w.deliver(t, in1); status != http.StatusOK || out != `{"status":"noop"}` {
		t.Fatalf("%d %s", status, out)
	}
	if e := w.state(); e.Paid != 1 || e.Receipts != 1 || e.Instalments != "[in_1]" {
		t.Fatalf("state %+v", e)
	}
}

func TestRecurringFailedIsPastDue(t *testing.T) {
	w := newSubWorld(t)
	if status, out := w.deliver(t, evInvoiceFailed("evt_f", "in_9", 300)); status != http.StatusOK || out != `{"status":"past_due"}` {
		t.Fatalf("%d %s", status, out)
	}
	s := w.subs["sub_1"]
	if s == nil || s.Status != "past_due" || s.FailedAt != 300 {
		t.Fatalf("sub %+v", s)
	}
	if len(w.mails) != 0 {
		t.Error("a failed payment sent mail")
	}
}

func TestRecurringUnknownSubscriptionIgnored(t *testing.T) {
	w := newSubWorld(t)
	body := evBody("evt_x", "invoice.paid", 100,
		`{"id":"in_5","customer":"cus_9","billing_reason":"subscription_cycle","currency":"gbp","amount_paid":500,"subscription":"sub_other"}`)
	if status, out := w.deliver(t, body); status != http.StatusOK || out != `{"status":"ignored"}` {
		t.Fatalf("%d %s", status, out)
	}
	if len(w.subs) != 0 || w.state().Paid != 0 || len(w.mails) != 0 {
		t.Errorf("rows written: %+v", w.state())
	}
}

func TestRecurringCASConflictRetries(t *testing.T) {
	w := newSubWorld(t)
	bumped := false
	w.beforeCAS = func(s *fSub) {
		if !bumped {
			bumped = true
			s.Rev++ // another delivery wrote between our read and write
		}
	}
	if status, out := w.deliver(t, evSession("evt_s", 100)); status != http.StatusOK {
		t.Fatalf("%d %s", status, out)
	}
	if s := w.subs["sub_1"]; s.Status != "active" || s.Rev != 2 {
		t.Errorf("sub %+v", s.subRow)
	}

	w = newSubWorld(t)
	w.beforeCAS = func(s *fSub) { s.Rev++ }
	status, out := w.deliver(t, evSession("evt_s", 100))
	if status != http.StatusServiceUnavailable || strings.Contains(out, "conflict") {
		t.Errorf("always-conflict: %d %s", status, out)
	}
}

// API versions without invoice.payment_intent: the payment intent is looked up,
// so a later charge.refunded finds the instalment.
func TestRecurringInstalmentLooksUpPaymentIntent(t *testing.T) {
	w := newSubWorld(t)
	f := w.stripe
	f.answers["GET "+stripeAPI+"/v1/invoice_payments?invoice=in_1&status=paid"] = [2]string{"200",
		`{"data":[{"payment":{"type":"payment_intent","payment_intent":"pi_looked1"}}]}`}
	for _, b := range []string{evSession("evt_s", 100), evInvoicePaid("evt_i1", "in_1", "subscription_create", 101, 1000, true)} {
		if status, out := w.deliver(t, b); status != http.StatusOK {
			t.Fatalf("%d %s", status, out)
		}
	}
	fill := w.stmts0(fillFirstInstalmentSQL)
	if len(fill) != 1 || fill[0].args[2] != "pi_looked1" {
		t.Fatalf("fill calls %+v", fill)
	}
}

func TestRecurringInstalmentLookupDownRetries(t *testing.T) {
	w := newSubWorld(t)
	f := w.stripe
	f.answers["GET "+stripeAPI+"/v1/invoice_payments?invoice=in_1&status=paid"] = [2]string{"503", `{}`}
	if status, _ := w.deliver(t, evInvoicePaid("evt_i1", "in_1", "subscription_create", 101, 1000, true)); status != http.StatusServiceUnavailable {
		t.Fatalf("status %d", status)
	}
}

// A subscription's async_payment_* events never take the one-off path.
func TestRecurringAsyncSessionEventsIgnored(t *testing.T) {
	w := newSubWorld(t)
	for _, typ := range []string{"checkout.session.async_payment_succeeded", "checkout.session.async_payment_failed"} {
		body := evBody("evt_"+typ[len(typ)-6:], typ, 100,
			`{"id":"cs_test_1","mode":"subscription","payment_status":"paid","payment_intent":null,"subscription":"sub_1","customer":"cus_1","metadata":{"gift_id":"7","gift_tag":"bb69414481e85f017b2427e3362fda0a"}}`)
		if status, out := w.deliver(t, body); status != http.StatusOK || !strings.Contains(out, "ignored") {
			t.Fatalf("%s: %d %s", typ, status, out)
		}
	}
	if len(w.stmts0(markPaidSQL)) != 0 || len(w.stmts0(markFailedSQL)) != 0 {
		t.Error("the one-off path ran for a subscription")
	}
	if w.gifts[7].status != "pending" {
		t.Errorf("origin gift %q", w.gifts[7].status)
	}
}

// Another site on the same Stripe account sends us its events: a gift id
// without this site's tag must not create or link a subscription.
func TestRecurringForeignGiftIgnored(t *testing.T) {
	w := newSubWorld(t)
	for _, tag := range []string{"", "00000000000000000000000000000000"} {
		body := strings.ReplaceAll(evSession("evt_f"+tag[:min(len(tag), 1)], 100), `,"gift_tag":"`+giftTag(testStripeSecret, 7)+`"`, `,"gift_tag":"`+tag+`"`)
		if status, out := w.deliver(t, body); status != http.StatusOK || !strings.Contains(out, "ignored") {
			t.Fatalf("tag %q: %d %s", tag, status, out)
		}
	}
	if e := w.state(); e.Subs != 0 {
		t.Errorf("state %+v", e)
	}
}

func TestRecurringCancelEndsGiftAid(t *testing.T) {
	w := newSubWorld(t)
	for _, b := range []string{evSession("evt_s", 100), evInvoicePaid("evt_i1", "in_1", "subscription_create", 101, 1000, true)} {
		w.deliver(t, b)
	}
	if n := len(w.stmts0(giftAidEndCancelledSQL)); n != 0 {
		t.Fatalf("ended a declaration before the cancel: %d calls", n)
	}
	if status, out := w.deliver(t, evSubDeleted("evt_d", 400, 400)); status != http.StatusOK || out != `{"status":"cancelled"}` {
		t.Fatalf("%d %s", status, out)
	}
	calls := w.stmts0(giftAidEndCancelledSQL)
	if len(calls) != 1 || len(calls[0].args) != 0 {
		t.Fatalf("%d calls to end the declaration", len(calls))
	}
	assertGuardWords(t, calls[0].sql)
}

func TestRecurringCancelGiftAidFailureIsLoggedOnly(t *testing.T) {
	w := newSubWorld(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if a, ok := args.(map[string]any); ok && a["sql"] == giftAidEndCancelledSQL {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "donor@example.org"}
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	w.deliver(t, evSession("evt_s", 100))
	status, out := w.deliver(t, evSubDeleted("evt_d", 400, 400))
	if status != http.StatusOK || out != `{"status":"cancelled"}` {
		t.Fatalf("%d %s", status, out)
	}
	n := 0
	for _, l := range w.logs {
		if strings.Contains(l, "giftaid end unavailable") {
			n++
		}
		if strings.Contains(l, "example.org") {
			t.Errorf("log leaks the error text: %q", l)
		}
	}
	if n != 1 {
		t.Errorf("logs = %v", w.logs)
	}
}
