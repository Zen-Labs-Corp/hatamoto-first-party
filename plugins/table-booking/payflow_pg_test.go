package main

import (
	"testing"
	"time"
)

func seedRule(t *testing.T, e *pgEnvT, kind string, perGuest int64) {
	t.Helper()
	seed(t, e, `INSERT INTO tb_payment_rules (name, kind, per_guest_cents) VALUES ('Rule', $1, $2)`, kind, perGuest)
}

// TestHoldWritesPlanAtomicallyPG: the plan is part of the hold statement, so a
// held booking never exists without it.
func TestHoldWritesPlanAtomicallyPG(t *testing.T) {
	e := openPG(t)
	svc := newGuestPG(t, e, 1)
	seedRule(t, e, "deposit", 1500)
	res, err := hold(dinnerReq("19:00", 2, svc))
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	b, ok := bookingByToken(res.Secret, "manage")
	if !ok || b.Status != "held" {
		t.Fatalf("booking = %+v, %v", b, ok)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND pay_kind = 'deposit' AND pay_cents = 3000 AND per_guest_cents = 1500
		AND noshow_fee_cents = 0 AND currency = 'EUR' AND pay_rule_id = (SELECT id FROM tb_payment_rules) AND experience_id IS NULL
		AND cancel_by = starts_at - interval '24 hours'`, res.BookingID); n != 1 {
		t.Errorf("the held row does not carry the deposit plan")
	}
	countsMatch(t, e)
}

// TestGuaranteeRuleWritesFeePG: a guarantee asks no money now, only the fee.
func TestGuaranteeRuleWritesFeePG(t *testing.T) {
	e := openPG(t)
	svc := newGuestPG(t, e, 1)
	seedRule(t, e, "guarantee", 2000)
	res, err := hold(dinnerReq("19:00", 3, svc))
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND pay_kind = 'guarantee' AND pay_cents = 0 AND noshow_fee_cents = 6000`, res.BookingID); n != 1 {
		t.Error("the held row does not carry the guarantee plan")
	}
}

// TestNoRuleNoStripeCallPG: without a rule the engine path is untouched and
// Stripe is never reached.
func TestNoRuleNoStripeCallPG(t *testing.T) {
	e := openPG(t)
	f := withFakeStripe(t, e)
	svc := newGuestPG(t, e, 1)
	res, err := hold(dinnerReq("19:00", 2, svc))
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE pay_kind = 'none' AND pay_rule_id IS NULL AND pay_cents = 0 AND cancel_by IS NULL`); n != 1 {
		t.Error("a booking without a rule must stay pay_kind none")
	}
	if out := confirmHeld(t, res.Secret); out != "confirmed" && out != "confirmed_no_note" {
		t.Errorf("confirm = %q", out)
	}
	if n := f.fetches(); n != 0 {
		t.Errorf("%d Stripe calls without a rule", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE status = 'confirmed'`); n != 1 {
		t.Error("the booking is not confirmed")
	}
	countsMatch(t, e)
}

// TestExperiencePrepaidPG: an experience is held on its own times, for its own
// length, and priced from the published entry times the party.
func TestExperiencePrepaidPG(t *testing.T) {
	e := openPG(t)
	svc := newGuestPG(t, e, 1)
	seed(t, e, `INSERT INTO tb_experiences (code, name, service_id, area_id, weekdays, times)
		VALUES ('tasting', 'Tasting', $1, (SELECT id FROM tb_areas WHERE code = 'inside'), '{5}', '{19:30}')`, svc)
	e.entries = `[{"slug":"t","name":"Tasting","status":"published","attributes":{"code":"tasting","price_per_person":"85.00","guests_min":2,"guests_max":4,"duration_minutes":120}}]`
	seedRule(t, e, "deposit", 1500) // an experience ignores the ordinary rules
	res, err := hold(holdRequest{Date: "2027-01-15", Time: "19:30", Party: 2, Exp: "tasting"})
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND pay_kind = 'prepaid' AND pay_cents = 17000 AND per_guest_cents = 8500
		AND experience_name = 'Tasting' AND experience_id = (SELECT id FROM tb_experiences) AND pay_rule_id IS NULL AND service_id = $2
		AND ends_at = starts_at + interval '120 minutes' AND starts_at = $3::timestamptz`, res.BookingID, svc,
		time.Date(2027, 1, 15, 19, 30, 0, 0, time.UTC)); n != 1 {
		t.Error("the held row does not carry the prepaid plan")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims`); n != 8 {
		t.Errorf("claims = %d, want 8 cells for two hours", n)
	}
	if res, _ := hold(holdRequest{Date: "2027-01-15", Time: "19:00", Party: 2, Exp: "tasting"}); res.Status != "invalid" {
		t.Errorf("a time the experience does not list: %+v", res)
	}
	countsMatch(t, e)
}
