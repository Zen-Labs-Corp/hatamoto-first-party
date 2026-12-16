package main

import (
	"encoding/json"
	"testing"
)

func yes() *bool { return new(true) }

func TestMergeSub(t *testing.T) {
	base := subState{Status: "active", StatusAt: 100, Customer: "cus_1", PeriodEnd: 500, StartedAt: 90}
	cases := []struct {
		name string
		cur  subState
		p    subPatch
		want subState
	}{
		{"newer claim wins", base, subPatch{Status: "past_due", At: 101, Failed: true},
			subState{Status: "past_due", StatusAt: 101, Customer: "cus_1", PeriodEnd: 500, StartedAt: 90, FailedAt: 101}},
		{"older claim ignored", base, subPatch{Status: "past_due", At: 99}, base},
		{"equal time, higher rank wins", base, subPatch{Status: "past_due", At: 100},
			subState{Status: "past_due", StatusAt: 100, Customer: "cus_1", PeriodEnd: 500, StartedAt: 90}},
		{"equal time, lower rank loses", subState{Status: "past_due", StatusAt: 100}, subPatch{Status: "active", At: 100},
			subState{Status: "past_due", StatusAt: 100}},
		{"cancelled stays cancelled", subState{Status: "cancelled", StatusAt: 100}, subPatch{Status: "active", At: 900},
			subState{Status: "cancelled", StatusAt: 100}},
		{"older cancel beats newer active", base, subPatch{Status: "cancelled", At: 50, CancelledAt: 50},
			subState{Status: "cancelled", StatusAt: 50, Customer: "cus_1", PeriodEnd: 500, StartedAt: 90, CancelledAt: 50}},
		{"cancel keeps the earliest time", subState{Status: "cancelled", StatusAt: 80, CancelledAt: 80}, subPatch{Status: "cancelled", At: 70, CancelledAt: 70},
			subState{Status: "cancelled", StatusAt: 70, CancelledAt: 70}},
		{"cancel clears the end flag", subState{Status: "active", StatusAt: 1, CancelAtEnd: true}, subPatch{Status: "cancelled", At: 5},
			subState{Status: "cancelled", StatusAt: 5}},
		{"period end never shrinks", base, subPatch{PeriodEnd: 400}, base},
		{"period end grows", base, subPatch{PeriodEnd: 600}, subState{Status: "active", StatusAt: 100, Customer: "cus_1", PeriodEnd: 600, StartedAt: 90}},
		{"started keeps the earliest", base, subPatch{StartedAt: 95}, base},
		{"started fills the gap", subState{}, subPatch{StartedAt: 95}, subState{StartedAt: 95}},
		{"customer set once", base, subPatch{Customer: "cus_2"}, base},
		{"customer filled", subState{}, subPatch{Customer: "cus_2"}, subState{Customer: "cus_2"}},
		{"failed time only grows", subState{FailedAt: 300}, subPatch{Failed: true, At: 200}, subState{FailedAt: 300}},
		{"cancel at period end follows the winner", base, subPatch{Status: "active", At: 110, CancelAtEnd: yes()},
			subState{Status: "active", StatusAt: 110, Customer: "cus_1", PeriodEnd: 500, StartedAt: 90, CancelAtEnd: true}},
		{"stale update leaves the end flag", subState{Status: "active", StatusAt: 100}, subPatch{Status: "active", At: 50, CancelAtEnd: yes()},
			subState{Status: "active", StatusAt: 100}},
		{"no claim, no status change", base, subPatch{At: 999}, base},
	}
	for _, c := range cases {
		if got := mergeSub(c.cur, c.p); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestMergeSubOrderIndependent(t *testing.T) {
	patches := []subPatch{
		{Status: "active", At: 10, StartedAt: 10, Customer: "cus_1", PeriodEnd: 100},
		{Status: "active", At: 20, PeriodEnd: 200},
		{Status: "past_due", At: 30, Failed: true},
		{Status: "active", At: 40, PeriodEnd: 300},
		{Status: "cancelled", At: 35, CancelledAt: 35},
		{Status: "cancelled", At: 50, CancelledAt: 33},
	}
	var want subState
	n := 0
	var walk func(rest []subPatch, cur subState)
	walk = func(rest []subPatch, cur subState) {
		if len(rest) == 0 {
			if n == 0 {
				want = cur
			} else if cur != want {
				t.Fatalf("order changed the end state:\n got %+v\nwant %+v", cur, want)
			}
			n++
			return
		}
		for i := range rest {
			next := append(append([]subPatch{}, rest[:i]...), rest[i+1:]...)
			walk(next, mergeSub(cur, rest[i]))
		}
	}
	walk(patches, subState{})
	if want.Status != "cancelled" || want.CancelledAt != 33 || want.PeriodEnd != 300 || want.StatusAt != 35 || n != 720 {
		t.Errorf("end state %+v after %d orders", want, n)
	}
}

func TestStripeSubStatus(t *testing.T) {
	for in, want := range map[string]string{"active": "active", "trialing": "active", "past_due": "past_due", "unpaid": "past_due",
		"canceled": "cancelled", "incomplete_expired": "cancelled", "incomplete": "incomplete", "paused": "", "": ""} {
		if got := stripeSubStatus(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestMapRecurring(t *testing.T) {
	cases := []struct {
		name, typ, obj string
		handled        bool
		check          func(p subPatch) bool
	}{
		{"session paid", "checkout.session.completed",
			`{"mode":"subscription","payment_status":"paid","subscription":"sub_1","customer":"cus_9","metadata":{"gift_id":"7","gift_tag":"bb69414481e85f017b2427e3362fda0a"}}`,
			true, func(p subPatch) bool {
				return p.SubID == "sub_1" && p.GiftID == 7 && p.Status == "active" && p.StartedAt == 1000 && p.Customer == "cus_9"
			}},
		{"session reference id", "checkout.session.completed",
			`{"mode":"subscription","payment_status":"unpaid","subscription":"sub_1","client_reference_id":"8"}`,
			true, func(p subPatch) bool { return p.GiftID == 8 && p.Status == "" }},
		{"one-off session", "checkout.session.completed", `{"mode":"payment","subscription":"sub_1"}`, false, nil},
		{"session without subscription", "checkout.session.completed", `{"mode":"subscription"}`, false, nil},
		{"subscription updated", "customer.subscription.updated",
			`{"id":"sub_1","status":"trialing","customer":"cus_9","metadata":{"gift_id":"7"},"cancel_at_period_end":true,"current_period_end":2000,"start_date":900,"canceled_at":1500}`,
			true, func(p subPatch) bool {
				return p.Status == "active" && p.PeriodEnd == 2000 && p.StartedAt == 900 && p.CancelAtEnd != nil && *p.CancelAtEnd &&
					p.CancelledAt == 0 && p.GiftID == 7
			}},
		{"period end on the item", "customer.subscription.created",
			`{"id":"sub_1","status":"active","items":{"data":[{"current_period_end":3000}]}}`,
			true, func(p subPatch) bool { return p.PeriodEnd == 3000 }},
		{"deleted with ended_at", "customer.subscription.deleted",
			`{"id":"sub_1","status":"active","canceled_at":1700,"ended_at":1600}`,
			true, func(p subPatch) bool { return p.Status == "cancelled" && p.CancelledAt == 1600 }},
		{"deleted without times", "customer.subscription.deleted", `{"id":"sub_1"}`,
			true, func(p subPatch) bool { return p.Status == "cancelled" && p.CancelledAt == 1000 }},
		{"unknown status claims nothing", "customer.subscription.updated", `{"id":"sub_1","status":"paused"}`,
			true, func(p subPatch) bool { return p.Status == "" }},
		{"missing subscription id", "customer.subscription.updated", `{"status":"active"}`, false, nil},
		{"bad subscription id", "customer.subscription.updated", `{"id":"x/../y","status":"active"}`, false, nil},
		{"invoice old shape", "invoice.paid",
			`{"id":"in_1","subscription":"sub_1","amount_paid":1000,"currency":"gbp","billing_reason":"subscription_cycle","payment_intent":"pi_1",
			"status_transitions":{"paid_at":1100},"lines":{"data":[{"period":{"end":4000},"metadata":{"gift_id":"7"}}]}}`,
			true, func(p subPatch) bool {
				i := p.Inv
				return p.SubID == "sub_1" && p.GiftID == 7 && p.Status == "active" && p.PeriodEnd == 4000 && i != nil &&
					i.InvoiceID == "in_1" && i.PaymentIntent == "pi_1" && i.Currency == "GBP" && i.AmountMinor == 1000 &&
					i.PaidAt == 1100 && i.Reason == "subscription_cycle"
			}},
		{"invoice new shape", "invoice.paid",
			`{"id":"in_2","amount_paid":500,"currency":"gbp","billing_reason":"subscription_create",
			"parent":{"subscription_details":{"subscription":"sub_2","metadata":{"gift_id":"9"}}}}`,
			true, func(p subPatch) bool {
				return p.SubID == "sub_2" && p.GiftID == 9 && p.Inv != nil && p.Inv.PaymentIntent == "" && p.Inv.PaidAt == 1000
			}},
		{"invoice without payment", "invoice.paid", `{"id":"in_3","subscription":"sub_1","amount_paid":0}`,
			true, func(p subPatch) bool { return p.Inv == nil && p.Status == "active" }},
		{"invoice with expanded payment intent", "invoice.paid",
			`{"id":"in_4","subscription":"sub_1","amount_paid":100,"currency":"gbp","payment_intent":{"id":"pi_1"}}`,
			true, func(p subPatch) bool { return p.Inv != nil && p.Inv.PaymentIntent == "" }},
		{"payment failed", "invoice.payment_failed",
			`{"id":"in_5","subscription":"sub_1","amount_paid":0,"lines":{"data":[{"period":{"end":4000}}]}}`,
			true, func(p subPatch) bool {
				return p.Status == "past_due" && p.Failed && p.PeriodEnd == 0 && p.Inv == nil && p.At == 1000
			}},
		{"invoice without subscription", "invoice.paid", `{"id":"in_6","amount_paid":100}`, false, nil},
		{"customer not cus_", "invoice.payment_failed", `{"subscription":"sub_1","customer":"evil"}`,
			true, func(p subPatch) bool { return p.Customer == "" }},
		{"other type", "charge.refunded", `{"id":"ch_1"}`, false, nil},
	}
	for _, c := range cases {
		p, handled, err := mapRecurring(c.typ, 1000, json.RawMessage(c.obj))
		if err != nil || handled != c.handled {
			t.Errorf("%s: handled %v, err %v", c.name, handled, err)
			continue
		}
		if c.check != nil && !c.check(p) {
			t.Errorf("%s: patch %+v (inv %+v)", c.name, p, p.Inv)
		}
	}
	if _, _, err := mapRecurring("invoice.paid", 1, json.RawMessage(`{`)); err == nil {
		t.Error("malformed object accepted")
	}
}
