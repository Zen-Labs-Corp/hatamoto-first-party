package main

import (
	"fmt"
	"strconv"
	"sync"
	"testing"
)

// lim is the default limits (2 holds and 8 places per connection, 6 and 24 per
// network) for fixed keys.
func lim(addr, net string) []clientLimit {
	return []clientLimit{
		{"addr", fmt.Sprintf("%032s", addr), 2, 8},
		{"net", fmt.Sprintf("%032s", net), 6, 24},
	}
}

// clientHold is one hold of qty adult places behind the limits.
func (f *slotFix) clientHold(limits []clientLimit, slot int64, who string, qty int) (holdResult, bool, error) {
	return holdSlotForClient(limits, f.cart(slot, who, "stripe", item{"adult", qty}), qty)
}

func orderCount(t *testing.T, d *pgDB) int {
	t.Helper()
	return atoi(t, d.sql(t, `SELECT count(*) FROM orders;`))
}

// Real Postgres: ten parallel full-size checkouts of one connection on ten
// times hold one time and are refused for the rest.
func TestPGConnectionBurstIsCapped(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	slots := []int64{f.slotID}
	for i := 0; i < 9; i++ {
		slots = append(slots, f.newSlot(t, 8, 2+i))
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	held, capped := 0, 0
	start := make(chan struct{})
	for i, s := range slots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res, c, err := f.clientHold(lim("a1", "n1"), s, "burst"+strconv.Itoa(i), 8)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err != nil:
				t.Errorf("hold %d: %v", i, err)
			case c:
				capped++
			case res.OrderID != nil:
				held++
			}
		}()
	}
	close(start)
	wg.Wait()
	if held != 1 || capped != 9 {
		t.Errorf("held %d, capped %d, want 1 and 9", held, capped)
	}
	if n := orderCount(t, d); n != 1 {
		t.Errorf("%d orders, want 1", n)
	}
	if got := d.sql(t, `SELECT coalesce(sum(taken), 0) FROM slots;`); got != "8" {
		t.Errorf("taken over all times %s, want 8", got)
	}
}

// Real Postgres: one connection holding part of a time and bursting on others
// does not stop another connection from booking either.
func TestPGSecondConnectionStillBooks(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	burst := []int64{f.newSlot(t, 8, 3), f.newSlot(t, 8, 4), f.newSlot(t, 8, 5)}
	one := lim("a1", "n1")
	if _, c, err := f.clientHold(one, f.slotID, "first", 3); err != nil || c {
		t.Fatalf("first hold: capped %v, %v", c, err)
	}
	for i, s := range burst {
		if _, c, err := f.clientHold(one, s, "burst"+strconv.Itoa(i), 8); err != nil || !c {
			t.Fatalf("burst %d: capped %v, %v", i, c, err)
		}
	}
	two := lim("a2", "n2")
	if res, c, err := f.clientHold(two, f.slotID, "second", 4); err != nil || c || res.OrderID == nil {
		t.Errorf("second connection on the shared time: %+v %v %v", res, c, err)
	}
	if res, c, err := f.clientHold(lim("a3", "n3"), burst[0], "third-burst", 8); err != nil || c || res.OrderID == nil {
		t.Errorf("another connection on a burst target: %+v %v %v", res, c, err)
	}
}

// Real Postgres: the network limit counts every connection behind it.
func TestPGNetworkCap(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	slots := []int64{f.slotID}
	for i := 0; i < 6; i++ {
		slots = append(slots, f.newSlot(t, 8, 3+i))
	}
	for i, s := range slots {
		res, c, err := f.clientHold(lim("addr"+strconv.Itoa(i), "shared"), s, "g"+strconv.Itoa(i), 1)
		if err != nil {
			t.Fatal(err)
		}
		if i < 6 && (c || res.OrderID == nil) {
			t.Errorf("hold %d refused: %+v %v", i, res, c)
		}
		if i == 6 && !c {
			t.Errorf("seventh hold of one network was not refused: %+v", res)
		}
	}
	if n := orderCount(t, d); n != 6 {
		t.Errorf("%d orders, want 6", n)
	}
}

// Real Postgres: the first hold of a connection is never refused for its size,
// and the second is judged against the places already held.
func TestPGFirstHoldNotRefusedBySize(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 12, adultType)
	other := f.newSlot(t, 8, 3)
	l := lim("a1", "n1")
	if res, c, err := f.clientHold(l, f.slotID, "big", 10); err != nil || c || res.OrderID == nil {
		t.Fatalf("first hold of 10 places: %+v %v %v", res, c, err)
	}
	if _, c, err := f.clientHold(l, other, "more", 1); err != nil || !c {
		t.Errorf("second hold over the place cap: capped %v, %v", c, err)
	}
}

// Real Postgres: a paid, a cancelled and a run-out order stop counting.
func TestPGLeaseEndsWithTheOrder(t *testing.T) {
	for name, end := range map[string]string{
		"paid":      `UPDATE orders SET status = 'paid';`,
		"cancelled": `UPDATE orders SET status = 'cancelled';`,
		"expired": `UPDATE hold_clients SET leases = (SELECT jsonb_agg(jsonb_set(e, '{u}', to_jsonb(now() - interval '1 minute')))
FROM jsonb_array_elements(leases) e);`,
	} {
		t.Run(name, func(t *testing.T) {
			d := needPG(t)
			f := slotFixture(t, d, 8, adultType)
			other := f.newSlot(t, 8, 3)
			l := lim("a1", "n1")
			if res, c, err := f.clientHold(l, f.slotID, "one", 8); err != nil || c || res.OrderID == nil {
				t.Fatalf("first hold: %+v %v %v", res, c, err)
			}
			if _, c, err := f.clientHold(l, other, "two", 8); err != nil || !c {
				t.Fatalf("second hold while the first is open: capped %v, %v", c, err)
			}
			d.sql(t, end)
			if res, c, err := f.clientHold(l, other, "three", 8); err != nil || c || res.OrderID == nil {
				t.Errorf("hold after the first ended: %+v %v %v", res, c, err)
			}
		})
	}
}

// Real Postgres: a hold that is refused after the claim leaves no lease.
func TestPGRefusedHoldLeavesNoLease(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	d.sql(t, `UPDATE slots SET status = 'closed';`)
	res, c, err := f.clientHold(lim("a1", "n1"), f.slotID, "late", 2)
	if err != nil || c || res.OrderID != nil || !res.SlotClosed {
		t.Fatalf("%+v %v %v", res, c, err)
	}
	if got := d.sql(t, `SELECT coalesce(sum(jsonb_array_length(leases)), 0) FROM hold_clients;`); got != "0" {
		t.Errorf("%s leases left after a refused hold", got)
	}
}
