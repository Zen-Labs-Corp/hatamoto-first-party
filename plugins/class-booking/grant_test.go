package main

import (
	"strings"
	"testing"
)

func TestGrantCallsRebookWhenLapsed(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == grantSQL {
			return `{"granted":true,"booked":false,"lapsed_booking":12}`, nil
		}
		return `{"reason":"booked"}`, nil
	}
	out, err := grantPurchase(grantIn{PurchaseID: 3, SessionID: "cs_1"})
	if err != nil || !out.Granted || !out.Booked || out.Rebook != "booked" {
		t.Fatalf("%+v %v", out, err)
	}
	if len(h.calls) != 2 || h.calls[1].sql != rebookSQL || h.calls[1].args[0] != int64(12) {
		t.Errorf("calls %+v", h.calls)
	}
	// a replay that finds a lapsed booking still rebooks
	h.answer = func(c call) (string, error) {
		if c.sql == grantSQL {
			return `{"granted":false,"booked":false,"lapsed_booking":12}`, nil
		}
		return `{"reason":"full"}`, nil
	}
	out, err = grantPurchase(grantIn{PurchaseID: 3, SessionID: "cs_1"})
	if err != nil || out.Granted || out.Booked || out.Rebook != "full" {
		t.Errorf("replay: %+v %v", out, err)
	}
}

func TestGrantNoRebookWhenBooked(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"granted":true,"booked":true,"lapsed_booking":null}`, nil }
	out, err := grantPurchase(grantIn{PurchaseID: 3, SessionID: "cs_1", Subscription: "sub_1", Invoice: "in_1"})
	if err != nil || !out.Booked || out.Rebook != "" || len(h.calls) != 1 {
		t.Fatalf("%+v %v, %d calls", out, err, len(h.calls))
	}
	a := h.calls[0].args
	if len(a) != 7 || a[6] != (*int64)(nil) || a[0] != int64(3) || a[1] != "cs_1" || a[4] != "sub_1" || a[5] != "in_1" {
		t.Errorf("args %v", a)
	}
}

func TestRebookRetries(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"reason":"retry"}`, nil }
	if res, err := rebookSeat(4); err != nil || res != "busy" || len(h.calls) != bookTries {
		t.Errorf("%q %v, %d tries", res, err, len(h.calls))
	}
}

func TestGrantSQLShape(t *testing.T) {
	for name, sql := range map[string]string{"grant": grantSQL, "release": releaseSQL, "rebook": rebookSQL} {
		assertGuardWords(t, sql)
		if strings.Contains(strings.ToLower(sql), "update cb_credits") || strings.Contains(strings.ToLower(sql), "delete from cb_credits") {
			t.Errorf("%s changes the ledger in place", name)
		}
	}
	for n := 1; n <= 7; n++ {
		if !strings.Contains(grantSQL, "$"+string(rune('0'+n))+"::") {
			t.Errorf("$%d is not used with a cast", n)
		}
	}
	if !strings.Contains(rebookSQL, "anonymised_at IS NULL") || !strings.Contains(rebookSQL, "claim_seq = x.claim_seq + 1") || !strings.Contains(rebookSQL, "spend_seq = y.spend_seq + 1") {
		t.Error("rebook lacks the anonymised, claim_seq or spend_seq rule")
	}
}
