package main

import (
	"errors"
	"strings"
	"testing"
)

func TestInvoicePaidUnknownOursRetries(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"found":false,"inserted":false}`, nil }
	_, err := applyInvoicePaid(invoiceInfo{ID: "in_1", Subscription: "sub_1", Meta: cbMeta{Purchase: "41", Site: testSite}}, 1800000000)
	if !errors.Is(err, errRetry) {
		t.Errorf("err %v, want errRetry", err)
	}
	if _, err := applyInvoiceFailed(invoiceInfo{ID: "in_1", Subscription: "sub_1", Meta: cbMeta{Purchase: "41", Site: testSite}}); !errors.Is(err, errRetry) {
		t.Errorf("failed: err %v, want errRetry", err)
	}
	if _, err := applySubscription(subscriptionInfo{ID: "sub_1", Status: "active", Meta: cbMeta{Purchase: "41", Site: testSite}}, 1, false); !errors.Is(err, errRetry) {
		t.Errorf("subscription: err %v, want errRetry", err)
	}
}

func TestInvoicePaidForeignIgnored(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"found":false,"inserted":false}`, nil }
	if out, err := applyInvoicePaid(invoiceInfo{ID: "in_1", Subscription: "sub_1"}, 1); err != nil || out != "ignored" {
		t.Errorf("%q %v", out, err)
	}
	if out, err := applySubscription(subscriptionInfo{ID: "sub_1", Status: "active"}, 1, false); err != nil || out != "ignored" {
		t.Errorf("subscription: %q %v", out, err)
	}
	if out, err := applyInvoicePaid(invoiceInfo{ID: "in_1"}, 1); err != nil || out != "ignored" || len(h.calls) != 2 {
		t.Errorf("no subscription: %q %v, %d calls", out, err, len(h.calls))
	}
}

func TestSubscriptionIncompleteIgnored(t *testing.T) {
	h := newFakeHost(t)
	for _, st := range []string{"incomplete", "paused", "weird"} {
		if out, err := applySubscription(subscriptionInfo{ID: "sub_1", Status: st, Meta: cbMeta{Purchase: "41"}}, 1, false); err != nil || out != "ignored" {
			t.Errorf("%s: %q %v", st, out, err)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls for ignored states", len(h.calls))
	}
}

func TestMembershipSQLShape(t *testing.T) {
	for _, sql := range []string{invoicePaidSQL, invoiceFailedSQL, subscriptionSQL} {
		assertGuardWords(t, sql)
		if strings.Contains(sql, "cb_credits") {
			t.Error("a membership statement touches the ledger")
		}
	}
}
