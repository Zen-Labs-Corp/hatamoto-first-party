package main

import (
	"strconv"
	"strings"
	"testing"
)

// The give-back statements of 0.6 keep their first words and gain a slot
// branch: places go back to the slot row from the attendees that changed.
func TestSlotGiveBackInHoldStatements(t *testing.T) {
	h := newHoldHost(t)
	if _, err := releaseHold(9, "expired"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := releaseLapsed("", 10); err != nil {
		t.Fatal(err)
	}
	if _, err := retakeHold(9); err != nil {
		t.Fatal(err)
	}
	calls := h.dbCalls()
	if len(calls) != 3 {
		t.Fatalf("%d db calls, want 3", len(calls))
	}
	for i, c := range []struct{ prefix, frag string }{
		{"WITH o AS (UPDATE orders SET status = $2", "taken = sl.taken - x.n"},
		{"WITH o AS (UPDATE orders SET status = 'expired'", "taken = sl.taken - x.n"},
		{"WITH o AS (SELECT id, coupon_id, event_id FROM orders", "slots.taken + sw.n <= slots.capacity"},
	} {
		sql := calls[i].sql
		if !strings.HasPrefix(sql, c.prefix) {
			t.Errorf("statement %d starts %q", i, sql[:40])
		}
		if !strings.Contains(sql, "UPDATE slots") || !strings.Contains(sql, c.frag) {
			t.Errorf("statement %d lacks the slot branch %q", i, c.frag)
		}
	}
	for i := 0; i < 2; i++ {
		if !strings.Contains(calls[i].sql, "sum(places)") || !strings.Contains(calls[i].sql, "RETURNING type_id, slot_id, places") {
			t.Errorf("statement %d does not return slot_id and places", i)
		}
	}
	if !strings.Contains(calls[2].sql, "SET status = 'pending', expires_at") ||
		!strings.Contains(calls[2].sql, "s.status = 'open' AND s.starts_at > now()") {
		t.Error("retakeHold keeps its fragment and only re-takes an open time that has not started")
	}
}

// Real Postgres: a held slot cart gives its places back on release and expiry,
// and a late payment takes them again only while the time is open and has room.
func TestPGSlotHoldGiveBack(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "")
	d.sql(t, `INSERT INTO events (entity_id, name) VALUES ('e1', 'Walk');
INSERT INTO ticket_types (event_id, name, capacity, price_cents, seats_each) VALUES ('e1', 'Family', 1, 0, 2);
INSERT INTO slots (entity_id, starts_at, ends_at, capacity) VALUES ('e1', now() + interval '3 days', now() + interval '3 days 1 hour', 5);`)
	typeID, _ := strconv.ParseInt(d.sql(t, `SELECT id FROM ticket_types;`), 10, 64)
	slotID, _ := strconv.ParseInt(d.sql(t, `SELECT id FROM slots;`), 10, 64)
	d.install(t, `{}`)
	hold := func(qty int, code string) int64 {
		t.Helper()
		var codes []holdCode
		for i := 0; i < qty; i++ {
			codes = append(codes, holdCode{Type: typeID, Code: code + strconv.Itoa(i)})
		}
		res, err := holdSlot(holdIn{EventID: "e1", Buyer: orderIn{Name: "B", Email: "b@example.org"}, Codes: codes, Provider: "none", PayCode: "pay-" + code, SlotID: slotID,
			Q: quote{Lines: []cartLine{{Type: typeID, Name: "Family", Qty: qty, Unit: 0}}, Currency: "EUR"}})
		if err != nil || res.OrderID == nil {
			t.Fatalf("hold: %+v %v", res, err)
		}
		return *res.OrderID
	}
	taken := func(want string) {
		t.Helper()
		if got := d.sql(t, `SELECT taken FROM slots;`); got != want {
			t.Errorf("slot taken %s, want %s", got, want)
		}
	}
	id := hold(2, "a")
	taken("4")
	if done, err := releaseHold(id, "cancelled"); err != nil || !done {
		t.Fatalf("release: %v %v", done, err)
	}
	taken("0")

	id = hold(1, "b")
	taken("2")
	d.sql(t, `UPDATE orders SET expires_at = now() - interval '1 minute' WHERE id = `+strconv.FormatInt(id, 10)+`;`)
	if _, n, err := releaseLapsed("", 10); err != nil || n != 1 {
		t.Fatalf("expire: %d %v", n, err)
	}
	taken("0")

	// Late payment: the time has room, so the places are taken again.
	if done, err := retakeHold(id); err != nil || !done {
		t.Fatalf("retake: %v %v", done, err)
	}
	taken("2")
	if got := d.sql(t, `SELECT status FROM orders WHERE id = `+strconv.FormatInt(id, 10)+`;`); got != "pending" {
		t.Errorf("order %s, want pending", got)
	}
	// Released again, then the room is used by another cart: the re-take is refused.
	if done, err := releaseHold(id, "expired"); err != nil || !done {
		t.Fatalf("release: %v %v", done, err)
	}
	other := hold(2, "c")
	taken("4")
	if done, err := retakeHold(id); err != nil || done {
		t.Errorf("retake with no room: %v %v", done, err)
	}
	taken("4")
	// Not open any more: refused even with room.
	if done, err := releaseHold(other, "expired"); err != nil || !done {
		t.Fatalf("release: %v %v", done, err)
	}
	d.sql(t, `UPDATE slots SET status = 'closed';`)
	if done, err := retakeHold(id); err != nil || done {
		t.Errorf("retake of a closed time: %v %v", done, err)
	}
	d.sql(t, `UPDATE slots SET status = 'open', starts_at = now() - interval '1 hour', ends_at = now();`)
	if done, err := retakeHold(id); err != nil || done {
		t.Errorf("retake of a time that started: %v %v", done, err)
	}
	taken("0")
}

