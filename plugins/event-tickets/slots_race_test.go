package main

import (
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"
)

// typeSpec is a ticket type of the slot fixture.
type typeSpec struct {
	name      string
	price     int64
	seatsEach int
	whole     bool
}

var (
	adultType   = typeSpec{"adult", 1000, 1, false}
	familyType  = typeSpec{"family", 3000, 4, false}
	privateType = typeSpec{"private", 29000, 1, true}
)

// slotFix is one entry with a schedule, ticket types and a bookable time.
type slotFix struct {
	d      *pgDB
	slotID int64
	types  map[string]typeSpec
	ids    map[string]int64
	extra  int
}

func (d *pgDB) id(t *testing.T, stmt string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(d.sql(t, stmt), 10, 64)
	if err != nil {
		t.Fatalf("%s: %v", stmt, err)
	}
	return n
}

// slotFixture inserts entry e-slot, a schedule (notice 0, party 1 to the
// default 10), the given types and one time two days ahead.
func slotFixture(t *testing.T, d *pgDB, capacity int, types ...typeSpec) *slotFix {
	t.Helper()
	d.applyMigrations(t, "")
	d.sql(t, `INSERT INTO events (entity_id, name) VALUES ('e-slot', 'Walk');
INSERT INTO schedules (entity_id, starts_on, weekdays, times, duration_minutes, capacity, time_zone, notice_hours, min_party, max_party)
VALUES ('e-slot', current_date, '{1,2,3,4,5,6,7}', '[{"at":"18:00"}]', 90, 8, 'UTC', 0, 1, NULL);`)
	f := &slotFix{d: d, types: map[string]typeSpec{}, ids: map[string]int64{}}
	for _, ts := range types {
		f.types[ts.name] = ts
		f.ids[ts.name] = d.id(t, fmt.Sprintf(`INSERT INTO ticket_types (event_id, name, capacity, price_cents, seats_each, whole_slot)
VALUES ('e-slot', '%s', 1000, %d, %d, %t) RETURNING id;`, ts.name, ts.price, ts.seatsEach, ts.whole))
	}
	f.slotID = f.newSlot(t, capacity, 2)
	d.install(t, `{}`)
	return f
}

// newSlot adds a time days ahead (each call a different hour) and returns its id.
func (f *slotFix) newSlot(t *testing.T, capacity, days int) int64 {
	t.Helper()
	f.extra++
	return f.d.id(t, fmt.Sprintf(`INSERT INTO slots (entity_id, schedule_id, starts_at, ends_at, capacity)
VALUES ('e-slot', (SELECT min(id) FROM schedules), now() + interval '%d days' + interval '%d minutes', now() + interval '%d days 3 hours' + interval '%d minutes', %d) RETURNING id;`,
		days, f.extra, days, f.extra, capacity))
}

type item struct {
	typ string
	qty int
}

// cart is the hold input for who's tickets on the fixture's time.
func (f *slotFix) cart(slot int64, who, provider string, items ...item) holdIn {
	var q quote
	var codes []holdCode
	for _, it := range items {
		ts := f.types[it.typ]
		q.Lines = append(q.Lines, cartLine{Type: f.ids[it.typ], Name: it.typ, Qty: it.qty, Unit: ts.price})
		q.Subtotal += ts.price * int64(it.qty)
		for i := 0; i < it.qty; i++ {
			codes = append(codes, holdCode{Type: f.ids[it.typ], Code: fmt.Sprintf("%s-%s-%d", who, it.typ, i)})
		}
	}
	q.Total, q.Currency = q.Subtotal, "EUR"
	return holdIn{EventID: "e-slot", Buyer: orderIn{Name: who, Email: who + "@example.org"}, Q: q, Codes: codes,
		Provider: provider, PayCode: "pay-" + who, SlotID: slot}
}

func (f *slotFix) hold(t *testing.T, who string, items ...item) int64 {
	t.Helper()
	res, err := holdSlot(f.cart(f.slotID, who, "stripe", items...))
	if err != nil || res.OrderID == nil {
		t.Fatalf("hold %s: %+v %v", who, res, err)
	}
	return *res.OrderID
}

// taken checks slots.taken against want and against the places of live tickets.
func (f *slotFix) taken(t *testing.T, want int) {
	t.Helper()
	got := atoi(t, f.d.sql(t, fmt.Sprintf(`SELECT taken FROM slots WHERE id = %d;`, f.slotID)))
	live := atoi(t, f.d.sql(t, fmt.Sprintf(`SELECT coalesce(sum(places), 0) FROM attendees WHERE slot_id = %d AND status IN ('pending', 'active');`, f.slotID)))
	if got != want || live != want {
		t.Errorf("slot taken %d, places of live tickets %d, want %d", got, live, want)
	}
}

