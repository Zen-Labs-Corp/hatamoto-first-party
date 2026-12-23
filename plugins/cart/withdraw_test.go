package main

import (
	"testing"
	"time"
)

func tp(s string) *time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &t
}

func TestWithdrawWindow(t *testing.T) {
	at := now() // 2027-01-01 12:00 UTC
	de := flow{WithdrawalMode: "auto", Country: "DE", WithdrawalDays: 14, GraceDays: 7}
	gb := flow{WithdrawalMode: "auto", Country: "GB", WithdrawalDays: 14, GraceDays: 7}
	gbOn := flow{WithdrawalMode: "on", Country: "GB", WithdrawalDays: 14, GraceDays: 7}
	lines := []orderLine{{Pos: 1, Qty: 1}}
	order := func(mod func(o *orderView)) *orderView {
		o := &orderView{Status: "paid", Method: methodDelivery, PaidAt: tp("2026-12-20T10:00:00Z"), Lines: lines}
		if mod != nil {
			mod(o)
		}
		return o
	}
	cases := []struct {
		name  string
		o     *orderView
		f     flow
		offer bool
		until string
	}{
		{"paid, not shipped: open, no date", order(nil), de, true, ""},
		{"shipped 10 days ago", order(func(o *orderView) { o.Status = "shipped"; o.ShippedAt = tp("2026-12-22T12:00:00Z") }), de, true, "2027-01-12T00:00:00Z"},
		{"shipped 22 days ago", order(func(o *orderView) { o.Status = "shipped"; o.ShippedAt = tp("2026-12-10T11:00:00Z") }), de, false, ""},
		{"collection ready, not collected", order(func(o *orderView) { o.Method = methodCollection; o.Status = "ready" }), de, true, ""},
		{"collected 10 days ago", order(func(o *orderView) {
			o.Method = methodCollection
			o.Status = "collected"
			o.CollectedAt = tp("2026-12-22T12:00:00Z")
		}), de, true, "2027-01-05T00:00:00Z"},
		{"collected 15 days ago", order(func(o *orderView) {
			o.Method = methodCollection
			o.Status = "collected"
			o.CollectedAt = tp("2026-12-17T11:00:00Z")
		}), de, false, ""},
		{"refunded", order(func(o *orderView) { o.Status = "refunded" }), de, false, ""},
		{"pending", order(func(o *orderView) { o.Status = "pending"; o.PaidAt = nil }), de, false, ""},
		{"expired", order(func(o *orderView) { o.Status = "expired"; o.PaidAt = nil }), de, false, ""},
		{"unpaid", order(func(o *orderView) { o.PaidAt = nil }), de, false, ""},
		{"GB auto", order(nil), gb, false, ""},
		{"GB on", order(nil), gbOn, true, ""},
		{"off", order(nil), flow{WithdrawalMode: "off", Country: "DE", WithdrawalDays: 14}, false, ""},
		{"anonymised", order(func(o *orderView) { o.AnonymisedAt = tp("2026-12-30T00:00:00Z") }), de, false, ""},
		{"every line without the right", order(func(o *orderView) { o.Lines = []orderLine{{Pos: 1, NoWithdrawal: true}} }), de, false, ""},
	}
	for _, c := range cases {
		offered, until := withdrawWindow(c.o, c.f, at)
		if offered != c.offer {
			t.Errorf("%s: offered = %v, want %v", c.name, offered, c.offer)
			continue
		}
		got := ""
		if until != nil {
			got = until.UTC().Format(time.RFC3339)
		}
		if got != c.until {
			t.Errorf("%s: until = %q, want %q", c.name, got, c.until)
		}
	}
}

func TestWithdrawableLines(t *testing.T) {
	o := &orderView{Lines: []orderLine{{Pos: 1}, {Pos: 2, NoWithdrawal: true}, {Pos: 3}}}
	got := withdrawableLines(o)
	if len(got) != 2 || got[0].Pos != 1 || got[1].Pos != 3 {
		t.Errorf("lines = %+v", got)
	}
}

func TestReceiptTime(t *testing.T) {
	in := time.Date(2026, 12, 15, 15, 3, 0, 0, time.FixedZone("x", 3600))
	if got, want := receiptTime(in), "15 Dec 2026 at 14:03 UTC"; got != want {
		t.Errorf("receiptTime = %q, want %q", got, want)
	}
}

func TestLoadWithdrawal(t *testing.T) {
	h := newFakeHost(t)
	answerWith(h, `null`)
	w, err := loadWithdrawal(7)
	if err != nil || w != nil {
		t.Fatalf("none = %+v, %v", w, err)
	}
	assertGuardWords(t, sqlWithdrawalOf)
	if h.calls[0].sql != sqlWithdrawalOf || h.calls[0].args[0] != int64(7) {
		t.Errorf("call = %+v", h.calls[0])
	}
	answerWith(h, `{"id":3,"requested_at":"2026-12-15T14:03:00Z","status":"received","lines":[{"pos":1,"qty":2}]}`)
	w, err = loadWithdrawal(7)
	if err != nil || w == nil || w.ID != 3 || receiptTime(w.RequestedAt) != "15 Dec 2026 at 14:03 UTC" || len(w.Lines) != 1 || w.Lines[0].Qty != 2 {
		t.Errorf("row = %+v, %v", w, err)
	}
}

