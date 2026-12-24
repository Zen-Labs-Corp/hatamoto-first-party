package main

import (
	"strings"
	"testing"
)

// actionHost wraps the order host and records the audit rows.
type actionHost struct {
	*orderHost
	audits []call
}

func newActionHost(t *testing.T) *actionHost {
	t.Helper()
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	h := &actionHost{orderHost: newOrderHost(t)}
	inner := callHost
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		if strings.HasPrefix(sql, "INSERT INTO payment_events") {
			ar, _ := a["args"].([]any)
			h.audits = append(h.audits, call{fn, sql, ar})
			return nil
		}
		return inner(fn, args, out)
	}
	return h
}

func stripeBooking() *managed {
	return &managed{ID: 7, Status: "paid", Provider: "stripe", PayCode: "paycode", Ref: "pi_1", Currency: "USD", Total: 2030}
}

func TestGuestCancelFullRefundStripe(t *testing.T) {
	h := newActionHost(t)
	out, refunded, err := guestCancel(settingsWith(t, "full"), stripeBooking(), "1a2b3c4d")
	if err != nil || out != cancelDone || refunded != 2030 {
		t.Fatalf("%v %d %v", out, refunded, err)
	}
	if h.stmt("WITH o AS (UPDATE orders SET refund_claimed_at = now()") == nil {
		t.Error("no claim")
	}
	if len(h.fetches) != 1 || h.fetches[0].url != "https://api.stripe.com/v1/refunds" || h.fetches[0].headers["Idempotency-Key"] != "et-paycode-refund-0-2030" ||
		!strings.Contains(h.fetches[0].body, "payment_intent=pi_1") {
		t.Fatalf("provider calls %+v", h.fetches)
	}
	st := h.stmt("WITH o AS (UPDATE orders SET refunded_cents")
	if st == nil || !same(st.args[0], 7) || !same(st.args[1], 2030) || !same(st.args[2], 0) || st.args[3] != true || !same(st.args[4], "[]") || !same(st.args[5], 0) {
		t.Fatalf("refund statement %+v", st)
	}
	if h.stmt("WITH o AS (UPDATE orders SET status = 'cancelled'") != nil {
		t.Error("a refunded order is also cancelled")
	}
	if len(h.audits) != 1 || h.audits[0].args[0] != "cancel:7" || !same(h.audits[0].args[1], 7) || h.audits[0].args[2] != "cancel full 2030 by 1a2b3c4d" {
		t.Errorf("audit %+v", h.audits)
	}
}

func TestGuestCancelFullRefundPayPal(t *testing.T) {
	h := newActionHost(t)
	m := stripeBooking()
	m.Provider, m.Ref, m.Refunded = "paypal", "CAP1", 500
	out, refunded, err := guestCancel(settingsWith(t, "full"), m, "1a2b3c4d")
	if err != nil || out != cancelDone || refunded != 1530 {
		t.Fatalf("%v %d %v", out, refunded, err)
	}
	if len(h.fetches) != 2 || !strings.HasSuffix(h.fetches[1].url, "/captures/CAP1/refund") || h.fetches[1].headers["PayPal-Request-Id"] != "et-paycode-refund-500-1530" {
		t.Fatalf("provider calls %+v", h.fetches)
	}
	st := h.stmt("WITH o AS (UPDATE orders SET refunded_cents")
	if st == nil || !same(st.args[1], 1530) || !same(st.args[2], 500) || !same(st.args[5], 0) {
		t.Fatalf("refund statement %+v", st)
	}
}

func TestGuestCancelLostClaim(t *testing.T) {
	h := newActionHost(t)
	h.claim = `false`
	out, _, err := guestCancel(settingsWith(t, "full"), stripeBooking(), "1a2b3c4d")
	if err != nil || out != cancelBusy {
		t.Fatalf("%v %v", out, err)
	}
	if len(h.fetches) != 0 || len(h.audits) != 0 || h.stmt("WITH o AS (UPDATE orders SET refunded_cents") != nil {
		t.Error("a lost claim still acted")
	}
}

