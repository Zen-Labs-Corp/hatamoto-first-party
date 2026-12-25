package main

import (
	"testing"
	"time"
)

func ptrInt(n int) *int { return &n }

// Brief screen 4: room 462.00 + parking 54.00 = 516.00 (VAT 46.91 included).
// City tax 6.00 is paid at the hotel and is not in Total.
func TestPlanPaymentFull(t *testing.T) {
	q := quoteResult{Total: 51600, Tax: 4691, TaxIncluded: true, CityTaxHotel: 600}
	got := planPayment(q, ratePlan{PayMode: "full"}, false)
	if got != (payPlan{Mode: "full", PayNow: 51600, Balance: 0}) {
		t.Errorf("plan = %+v", got)
	}
}

func TestPlanPaymentDeposit30(t *testing.T) {
	p := ratePlan{PayMode: "deposit", DepositPct: 30}
	// 30% of 516.01 = 154.803 -> 154.80 (half-up).
	if got := planPayment(quoteResult{Total: 51601}, p, false); got.PayNow != 15480 || got.Balance != 51601-15480 {
		t.Errorf("plan = %+v", got)
	}
	// 30% of 516.05 = 154.815 -> 154.82.
	if got := planPayment(quoteResult{Total: 51605}, p, false); got.PayNow != 15482 {
		t.Errorf("plan = %+v", got)
	}
	// 100% never exceeds the total.
	if got := planPayment(quoteResult{Total: 999}, ratePlan{PayMode: "deposit", DepositPct: 100}, false); got.PayNow != 999 || got.Balance != 0 {
		t.Errorf("plan = %+v", got)
	}
}

// City tax 6.00 collected online: Total 522.00 = 516.00 + 6.00.
func TestPlanPaymentCityTaxOnline(t *testing.T) {
	q := quoteResult{Total: 52200, CityTaxOnline: 600}
	if got := planPayment(q, ratePlan{PayMode: "full"}, false); got.PayNow != 52200 {
		t.Errorf("full = %+v", got)
	}
	// Deposit 30% of 516.00 = 154.80, plus the city tax 6.00 = 160.80.
	got := planPayment(q, ratePlan{PayMode: "deposit", DepositPct: 30}, false)
	if got.PayNow != 16080 || got.Balance != 52200-16080 {
		t.Errorf("deposit = %+v", got)
	}
}

func TestPlanPaymentPayAtHotel(t *testing.T) {
	q := quoteResult{Total: 51600}
	for _, c := range []struct {
		p     ratePlan
		guest bool
	}{{ratePlan{PayMode: "pay_at_hotel"}, false}, {ratePlan{PayMode: "full"}, true}, {ratePlan{PayMode: "deposit", DepositPct: 30}, true}} {
		if got := planPayment(q, c.p, c.guest); got != (payPlan{Mode: "pay_at_hotel", Balance: 51600}) {
			t.Errorf("%+v guest=%v: %+v", c.p, c.guest, got)
		}
	}
}

func TestCancelDeadline(t *testing.T) {
	if d, ok := cancelDeadline("2027-06-12", ratePlan{CancelDaysBefore: ptrInt(7)}); !ok || d != "2027-06-05" {
		t.Errorf("deadline = %q %v", d, ok)
	}
	if d, ok := cancelDeadline("2027-03-02", ratePlan{CancelDaysBefore: ptrInt(2)}); !ok || d != "2027-02-28" {
		t.Errorf("month border = %q %v", d, ok)
	}
	if _, ok := cancelDeadline("2027-06-12", ratePlan{}); ok {
		t.Error("a plan without days is non-refundable")
	}
	if _, ok := cancelDeadline("not a date", ratePlan{CancelDaysBefore: ptrInt(1)}); ok {
		t.Error("a bad date has no deadline")
	}
}

func TestRefundBeforeOnAfterDeadline(t *testing.T) {
	b := refundInput{PaidCents: 51600, RefundedCents: 1000, CheckIn: "2027-06-12", CancelDeadline: "2027-06-05"}
	for _, c := range []struct {
		today  string
		amount int64
		cancel bool
		ask    bool
	}{
		{"2027-06-04", 50600, true, false},
		{"2027-06-05", 50600, true, false}, // the deadline day itself counts
		{"2027-06-06", 0, false, true},
		{"2027-06-12", 0, false, true},
	} {
		a, can, ask := refundFor(b, c.today)
		if a != c.amount || can != c.cancel || ask != c.ask {
			t.Errorf("today %s: %d %v %v", c.today, a, can, ask)
		}
	}
}

// A city tax collected online is part of what was paid, so it is refunded.
func TestRefundIncludesOnlineCityTax(t *testing.T) {
	b := refundInput{PaidCents: 52200, CheckIn: "2027-06-12", CancelDeadline: "2027-06-05"}
	if a, can, _ := refundFor(b, "2027-06-01"); a != 52200 || !can {
		t.Errorf("refund = %d %v", a, can)
	}
}

func TestNonRefundableZero(t *testing.T) {
	b := refundInput{PaidCents: 51600, CheckIn: "2027-06-12"}
	if a, can, ask := refundFor(b, "2027-06-11"); a != 0 || !can || ask {
		t.Errorf("before check-in: %d %v %v", a, can, ask)
	}
	if a, can, _ := refundFor(b, "2027-06-12"); a != 0 || !can {
		t.Errorf("check-in day: %d %v", a, can)
	}
	if _, can, ask := refundFor(b, "2027-06-13"); can || ask {
		t.Errorf("after check-in: %v %v", can, ask)
	}
}

func TestRefundNeverNegative(t *testing.T) {
	b := refundInput{PaidCents: 100, RefundedCents: 300, CheckIn: "2027-06-12", CancelDeadline: "2027-06-05"}
	if a, _, _ := refundFor(b, "2027-06-01"); a != 0 {
		t.Errorf("refund = %d", a)
	}
}

func TestHotelToday(t *testing.T) {
	// The test clock is 2027-01-01 12:00 UTC.
	if got := hotelToday(loadLoc(t, "UTC")); got != "2027-01-01" {
		t.Errorf("UTC = %s", got)
	}
	if got := hotelToday(loadLoc(t, "Pacific/Auckland")); got != "2027-01-02" {
		t.Errorf("Auckland = %s", got)
	}
	if got := hotelToday(loadLoc(t, "America/Los_Angeles")); got != "2027-01-01" {
		t.Errorf("Los Angeles = %s", got)
	}
}

func loadLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestPlanPaymentFor(t *testing.T) {
	q := quoteResult{Total: 30000}
	dep := ratePlan{PayMode: "deposit", DepositPct: 30, BalanceDaysBefore: 30}
	cases := []struct {
		name     string
		plan     ratePlan
		kind     string
		today    string
		mode     string
		payNow   int64
		inWindow bool
	}{
		{"home, due tomorrow", dep, kindHome, "2027-05-19", "deposit", 9000, false},
		{"home, due today", dep, kindHome, "2027-05-20", "full", 30000, true},
		{"room, due long past", dep, "room", "2027-06-18", "deposit", 9000, false},
		{"home, full plan", ratePlan{PayMode: "full", BalanceDaysBefore: 30}, kindHome, "2027-06-18", "full", 30000, false},
	}
	for _, c := range cases {
		got, in := planPaymentFor(q, c.plan, c.kind, "2027-06-19", c.today)
		if got.Mode != c.mode || got.PayNow != c.payNow || in != c.inWindow {
			t.Errorf("%s: %+v inWindow %v", c.name, got, in)
		}
	}
}
