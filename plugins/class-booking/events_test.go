package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) stripeEvent {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "events", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var ev stripeEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatal(err)
	}
	if !hookTypes[ev.Type] {
		t.Fatalf("%s: type %s is not a hook type", name, ev.Type)
	}
	return ev
}

func TestDecodeCheckout(t *testing.T) {
	got, err := decodeCheckout(fixture(t, "checkout_completed").Data.Object)
	want := checkoutSession{ID: "cs_test_a1", Mode: "payment", Status: "complete", PaymentStatus: "paid", ClientReferenceID: "31",
		Customer: "cus_test_a1", PaymentIntent: "pi_test_a1", Metadata: cbMeta{Purchase: "31", Booking: "32", Customer: "5"}}
	if got.AmountTotal == nil {
		t.Error("amount_total is not decoded")
	}
	want.AmountTotal = got.AmountTotal
	if err != nil || got != want {
		t.Errorf("%+v %v", got, err)
	}
	if got.Metadata.purchaseID() != 31 || got.Metadata.bookingID() != 32 {
		t.Error("ids")
	}
	got, err = decodeCheckout(fixture(t, "checkout_completed_subscription").Data.Object)
	want = checkoutSession{ID: "cs_test_a2", Mode: "subscription", Status: "complete", PaymentStatus: "paid", ClientReferenceID: "41",
		Customer: "cus_test_a1", Subscription: "sub_test_a1", Invoice: "in_test_a1", Metadata: cbMeta{Purchase: "41", Customer: "5"}}
	if err != nil || got != want || got.Metadata.bookingID() != 0 {
		t.Errorf("%+v %v", got, err)
	}
}