func TestGuestCancelRefusesAnotherAmountAtTheSamePoint(t *testing.T) {
	h := newActionHost(t)
	h.intent = "1000"
	out, _, err := guestCancel(settingsWith(t, "full"), stripeBooking(), "1a2b3c4d")
	if err != nil || out != cancelBusy {
		t.Fatalf("%v %v", out, err)
	}
	if len(h.fetches) != 0 || len(h.audits) != 0 || h.stmt("WITH o AS (UPDATE orders SET refunded_cents") != nil || h.stmt("UPDATE orders SET refund_claimed_at = NULL") == nil {
		t.Error("another amount still acted, or kept the claim")
	}
}

func TestGuestCancelRefusalForgetsTheIntent(t *testing.T) {
	h := newActionHost(t)
	m := stripeBooking()
	m.Ref, m.Refunded = "pi_1/../x", 500
	if out, _, err := guestCancel(settingsWith(t, "full"), m, "1a2b3c4d"); out != cancelFailed || err == nil {
		t.Fatalf("%v %v", out, err)
	}
	del := h.stmt("DELETE FROM payment_events WHERE provider = 'refund'")
	if del == nil || !same(del.args[0], "7:500") {
		t.Errorf("intent not dropped: %+v", del)
	}
}

func TestGuestCancelProviderFailureReleasesTheClaim(t *testing.T) {
	h := newActionHost(t)
	delete(h.answers, "POST https://api.stripe.com/v1/refunds")
	out, _, err := guestCancel(settingsWith(t, "full"), stripeBooking(), "1a2b3c4d")
	if out != cancelFailed || err == nil {
		t.Fatalf("%v %v", out, err)
	}
	if h.stmt("UPDATE orders SET refund_claimed_at = NULL") == nil {
		t.Error("the claim was not released")
	}
	if h.stmt("WITH o AS (UPDATE orders SET refunded_cents") != nil || h.stmt("WITH o AS (UPDATE orders SET status = 'cancelled'") != nil || len(h.audits) != 0 {
		t.Error("the order changed although the provider refused")
	}
}

func TestGuestCancelNeedsAProviderToRefund(t *testing.T) {
	h := newActionHost(t)
	for name, mod := range map[string]func(*managed){
		"manual":  func(m *managed) { m.Provider = "none" },
		"no ref":  func(m *managed) { m.Ref = "" },
		"unknown": func(m *managed) { m.Provider = "" },
	} {
		m := stripeBooking()
		mod(m)
		if out, _, err := guestCancel(settingsWith(t, "full"), m, "1a2b3c4d"); out != cancelNoProvider || err != nil {
			t.Errorf("%s: %v %v", name, out, err)
		}
	}
	if len(h.calls) != 0 || len(h.fetches) != 0 {
		t.Error("a refusal reached the database or the provider")
	}
}

func TestGuestCancelWithoutRefund(t *testing.T) {
	zero := stripeBooking()
	zero.Total = 0
	left := stripeBooking()
	left.Refunded = left.Total
	for name, c := range map[string]struct {
		refund string
		m      *managed
		want   string
	}{
		"none":         {"none", stripeBooking(), "cancel none 0 by 1a2b3c4d"},
		"free":         {"full", zero, "cancel full 0 by 1a2b3c4d"},
		"all refunded": {"full", left, "cancel full 0 by 1a2b3c4d"},
	} {
		h := newActionHost(t)
		out, refunded, err := guestCancel(settingsWith(t, c.refund), c.m, "1a2b3c4d")
		if err != nil || out != cancelDone || refunded != 0 {
			t.Fatalf("%s: %v %d %v", name, out, refunded, err)
		}
		st := h.stmt("WITH o AS (UPDATE orders SET status = 'cancelled'")
		if st == nil || !same(st.args[0], 7) || !same(st.args[1], 0) {
			t.Fatalf("%s: cancel statement %+v", name, st)
		}
		if len(h.fetches) != 0 || h.stmt("WITH o AS (UPDATE orders SET refund_claimed_at") != nil {
			t.Errorf("%s: the provider or the claim was used", name)
		}
		if len(h.audits) != 1 || h.audits[0].args[2] != c.want {
			t.Errorf("%s: audit %+v", name, h.audits)
		}
	}
}