func TestWithdrawWindowClosesAtEndOfShownDay(t *testing.T) {
	f := flow{WithdrawalMode: "on", Country: "DE", WithdrawalDays: 14}
	o := &orderView{Status: "collected", Method: methodCollection, PaidAt: tp("2026-12-10T10:00:00Z"),
		CollectedAt: tp("2026-12-17T11:00:00Z"), Lines: []orderLine{{Pos: 1, Qty: 1}}}
	for _, c := range []struct {
		at    string
		offer bool
	}{
		{"2026-12-31T15:00:00Z", true},
		{"2026-12-31T23:59:59Z", true},
		{"2027-01-01T00:00:01Z", false},
	} {
		offered, until := withdrawWindow(o, f, *tp(c.at))
		if offered != c.offer {
			t.Errorf("at %s: offered = %v, want %v", c.at, offered, c.offer)
		}
		if until != nil && until.UTC().Format("2 Jan 2006") != "31 Dec 2026" {
			t.Errorf("at %s: shown date = %s", c.at, until.UTC().Format("2 Jan 2006"))
		}
	}
}

// The window counts from the last parcel: while parts are still in the shop
// it is open with no end date, then it closes withdrawal_days plus the grace
// days after the last one left.
func TestWithdrawWindowLastParcel(t *testing.T) {
	f := flow{WithdrawalMode: "on", Country: "DE", WithdrawalDays: 14, GraceDays: 3}
	o := &orderView{Status: "partly_shipped", Method: methodDelivery, PaidAt: tp("2026-12-01T10:00:00Z"),
		Lines: []orderLine{{Pos: 1, Qty: 1}}}
	if offered, until := withdrawWindow(o, f, *tp("2027-03-01T00:00:00Z")); !offered || until != nil {
		t.Errorf("partly shipped, months later: offered %v until %v, want open with no date", offered, until)
	}
	o.Status, o.ShippedAt = "shipped", tp("2027-02-20T12:00:00Z")
	if offered, until := withdrawWindow(o, f, *tp("2027-03-01T00:00:00Z")); !offered || until == nil || !until.Equal(*tp("2027-03-09T00:00:00Z")) {
		t.Errorf("shipped 20 Feb: offered %v until %v, want 9 Mar", offered, until)
	}
}

func TestWithdrawDigitalLines(t *testing.T) {
	at := now()
	f := flow{WithdrawalMode: "on", Country: "DE", WithdrawalDays: 14, GraceDays: 7}
	until := tp("2027-02-01T00:00:00Z")
	order := func(used int) *orderView {
		return &orderView{
			Status: "paid", Method: methodDigital, PaidAt: tp("2026-12-25T10:00:00Z"),
			Lines:     []orderLine{{Pos: 1, Qty: 1}},
			Downloads: []download{{Pos: 1, MediaID: "m", Used: used, Started: used > 0, MaxUses: 5, Until: *until}},
		}
	}
	if offered, end := withdrawWindow(order(0), f, at); !offered || end == nil || end.Format(time.RFC3339) != "2027-01-08T00:00:00Z" {
		t.Errorf("unused download: offered %v until %v", offered, end)
	}
	if offered, _ := withdrawWindow(order(1), f, at); offered {
		t.Error("an order whose only download started offers a withdrawal")
	}
	// An owner reset gives the uses back but not the right of withdrawal.
	reset := order(1)
	reset.Downloads[0].Used = 0
	if offered, _ := withdrawWindow(reset, f, at); offered {
		t.Error("a reset download offers the withdrawal again")
	}
	late := tp("2027-01-09T00:00:00Z")
	if offered, _ := withdrawWindow(order(0), f, *late); offered {
		t.Error("digital window open after withdrawal_days from payment")
	}
}

func TestWithdrawMixedOrderKeepsPhysicalLine(t *testing.T) {
	o := &orderView{
		Status: "paid", Method: methodDelivery, PaidAt: tp("2026-12-25T10:00:00Z"),
		Lines:     []orderLine{{Pos: 1, Qty: 1}, {Pos: 2, Qty: 1}},
		Downloads: []download{{Pos: 2, Used: 2, Started: true, MaxUses: 5}},
	}
	got := withdrawableLines(o)
	if len(got) != 1 || got[0].Pos != 1 {
		t.Errorf("lines = %+v", got)
	}
	if c := chosenLines(o, []string{"1", "2"}); len(c) != 1 || c[0].Pos != 1 {
		t.Errorf("chosen = %+v", c)
	}
}