// captureHold records the statement and arguments holdSlot sends, no database.
func captureHold(t *testing.T, h holdIn) (string, []any) {
	t.Helper()
	orig := callHost
	defer func() { callHost = orig }()
	var sql string
	var args []any
	callHost = func(fn string, a, out any) error {
		m, _ := a.(map[string]any)
		sql, _ = m["sql"].(string)
		args, _ = m["args"].([]any)
		return jsonInto(`{"rows":[[{"order_id":null,"full":[],"changed":[]}]]}`, out)
	}
	if _, err := holdSlot(h); err != nil {
		t.Fatal(err)
	}
	return sql, args
}

type holdOut struct {
	res holdResult
	err error
}

// raceBehindLock holds A's statement open in a session, starts B, waits until
// B is queued on the slot row, then ends A with end and returns B's answer.
func (f *slotFix) raceBehindLock(t *testing.T, a, b holdIn, end func(*pgSession, *testing.T)) holdOut {
	t.Helper()
	sql, args := captureHold(t, a)
	s := f.d.session(t)
	s.begin(t)
	s.execCaptured(t, sql, args...)
	out := make(chan holdOut, 1)
	go func() {
		res, err := holdSlot(b)
		out <- holdOut{res, err}
	}()
	deadline := time.Now().Add(1500 * time.Millisecond)
	for f.d.lockWaiters(t) != 1 {
		if time.Now().After(deadline) {
			s.rollback(t)
			t.Fatal("B never waited on the slot row")
		}
		time.Sleep(20 * time.Millisecond)
	}
	end(s, t)
	select {
	case r := <-out:
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("B did not finish")
	}
	return holdOut{}
}

// A holds the last place in an open transaction, B waits on the row, then A
// commits: B re-checks and is refused. When A rolls back, B takes the place.
func TestPGRaceLastPlace(t *testing.T) {
	for _, provider := range []string{"stripe", "paypal"} {
		t.Run(provider, func(t *testing.T) {
			f := slotFixture(t, needPG(t), 1, adultType)
			a := f.cart(f.slotID, "a", provider, item{"adult", 1})
			b := f.cart(f.slotID, "b", provider, item{"adult", 1})
			r := f.raceBehindLock(t, a, b, func(s *pgSession, t *testing.T) { s.commit(t) })
			if r.err != nil || r.res.OrderID != nil || !r.res.SlotFull {
				t.Fatalf("B: %+v %v", r.res, r.err)
			}
			f.taken(t, 1)
			if n := atoi(t, f.d.sql(t, `SELECT count(*) FROM orders WHERE status = 'pending' AND slot_id IS NOT NULL;`)); n != 1 {
				t.Errorf("%d pending slot orders, want 1", n)
			}
		})
		t.Run(provider+" rollback", func(t *testing.T) {
			f := slotFixture(t, needPG(t), 1, adultType)
			a := f.cart(f.slotID, "a", provider, item{"adult", 1})
			b := f.cart(f.slotID, "b", provider, item{"adult", 1})
			r := f.raceBehindLock(t, a, b, func(s *pgSession, t *testing.T) { s.rollback(t) })
			if r.err != nil || r.res.OrderID == nil || r.res.SlotFull {
				t.Fatalf("B: %+v %v", r.res, r.err)
			}
			f.taken(t, 1)
			if got := f.d.sql(t, `SELECT name FROM orders;`); got != "b" {
				t.Errorf("the order is %q, want b's", got)
			}
		})
	}
}

// race runs one hold per cart behind a start barrier and counts the winners.
func race(carts []holdIn) (wins int, errs []error) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	start := make(chan struct{})
	for _, c := range carts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res, err := holdSlot(c)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
			} else if res.OrderID != nil {
				wins++
			}
		}()
	}
	close(start)
	wg.Wait()
	return wins, errs
}

func TestPGRaceConcurrent(t *testing.T) {
	t.Run("one place, twelve buyers", func(t *testing.T) {
		f := slotFixture(t, needPG(t), 1, adultType)
		var carts []holdIn
		for i := 0; i < 12; i++ {
			carts = append(carts, f.cart(f.slotID, "b"+strconv.Itoa(i), "stripe", item{"adult", 1}))
		}
		wins, errs := race(carts)
		if wins != 1 || len(errs) != 0 {
			t.Errorf("%d winners, errors %v", wins, errs)
		}
		f.taken(t, 1)
	})
	t.Run("a family of four on six places, three buyers", func(t *testing.T) {
		f := slotFixture(t, needPG(t), 6, familyType)
		var carts []holdIn
		for i := 0; i < 3; i++ {
			carts = append(carts, f.cart(f.slotID, "b"+strconv.Itoa(i), "stripe", item{"family", 1}))
		}
		wins, errs := race(carts)
		if wins != 1 || len(errs) != 0 {
			t.Errorf("%d winners, errors %v", wins, errs)
		}
		f.taken(t, 4)
	})
}

