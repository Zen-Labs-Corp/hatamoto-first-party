package main

import (
	"fmt"
	"testing"
)

// Real Postgres: open holds of other addresses are neither orders of a new
// buyer nor part of the hourly count they are judged by.
func TestPGBurstOfOthersPendingDoesNotCountForANewBuyer(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	d.sql(t, `INSERT INTO orders (event_id, name, email, status, expires_at)
SELECT 'e-slot', 'Burst', 'burst' || i || '@example.net', 'pending', now() + interval '5 minutes' FROM generate_series(1, 179) AS i;`)
	c, err := countEvent("e-slot", "buyer@example.org")
	if err != nil || c.Hour != 0 || c.PendingByEmail != 0 {
		t.Fatalf("%+v %v", c, err)
	}
	// the same address still sees its own open hold
	f.hold(t, "buyer", item{"adult", 1})
	if c, err = countEvent("e-slot", "buyer@example.org"); err != nil || c.Hour != 1 || c.PendingByEmail != 1 {
		t.Errorf("own hold: %+v %v", c, err)
	}
}

// Real Postgres: holds of one place by different addresses are taken until they
// reach half of a time of 8, then the next one is refused with slot_full.
func TestPGHoldShareAtCapacityEight(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	for i := 0; i < 4; i++ {
		f.hold(t, fmt.Sprintf("guest%d", i), item{"adult", 1})
	}
	res, err := holdSlot(f.cart(f.slotID, "guest4", "stripe", item{"adult", 1}))
	if err != nil || res.OrderID != nil || !res.SlotFull || res.SlotClosed || res.Party {
		t.Fatalf("fifth hold: %+v %v", res, err)
	}
	f.taken(t, 4) // 4 places are left
}

// Real Postgres: a hold lasts the minutes it is given, bound as a parameter.
func TestPGHoldLastsHoldMinutes(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	for _, mins := range []int{5, 12} {
		in := f.cart(f.slotID, fmt.Sprintf("guest%d", mins), "stripe", item{"adult", 1})
		in.HoldMinutes = mins
		res, err := holdSlot(in)
		if err != nil || res.OrderID == nil {
			t.Fatalf("%d: %+v %v", mins, res, err)
		}
		got := atoi(t, d.sql(t, fmt.Sprintf(`SELECT round(extract(epoch FROM expires_at - created_at) / 60)::int FROM orders WHERE id = %d;`, *res.OrderID)))
		if got != mins {
			t.Errorf("hold of %d minutes lasts %d", mins, got)
		}
	}
}
