package main

import (
	"strconv"
	"strings"
	"testing"
)

func slotHoldCart() holdIn {
	return holdIn{
		EventID: "e1", Buyer: orderIn{Name: "Ana", Email: "ana@example.com"},
		Q:        quote{Lines: []cartLine{{Type: 5, Name: "Adult", Qty: 2, Unit: 1000}}, Subtotal: 2000, Total: 2000, Currency: "USD"},
		Codes:    []holdCode{{Type: 5, Code: "c1"}, {Type: 5, Code: "c2"}},
		Provider: "stripe", PayCode: "paycode", SlotID: 9,
	}
}

func TestHoldSlotIsOneGuardedStatement(t *testing.T) {
	h := newHoldHost(t)
	res, err := holdSlot(slotHoldCart())
	if err != nil || res.OrderID == nil || *res.OrderID != 77 {
		t.Fatalf("%+v %v", res, err)
	}
	calls := h.dbCalls()
	if len(calls) != 1 {
		t.Fatalf("%d db calls, want 1", len(calls))
	}
	c := calls[0]
	if len(c.args) != 19 || c.args[16] != int64(9) || c.args[17] != 180 || c.args[18] != 5 {
		t.Errorf("args %v", c.args)
	}
	for _, want := range []string{
		"FOR UPDATE OF s",
		"slots.taken + p.places <= slots.capacity",
		"p.tickets BETWEEN sl.min_party AND sl.max_party",
		"coalesce(sc.max_party, 10)",
		"make_interval(days => $18::int)",
		"INSERT INTO attendees (order_id, event_id, type_id, code, status, slot_id, places)",
		"make_interval(mins => $19::int)",
		"(t.on_sale AND " + saleOpenSQL("t") + ") AS on_sale",
	} {
		if !strings.Contains(c.sql, want) {
			t.Errorf("sql lacks %q", want)
		}
	}
	if strings.Contains(c.sql, "UPDATE ticket_types") {
		t.Error("a slot cart must not change a type counter")
	}
}

func TestHoldSlotBindsHoldMinutes(t *testing.T) {
	h := newHoldHost(t)
	in := slotHoldCart()
	in.HoldMinutes = 12
	if _, err := holdSlot(in); err != nil {
		t.Fatal(err)
	}
	if c := h.dbCalls()[0]; c.args[18] != 12 || strings.Contains(c.sql, "now() + interval") {
		t.Errorf("args %v", c.args)
	}
}

func TestHoldSlotWindowAndDecoding(t *testing.T) {
	h := newHoldHost(t)
	h.hold = `{"order_id":null,"full":null,"changed":null,"coupon_gone":false,"slot_full":true,"slot_closed":true,"party":true}`
	in := slotHoldCart()
	in.WindowDays = 30
	res, err := holdSlot(in)
	if err != nil || res.OrderID != nil || !res.SlotFull || !res.SlotClosed || !res.Party || res.Full == nil || res.Changed == nil {
		t.Fatalf("%+v %v", res, err)
	}
	if got := h.dbCalls()[0].args[17]; got != 30 {
		t.Errorf("window arg %v, want 30", got)
	}
}

func TestHoldSlotNeedsASlotAndNoSeats(t *testing.T) {
	h := newHoldHost(t)
	in := slotHoldCart()
	in.SlotID = 0
	if _, err := holdSlot(in); err == nil {
		t.Error("no slot must fail")
	}
	in = slotHoldCart()
	in.HoldCode = "hc"
	if _, err := holdSlot(in); err == nil {
		t.Error("a seat hold code must fail")
	}
	if len(h.calls) != 0 {
		t.Errorf("%d host calls, want none", len(h.calls))
	}
}

func TestHoldCartKnowsNothingOfSlots(t *testing.T) {
	h := newHoldHost(t)
	if _, err := holdCart(threeTypeCart()); err != nil {
		t.Fatal(err)
	}
	if sql := h.dbCalls()[0].sql; strings.Contains(sql, "slot") {
		t.Error("holdCart sql mentions slots")
	}
}

// Real Postgres: the places of a slot cart come from the slot row only.
func TestPGHoldSlot(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "")
	d.sql(t, `INSERT INTO events (entity_id, name) VALUES ('e1', 'Walk');
INSERT INTO ticket_types (event_id, name, capacity, price_cents, seats_each) VALUES ('e1', 'Family', 1, 0, 2);
INSERT INTO slots (entity_id, starts_at, ends_at, capacity) VALUES ('e1', now() + interval '3 days', now() + interval '3 days 1 hour', 5);`)
	typeID, _ := strconv.ParseInt(d.sql(t, `SELECT id FROM ticket_types;`), 10, 64)
	slotID, _ := strconv.ParseInt(d.sql(t, `SELECT id FROM slots;`), 10, 64)
	d.install(t, `{}`)
	cart := func(qty int, code string) holdIn {
		var codes []holdCode
		for i := 0; i < qty; i++ {
			codes = append(codes, holdCode{Type: typeID, Code: code + strconv.Itoa(i)})
		}
		return holdIn{EventID: "e1", Buyer: orderIn{Name: "B", Email: "b@example.org"}, Codes: codes, Provider: "none", SlotID: slotID,
			Q: quote{Lines: []cartLine{{Type: typeID, Name: "Family", Qty: qty, Unit: 0}}, Currency: "EUR"}}
	}
	res, err := holdSlot(cart(2, "a")) // 4 places of 5, although the type capacity is 1
	if err != nil || res.OrderID == nil {
		t.Fatalf("%+v %v", res, err)
	}
	res, err = holdSlot(cart(1, "b")) // 2 more do not fit
	if err != nil || res.OrderID != nil || !res.SlotFull || res.SlotClosed || res.Party {
		t.Fatalf("%+v %v", res, err)
	}
	if got := d.sql(t, `SELECT taken FROM slots;`); got != "4" {
		t.Errorf("slot taken %s, want 4", got)
	}
	if got := d.sql(t, `SELECT taken FROM ticket_types;`); got != "0" {
		t.Errorf("type taken %s, want 0", got)
	}
	if got := d.sql(t, `SELECT sum(places) || '/' || count(*) FROM attendees WHERE slot_id IS NOT NULL;`); got != "4/2" {
		t.Errorf("attendees %s, want 4/2", got)
	}
	if got := d.sql(t, `SELECT count(*) FROM orders WHERE slot_id IS NOT NULL;`); got != "1" {
		t.Errorf("orders %s, want 1", got)
	}
}

// Real Postgres: a refusal because unpaid holds would pass the hold share of
// the slot is reported as slot_full, never as a result with no reason.
func TestPGHoldShareRefusalHasReason(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 40, adultType) // share: greatest(1, 40/2) = 20 places held
	f.hold(t, "a", item{"adult", 10})
	f.hold(t, "b", item{"adult", 10})
	res, err := holdSlot(f.cart(f.slotID, "c", "stripe", item{"adult", 1})) // 21 held, 19 places left
	if err != nil || res.OrderID != nil || !res.SlotFull || res.SlotClosed || res.Party {
		t.Fatalf("%+v %v", res, err)
	}
	f.taken(t, 20)
}

// Real Postgres: 12 places on an empty time of 14 are held (the share cap
// looks at other people's holds, not at the cart's own size).
func TestPGHoldShareIgnoresOwnSize(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 14, familyType)
	res, err := holdSlot(f.cart(f.slotID, "a", "stripe", item{"family", 3}))
	if err != nil || res.OrderID == nil || res.SlotFull {
		t.Fatalf("%+v %v", res, err)
	}
	f.taken(t, 12)
}