func TestPGRaceWholeSlot(t *testing.T) {
	t.Run("whole first, then one place", func(t *testing.T) {
		f := slotFixture(t, needPG(t), 4, adultType, privateType)
		f.hold(t, "w", item{"private", 1})
		res, err := holdSlot(f.cart(f.slotID, "s", "stripe", item{"adult", 1}))
		if err != nil || res.OrderID != nil || !res.SlotFull || res.Party {
			t.Errorf("%+v %v", res, err)
		}
		f.taken(t, 4)
	})
	t.Run("one place, then whole", func(t *testing.T) {
		f := slotFixture(t, needPG(t), 4, adultType, privateType)
		f.hold(t, "s", item{"adult", 1})
		res, err := holdSlot(f.cart(f.slotID, "w", "stripe", item{"private", 1}))
		if err != nil || res.OrderID != nil || !res.SlotFull || res.Party {
			t.Errorf("%+v %v", res, err)
		}
		f.taken(t, 1)
	})
	t.Run("whole refused after that place is paid", func(t *testing.T) {
		f := slotFixture(t, needPG(t), 4, adultType, privateType)
		id := f.hold(t, "s", item{"adult", 1})
		if ok, err := payOrder(id, "stripe", "pi_1", 1000, "EUR"); err != nil || !ok {
			t.Fatalf("pay: %v %v", ok, err)
		}
		res, err := holdSlot(f.cart(f.slotID, "w", "stripe", item{"private", 1}))
		if err != nil || res.OrderID != nil || !res.SlotFull {
			t.Errorf("%+v %v", res, err)
		}
		f.taken(t, 1)
	})
	t.Run("ten rounds, one order each", func(t *testing.T) {
		f := slotFixture(t, needPG(t), 4, adultType, privateType)
		for i := 0; i < 10; i++ {
			slot := f.newSlot(t, 4, 3)
			wins, errs := race([]holdIn{
				f.cart(slot, "w"+strconv.Itoa(i), "stripe", item{"private", 1}),
				f.cart(slot, "s"+strconv.Itoa(i), "stripe", item{"adult", 1}),
			})
			if wins != 1 || len(errs) != 0 {
				t.Errorf("round %d: %d winners, errors %v", i, wins, errs)
			}
			if n := atoi(t, f.d.sql(t, fmt.Sprintf(`SELECT count(*) FROM orders WHERE slot_id = %d;`, slot))); n != 1 {
				t.Errorf("round %d: %d orders", i, n)
			}
		}
	})
}

// The slot rules: party limits count tickets, not places, and a time further
// out than the window is not for sale.
func TestPGSlotRules(t *testing.T) {
	// Capacity 30, not 20: the share of unpaid holds is half the time
	// (greatest(1, capacity / 2)); 30 keeps it clear of the 12 places held below.
	f := slotFixture(t, needPG(t), 30, adultType, familyType)
	f.d.sql(t, `UPDATE schedules SET max_party = 3;`)
	if res, err := holdSlot(f.cart(f.slotID, "fam", "stripe", item{"family", 3})); err != nil || res.OrderID == nil {
		t.Errorf("3 family tickets (12 places) with max_party 3: %+v %v", res, err)
	}
	f.taken(t, 12)

	f.d.sql(t, `UPDATE schedules SET max_party = NULL;`)
	res, err := holdSlot(f.cart(f.slotID, "many", "stripe", item{"adult", 11}))
	if err != nil || res.OrderID != nil || !res.Party {
		t.Errorf("11 tickets with the default cap of 10: %+v %v", res, err)
	}

	f.d.sql(t, `UPDATE schedules SET min_party = 2;`)
	res, err = holdSlot(f.cart(f.slotID, "one", "stripe", item{"family", 1}))
	if err != nil || res.OrderID != nil || !res.Party {
		t.Errorf("1 ticket (4 places) with min_party 2: %+v %v", res, err)
	}
	f.taken(t, 12)

	f.d.sql(t, `UPDATE schedules SET min_party = 1;`)
	far := f.newSlot(t, 30, 10)
	h := f.cart(far, "far", "stripe", item{"adult", 1})
	h.WindowDays = 5
	res, err = holdSlot(h)
	if err != nil || res.OrderID != nil || !res.SlotClosed {
		t.Errorf("a time in 10 days with a window of 5: %+v %v", res, err)
	}
	h.WindowDays = 20
	if res, err = holdSlot(h); err != nil || res.OrderID == nil {
		t.Errorf("a time in 10 days with a window of 20: %+v %v", res, err)
	}
}