func TestGuestCancelOrderChanged(t *testing.T) {
	h := newActionHost(t)
	h.cancel = `false`
	if out, _, err := guestCancel(settingsWith(t, "none"), stripeBooking(), "1a2b3c4d"); err != nil || out != cancelChanged {
		t.Errorf("cancel: %v %v", out, err)
	}
	h.refunded = `null`
	if out, _, err := guestCancel(settingsWith(t, "full"), stripeBooking(), "1a2b3c4d"); err != nil || out != cancelChanged {
		t.Errorf("refund: %v %v", out, err)
	}
	if len(h.audits) != 0 {
		t.Error("an audit row for an action that did not happen")
	}
}

func settingsWith(t *testing.T, refund string) settings {
	t.Helper()
	s := loadSettings()
	s.CancelOn, s.CancelHours, s.CancelRefund = true, 24, refund
	return s
}

func TestMoveBookingStatement(t *testing.T) {
	orig := callHost
	defer func() { callHost = orig }()
	var sql string
	var args []any
	callHost = func(fn string, a, out any) error {
		m, _ := a.(map[string]any)
		sql, _ = m["sql"].(string)
		args, _ = m["args"].([]any)
		return jsonInto(`{"rows":[[{"moved":true,"full":false,"closed":false,"party":false}]]}`, out)
	}
	res, err := moveBooking(7, 5, 9, 24, 180, "move:7:1700000000000", "move 5 to 9 by 1a2b3c4d")
	if err != nil || !res.Moved || res.Full || res.Closed || res.Party {
		t.Fatalf("%+v %v", res, err)
	}
	for _, want := range []string{"ORDER BY id FOR UPDATE", "o.id = $1 AND o.slot_id = $2", "o.anonymised_at IS NULL", "slots.taken + a0.places <= slots.capacity", "$2::bigint <> $3::bigint",
		"UPDATE slots SET taken = slots.taken - a0.places", "UPDATE orders SET slot_id = $3", "UPDATE attendees SET slot_id = $3", "'manage'", "slot_types"} {
		if !strings.Contains(sql, want) {
			t.Errorf("statement lacks %q", want)
		}
	}
	if strings.Index(sql, "FOR UPDATE),\n lk") > strings.Index(sql, "ORDER BY id FOR UPDATE") {
		t.Error("the order row must be locked before the time rows")
	}
	want := []any{int64(7), int64(5), int64(9), 24, 180, "move:7:1700000000000", "move 5 to 9 by 1a2b3c4d"}
	if len(args) != len(want) {
		t.Fatalf("args %v", args)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Errorf("arg %d is %v, want %v", i+1, args[i], want[i])
		}
	}
}

func TestMoveTimes(t *testing.T) {
	orig := callHost
	defer func() { callHost = orig }()
	var sql string
	var args []any
	callHost = func(fn string, a, out any) error {
		m, _ := a.(map[string]any)
		sql, _ = m["sql"].(string)
		args, _ = m["args"].([]any)
		return jsonInto(`{"rows":[[[{"id":9,"starts_at":"2027-03-05T10:00:00Z","ends_at":"2027-03-05T11:00:00Z","tz":"Europe/Lisbon","left":4}]]]}`, out)
	}
	m := &managed{EventID: "walk", SlotID: 5, Places: 3, Count: 2, Tickets: []managedTicket{{TypeID: 4}, {TypeID: 6}}}
	got, err := moveTimes(m, 90)
	if err != nil || len(got) != 1 || got[0].ID != 9 || got[0].Left != 4 || got[0].TZ != "Europe/Lisbon" {
		t.Fatalf("%+v %v", got, err)
	}
	for _, want := range []string{"s.id <> $2", "s.status = 'open'", "LIMIT 30", "s.taken + $4::int <= s.capacity", "slot_types"} {
		if !strings.Contains(sql, want) {
			t.Errorf("statement lacks %q", want)
		}
	}
	if len(args) != 6 || args[0] != "walk" || args[1] != int64(5) || args[2] != 90 || args[3] != 3 || args[4] != 2 || args[5] != "[4,6]" {
		t.Errorf("args %v", args)
	}

	for name, m := range map[string]*managed{
		"plain event": {EventID: "walk", Places: 1, Count: 1},
		"whole time":  {EventID: "walk", SlotID: 5, Places: 10, Count: 1, Whole: true},
	} {
		sql = ""
		if got, err := moveTimes(m, 90); got != nil || err != nil || sql != "" {
			t.Errorf("%s: %v %v, statement %q", name, got, err, sql)
		}
	}
}