// slotRecorder records every db statement and answers each with one cell.
func slotRecorder(t *testing.T, answer string) *[]string {
	t.Helper()
	var sqls []string
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		sqls = append(sqls, sql)
		return jsonInto(`{"rows":[[`+answer+`]]}`, out)
	}
	return &sqls
}

// The owner's refund, the owner's cancel and the single-ticket cancel give
// slot places back through the same statements that give seats back.
func TestSlotGiveBackInOwnerPaths(t *testing.T) {
	sqls := slotRecorder(t, `{"status":"refunded","refunded_cents":10}`)
	if _, err := refundRows(1, 10, 0, true, `[]`, 0); err != nil {
		t.Fatal(err)
	}
	sqls2 := slotRecorder(t, `true`)
	if _, err := cancelPaidOrder(1, 0); err != nil {
		t.Fatal(err)
	}
	sqls3 := slotRecorder(t, `0`)
	cancelAttendee(1)
	for name, c := range map[string]struct {
		sql, prefix string
	}{
		"refund":   {(*sqls)[0], "WITH o AS (UPDATE orders SET refunded_cents"},
		"cancel":   {(*sqls2)[0], "WITH o AS (UPDATE orders SET status = 'cancelled'"},
		"attendee": {(*sqls3)[0], "WITH a AS (UPDATE attendees SET status = 'cancelled'"},
	} {
		if !strings.HasPrefix(c.sql, c.prefix) {
			t.Errorf("%s starts %q", name, c.sql[:30])
		}
		if !strings.Contains(c.sql, "UPDATE slots sl SET taken = sl.taken - ") || !strings.Contains(c.sql, "slot_id, places") {
			t.Errorf("%s lacks the slot branch", name)
		}
		if !strings.Contains(c.sql, "slot_id IS NULL") {
			t.Errorf("%s still counts slot tickets against the ticket type", name)
		}
	}
}

// A slot ticket answers 0: its places are back, and no waitlist is offered.
func TestCancelAttendeeOfSlotTicketPromotesNothing(t *testing.T) {
	sqls := slotRecorder(t, `0`)
	typeID, promoted, ok := cancelAttendee(5)
	if !ok || typeID != 0 || promoted != 0 {
		t.Fatalf("%d %d %v", typeID, promoted, ok)
	}
	if len(*sqls) != 1 {
		t.Errorf("%d statements, want only the cancel", len(*sqls))
	}
}