// Every way an order lets go of its places leaves taken equal to the places of
// the live tickets, and never touches the ticket type counter.
func TestPGSlotGiveBack(t *testing.T) {
	f := slotFixture(t, needPG(t), 8, adultType, familyType)
	fam := item{"family", 1}
	typeTaken := func() {
		t.Helper()
		if got := f.d.sql(t, `SELECT coalesce(sum(taken), 0) FROM ticket_types;`); got != "0" {
			t.Errorf("a ticket type counter moved: %s", got)
		}
	}
	idStr := func(id int64) string { return strconv.FormatInt(id, 10) }

	id := f.hold(t, "a", fam)
	f.taken(t, 4)
	if ok, err := releaseHold(id, "cancelled"); err != nil || !ok {
		t.Fatalf("release: %v %v", ok, err)
	}
	f.taken(t, 0)

	id = f.hold(t, "b", fam)
	f.d.sql(t, `UPDATE orders SET expires_at = now() - interval '1 minute' WHERE id = `+idStr(id)+`;`)
	if _, n, err := releaseLapsed("", 10); err != nil || n != 1 {
		t.Fatalf("expire: %d %v", n, err)
	}
	f.taken(t, 0)

	if ok, err := retakeHold(id); err != nil || !ok {
		t.Fatalf("retake: %v %v", ok, err)
	}
	f.taken(t, 4)
	if ok, err := releaseHold(id, "expired"); err != nil || !ok {
		t.Fatalf("release: %v %v", ok, err)
	}
	// x pays first: a second hold is refused while others' holds are at the
	// share (half of 8), a paid order is not a hold.
	x := f.hold(t, "x", fam)
	if ok, err := payOrder(x, "stripe", "pi_x", 3000, "EUR"); err != nil || !ok {
		t.Fatalf("pay: %v %v", ok, err)
	}
	y := f.hold(t, "y", fam)
	f.taken(t, 8)
	if ok, err := retakeHold(id); err != nil || ok {
		t.Errorf("retake with the time full: %v %v", ok, err)
	}
	f.taken(t, 8)
	if ok, err := releaseHold(y, "cancelled"); err != nil || !ok {
		t.Fatalf("release: %v %v", ok, err)
	}
	if res, err := refundRows(x, 3000, 0, true, `[]`, 0); err != nil || res == nil || res.Status != "refunded" {
		t.Fatalf("refund: %+v %v", res, err)
	}
	f.taken(t, 0)

	id = f.hold(t, "c", fam)
	if ok, err := payOrder(id, "stripe", "pi_c", 3000, "EUR"); err != nil || !ok {
		t.Fatalf("pay: %v %v", ok, err)
	}
	f.taken(t, 4)
	if res, err := refundRows(id, 3000, 0, true, `[]`, 0); err != nil || res == nil || res.Status != "refunded" {
		t.Fatalf("refund: %+v %v", res, err)
	}
	f.taken(t, 0)

	id = f.hold(t, "d", fam)
	if ok, err := payOrder(id, "stripe", "pi_d", 3000, "EUR"); err != nil || !ok {
		t.Fatalf("pay: %v %v", ok, err)
	}
	if ok, err := cancelPaidOrder(id, 0); err != nil || !ok {
		t.Fatalf("cancel: %v %v", ok, err)
	}
	f.taken(t, 0)

	id = f.hold(t, "e", item{"family", 2})
	if ok, err := payOrder(id, "stripe", "pi_e", 6000, "EUR"); err != nil || !ok {
		t.Fatalf("pay: %v %v", ok, err)
	}
	f.taken(t, 8)
	att := f.d.id(t, `SELECT min(id) FROM attendees WHERE order_id = `+idStr(id)+`;`)
	if tid, promoted, ok := cancelAttendee(att); !ok || tid != 0 || promoted != 0 {
		t.Fatalf("cancel ticket: %d %d %v", tid, promoted, ok)
	}
	f.taken(t, 4)
	typeTaken()

	// A slot order whose time is still ahead is kept, however old it is.
	f.d.sql(t, `UPDATE orders SET created_at = now() - interval '2 years';`)
	anonymise(1, func() bool { return false })
	if n := atoi(t, f.d.sql(t, `SELECT count(*) FROM orders WHERE anonymised_at IS NOT NULL;`)); n != 0 {
		t.Errorf("%d orders of a future time were anonymised", n)
	}
	f.d.sql(t, `UPDATE slots SET starts_at = now() - interval '3 months', ends_at = now() - interval '3 months' + interval '1 hour';`)
	anonymise(1, func() bool { return false })
	if n := atoi(t, f.d.sql(t, `SELECT count(*) FROM orders WHERE anonymised_at IS NULL;`)); n != 0 {
		t.Errorf("%d orders of a time long past were kept", n)
	}
}