func TestDecodeInvoice(t *testing.T) {
	for _, name := range []string{"invoice_paid", "invoice_paid_parent"} {
		got, err := decodeInvoice(fixture(t, name).Data.Object)
		if err != nil || got.Subscription != "sub_test_a1" || got.Customer != "cus_test_a1" || got.PeriodEnd != 1802900000 || got.PeriodStart != 1800300000 ||
			got.Currency != "eur" || got.AmountPaid != 11900 || got.Meta.purchaseID() != 41 || !strings.HasPrefix(got.ID, "in_test_") {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	got, err := decodeInvoice(fixture(t, "invoice_payment_failed").Data.Object)
	if err != nil || got.Subscription != "sub_test_a1" || got.AmountPaid != 0 || got.Meta.purchaseID() != 0 {
		t.Errorf("failed: %+v %v", got, err)
	}
}

func TestDecodeSubscriptionCancelAt(t *testing.T) {
	for _, c := range []struct {
		name, body string
		ends       bool
		period     int64
	}{
		{"cancel_at set", `{"id":"sub_1","customer":"cus_1","status":"active","cancel_at":1803000000,"cancel_at_period_end":false,"items":{"data":[{"current_period_end":1803000000}]}}`, true, 1803000000},
		{"cancel_at null", `{"id":"sub_1","customer":"cus_1","status":"active","cancel_at":null,"cancel_at_period_end":false,"items":{"data":[{"current_period_end":1803000000}]}}`, false, 1803000000},
		{"cancel_at only", `{"id":"sub_1","customer":"cus_1","status":"active","cancel_at":1804000000}`, true, 1804000000},
	} {
		got, err := decodeSubscription(json.RawMessage(c.body))
		if err != nil || got.CancelAtPeriodEnd != c.ends || got.PeriodEnd != c.period {
			t.Errorf("%s: %+v %v", c.name, got, err)
		}
	}
}

func TestDecodeSubscription(t *testing.T) {
	got, err := decodeSubscription(fixture(t, "subscription_updated_items_period").Data.Object)
	want := subscriptionInfo{ID: "sub_test_a1", Status: "active", Customer: "cus_test_a1", CancelAtPeriodEnd: true, PeriodEnd: 1803000000, Meta: cbMeta{Purchase: "41", Customer: "5"}}
	if err != nil || got != want {
		t.Errorf("items period: %+v %v", got, err)
	}
	got, err = decodeSubscription(fixture(t, "subscription_deleted").Data.Object)
	want = subscriptionInfo{ID: "sub_test_a1", Status: "canceled", Customer: "cus_test_a1", PeriodEnd: 1803000000, EndedAt: 1800600000, Meta: cbMeta{Purchase: "41", Customer: "5"}}
	if err != nil || got != want {
		t.Errorf("root period: %+v %v", got, err)
	}
}

func TestDecodeCharge(t *testing.T) {
	got, err := decodeCharge(fixture(t, "charge_refunded_full").Data.Object)
	if err != nil || got.ID != "ch_test_a1" || got.PaymentIntent != "pi_test_a1" || !got.Refunded || got.AmountRefunded != got.Amount || got.Meta.purchaseID() != 31 {
		t.Errorf("full: %+v %v", got, err)
	}
	got, err = decodeCharge(fixture(t, "charge_refunded_partial").Data.Object)
	if err != nil || got.Refunded || got.AmountRefunded != 2500 || got.Amount != 10000 {
		t.Errorf("partial: %+v %v", got, err)
	}
}

func TestDecodeRejectsBadIDs(t *testing.T) {
	long := strings.Repeat("a", 300)
	for _, id := range []string{"cs/../x", long, "cs x", "cs?x=1"} {
		raw := json.RawMessage(`{"id":"cs_ok","customer":"` + id + `","payment_intent":"pi_1"}`)
		if _, err := decodeCheckout(raw); err == nil {
			t.Errorf("checkout accepted %.20q", id)
		}
		if _, err := decodeInvoice(json.RawMessage(`{"id":"in_1","subscription":"` + id + `"}`)); err == nil {
			t.Errorf("invoice accepted %.20q", id)
		}
		if _, err := decodeSubscription(json.RawMessage(`{"id":"` + id + `"}`)); err == nil {
			t.Errorf("subscription accepted %.20q", id)
		}
		if _, err := decodeCharge(json.RawMessage(`{"id":"ch_1","payment_intent":"` + id + `"}`)); err == nil {
			t.Errorf("charge accepted %.20q", id)
		}
	}
	for _, raw := range []string{`{}`, `[]`, `null`, `{"id":{"x":1}}`, `{"id":"cs_1","payment_intent":{"id":"pi_1"}}`} {
		if _, err := decodeCheckout(json.RawMessage(raw)); err == nil {
			t.Errorf("checkout accepted %s", raw)
		}
	}
}

func TestMembershipStatus(t *testing.T) {
	for in, want := range map[string]string{"active": "active", "trialing": "active", "past_due": "past_due", "unpaid": "past_due",
		"canceled": "cancelled", "incomplete_expired": "cancelled", "incomplete": "", "paused": "", "": "", "whatever": ""} {
		got, apply := membershipStatus(in)
		if got != want || apply != (want != "") {
			t.Errorf("%q -> %q %v", in, got, apply)
		}
	}
}

func TestHookTypesMatchContract(t *testing.T) {
	raw, err := os.ReadFile("CONTRACT.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(hookTypes) != 9 {
		t.Errorf("%d hook types, want 9", len(hookTypes))
	}
	for typ := range hookTypes {
		if !strings.Contains(string(raw), "`"+typ+"`") {
			t.Errorf("%s is not in CONTRACT.md", typ)
		}
	}
}

func TestMetaPurchaseID(t *testing.T) {
	for in, want := range map[string]int64{"1": 1, "31": 31, "9007199254740992": maxID, "": 0, "0": 0, "-3": 0, "3.5": 0, "1e3": 0, " 3": 0, "٣": 0,
		"9007199254740993": 0, "99999999999999999999": 0} {
		if got := (cbMeta{Purchase: in}).purchaseID(); got != want {
			t.Errorf("purchaseID(%q) = %d, want %d", in, got, want)
		}
	}
}
