package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The guest's cancel and move on a real database: one refund however many
// callers race, a full time refuses a move without changing anything, and
// crossing moves do not deadlock.

// manageSettingsJSON opens the online window up to one hour before the start.
const manageSettingsJSON = `,"cancel_hours":"1"`

// manageToken gives order id a known manage token and returns it. The test
// token is 64 hex characters made from n.
func (f *slotFix) manageToken(t *testing.T, id int64, n int) string {
	t.Helper()
	tok := strings.Repeat(fmt.Sprintf("%02x", n), 32)
	f.d.sql(t, fmt.Sprintf(`UPDATE orders SET manage_hash = '%s' WHERE id = %d;`, manageHash(tok), id))
	return tok
}

// confirmValue is a signed confirm value for tok, issued ten seconds ago.
func confirmValue(t *testing.T, action, tok, arg string) string {
	t.Helper()
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	return manageSig(key, action, manageHash(tok), arg, now().Add(-10*time.Second))
}

func (f *slotFix) paidOrder(t *testing.T, slot int64, who, provider, ref string, items ...item) int64 {
	t.Helper()
	res, err := holdSlot(f.cart(slot, who, provider, items...))
	if err != nil || res.OrderID == nil {
		t.Fatalf("hold %s: %+v %v", who, res, err)
	}
	var total int64
	for _, it := range items {
		total += f.types[it.typ].price * int64(it.qty)
	}
	if ok, err := payOrder(*res.OrderID, provider, ref, total, "EUR"); err != nil || !ok {
		t.Fatalf("pay %s: %v %v", who, ok, err)
	}
	return *res.OrderID
}

// onSlot is f looking at another time.
func (f *slotFix) onSlot(slot int64) *slotFix {
	g := *f
	g.slotID = slot
	return &g
}

func (f *slotFix) slotOf(t *testing.T, order int64) int64 {
	t.Helper()
	return f.d.id(t, fmt.Sprintf(`SELECT slot_id FROM orders WHERE id = %d;`, order))
}

type manageAnswer struct {
	status int
	body   string
}

// serveMany runs every call behind a start barrier.
func serveMany(calls []func() manageAnswer) []manageAnswer {
	out := make([]manageAnswer, len(calls))
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, c := range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			out[i] = c()
		}()
	}
	close(start)
	wg.Wait()
	return out
}

func serveManageAnswer(tok string, q map[string][]string) manageAnswer {
	r := serveManage(tok, q, true)
	return manageAnswer{r.Status, r.Body}
}

func TestPGManageCancelRefundsOnce(t *testing.T) {
	for _, provider := range []string{"stripe", "paypal"} {
		t.Run(provider, func(t *testing.T) {
			f := slotFixture(t, needPG(t), 8, adultType)
			calls := stubProvidersWith(t, f.d, manageSettingsJSON)
			order := f.paidOrder(t, f.slotID, "g", provider, "ref-1", item{"adult", 2})
			tok := f.manageToken(t, order, 1)
			f.taken(t, 2)
			sig := confirmValue(t, "cancel", tok, "")
			var cs []func() manageAnswer
			for i := 0; i < 8; i++ {
				cs = append(cs, func() manageAnswer { return serveManageAnswer(tok, map[string][]string{"cancel": {sig}}) })
			}
			done := 0
			for _, a := range serveMany(cs) {
				if a.status == http.StatusOK && strings.Contains(a.body, "is cancelled") {
					done++
				}
			}
			if done != 1 {
				t.Errorf("%d cancelled pages, want 1", done)
			}
			if n := calls.stripe + calls.paypal; n != 1 {
				t.Errorf("%d provider refunds (stripe %d, paypal %d), want 1", n, calls.stripe, calls.paypal)
			}
			if got := f.d.sql(t, `SELECT count(*) FROM payment_events WHERE provider = 'manage';`); got != "1" {
				t.Errorf("%s audit rows, want 1", got)
			}
			if got := f.d.sql(t, fmt.Sprintf(`SELECT status FROM orders WHERE id = %d;`, order)); got != "refunded" {
				t.Errorf("order is %q, want refunded", got)
			}
			f.taken(t, 0)
			if a := serveManageAnswer(tok, map[string][]string{"cancel": {sig}}); a.status != http.StatusNotFound {
				t.Errorf("a ninth call: %d", a.status)
			}
		})
	}
}

// capturedMove returns the statement and arguments moveBooking sends.
func capturedMove(t *testing.T, order, from, to int64, audit string) (string, []any) {
	t.Helper()
	orig := callHost
	defer func() { callHost = orig }()
	var sql string
	var args []any
	callHost = func(fn string, a, out any) error {
		m, _ := a.(map[string]any)
		sql, _ = m["sql"].(string)
		args, _ = m["args"].([]any)
		return jsonInto(`{"rows":[[{"moved":true}]]}`, out)
	}
	if _, err := moveBooking(order, from, to, 1, 30, audit, "captured"); err != nil {
		t.Fatal(err)
	}
	return sql, args
}

func moveValue(t *testing.T, tok string, to int64) map[string][]string {
	slot := strconv.FormatInt(to, 10)
	return map[string][]string{"move": {slot}, "t": {confirmValue(t, "move", tok, slot)}}
}

// Two guests move into the last two places of a time at once: the one behind
// the lock is told the time is full, keeps its time, and no counter drifts.
func TestPGManageMoveRaceLastPlace(t *testing.T) {
	f := slotFixture(t, needPG(t), 2, adultType)
	stubProvidersWith(t, f.d, manageSettingsJSON)
	slotB := f.newSlot(t, 2, 3)
	g1 := f.paidOrder(t, f.slotID, "g1", "stripe", "pi_1", item{"adult", 1})
	g2 := f.paidOrder(t, f.slotID, "g2", "stripe", "pi_2", item{"adult", 1})
	f.paidOrder(t, slotB, "g3", "stripe", "pi_3", item{"adult", 1})
	f.manageToken(t, g1, 1)
	tok2 := f.manageToken(t, g2, 2)
	f.taken(t, 2)
	f.onSlot(slotB).taken(t, 1)

	sql, args := capturedMove(t, g1, f.slotID, slotB, "move:"+strconv.FormatInt(g1, 10)+":held")
	s := f.d.session(t)
	s.begin(t)
	s.execCaptured(t, sql, args...)
	out := make(chan manageAnswer, 1)
	go func() { out <- serveManageAnswer(tok2, moveValue(t, tok2, slotB)) }()
	deadline := time.Now().Add(1500 * time.Millisecond)
	for f.d.lockWaiters(t) != 1 {
		if time.Now().After(deadline) {
			s.rollback(t)
			t.Fatal("the second move never waited on the time row")
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.commit(t)
	var a manageAnswer
	select {
	case a = <-out:
	case <-time.After(10 * time.Second):
		t.Fatal("the second move did not finish")
	}
	if a.status != http.StatusConflict || !strings.Contains(a.body, "No room left") {
		t.Errorf("second guest: %d %s", a.status, a.body)
	}
	if got := f.slotOf(t, g2); got != f.slotID {
		t.Errorf("the refused guest is on time %d, want %d", got, f.slotID)
	}
	if got := f.slotOf(t, g1); got != slotB {
		t.Errorf("the first guest is on time %d, want %d", got, slotB)
	}
	f.taken(t, 1)
	f.onSlot(slotB).taken(t, 2)
}

func TestPGManageMoveRaceManyMovers(t *testing.T) {
	f := slotFixture(t, needPG(t), 8, adultType)
	stubProvidersWith(t, f.d, manageSettingsJSON)
	slotB := f.newSlot(t, 1, 3)
	var cs []func() manageAnswer
	for i := 0; i < 6; i++ {
		id := f.paidOrder(t, f.slotID, "m"+strconv.Itoa(i), "stripe", "pi_m"+strconv.Itoa(i), item{"adult", 1})
		tok := f.manageToken(t, id, 10+i)
		q := moveValue(t, tok, slotB)
		cs = append(cs, func() manageAnswer { return serveManageAnswer(tok, q) })
	}
	moved := 0
	for _, a := range serveMany(cs) {
		if a.status == http.StatusOK && strings.Contains(a.body, "Moved to") {
			moved++
		}
	}
	if moved != 1 {
		t.Errorf("%d moved, want 1", moved)
	}
	f.taken(t, 5)
	f.onSlot(slotB).taken(t, 1)
}

// Two orders that swap times at once finish: both time rows are locked in id order.
func TestPGManageCrossingMoves(t *testing.T) {
	f := slotFixture(t, needPG(t), 4, adultType)
	stubProvidersWith(t, f.d, manageSettingsJSON)
	x, y := f.slotID, f.newSlot(t, 4, 3)
	ox := f.paidOrder(t, x, "x", "stripe", "pi_x", item{"adult", 1})
	oy := f.paidOrder(t, y, "y", "stripe", "pi_y", item{"adult", 1})
	for round := 0; round < 3; round++ {
		from, to := f.slotOf(t, ox), f.slotOf(t, oy)
		var mu sync.Mutex
		var errs []error
		var wg sync.WaitGroup
		start := make(chan struct{})
		for _, m := range []struct{ order, from, to int64 }{{ox, from, to}, {oy, to, from}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				res, err := moveBooking(m.order, m.from, m.to, 1, 30, fmt.Sprintf("move:%d:%d", m.order, round), "crossing")
				mu.Lock()
				defer mu.Unlock()
				if err != nil || !res.Moved {
					errs = append(errs, fmt.Errorf("order %d: %+v %v", m.order, res, err))
				}
			}()
		}
		close(start)
		wg.Wait()
		if len(errs) != 0 {
			t.Fatalf("round %d: %v", round, errs)
		}
		if f.slotOf(t, ox) != to || f.slotOf(t, oy) != from {
			t.Fatalf("round %d: the orders did not swap", round)
		}
	}
	f.taken(t, 1)
	f.onSlot(y).taken(t, 1)
}

// A replayed move link finds the booking already on the target: nothing moves,
// no counter drifts and no mail goes out.
func TestPGManageMoveReplay(t *testing.T) {
	f := slotFixture(t, needPG(t), 4, adultType)
	stubProvidersWith(t, f.d, manageSettingsJSON)
	slotB := f.newSlot(t, 4, 3)
	order := f.paidOrder(t, f.slotID, "g1", "stripe", "pi_1", item{"adult", 1})
	tok := f.manageToken(t, order, 1)
	if a := serveManageAnswer(tok, moveValue(t, tok, slotB)); a.status != http.StatusOK {
		t.Fatalf("first move: %d", a.status)
	}
	f.taken(t, 0)
	f.onSlot(slotB).taken(t, 1)
	a := serveManageAnswer(tok, moveValue(t, tok, slotB))
	if a.status != http.StatusOK || !strings.Contains(a.body, "Already moved") {
		t.Errorf("replay: %d %s", a.status, a.body)
	}
	f.taken(t, 0)
	f.onSlot(slotB).taken(t, 1)
	res, err := moveBooking(order, slotB, slotB, 1, 30, "move:replay", "same time")
	if err != nil || res.Moved {
		t.Errorf("same-time statement: %+v %v", res, err)
	}
	f.onSlot(slotB).taken(t, 1)
	if got := f.d.sql(t, `SELECT count(*) FROM payment_events WHERE provider = 'manage';`); got != "1" {
		t.Errorf("%s audit rows, want 1", got)
	}
}

// A plain event (no times) cancels through the same page and gives its seats back.
func TestPGManagePlainEvent(t *testing.T) {
	d := needPG(t)
	d.applyMigrations(t, "")
	d.sql(t, `INSERT INTO events (entity_id, name, starts_at, ends_at) VALUES ('e-plain', 'Gig', now() + interval '3 days', now() + interval '3 days 2 hours');`)
	typeID := d.id(t, `INSERT INTO ticket_types (event_id, name, capacity, price_cents) VALUES ('e-plain', 'Adult', 10, 1000) RETURNING id;`)
	f := &slotFix{d: d}
	buy := func(code string, n int) (int64, string) {
		res, err := holdCart(holdIn{
			EventID:  "e-plain",
			Buyer:    orderIn{Name: "B", Email: "b@example.org"},
			Q:        quote{Lines: []cartLine{{Type: typeID, Name: "Adult", Qty: 2, Unit: 1000}}, Subtotal: 2000, Total: 2000, Currency: "EUR"},
			Codes:    []holdCode{{Type: typeID, Code: code + "-0"}, {Type: typeID, Code: code + "-1"}},
			Provider: "stripe",
			PayCode:  "pay-" + code,
		})
		if err != nil || res.OrderID == nil {
			t.Fatalf("hold: %+v %v", res, err)
		}
		if ok, err := payOrder(*res.OrderID, "stripe", "pi_"+code, 2000, "EUR"); err != nil || !ok {
			t.Fatalf("pay: %v %v", ok, err)
		}
		return *res.OrderID, f.manageToken(t, *res.OrderID, n)
	}
	taken := func() string {
		return d.sql(t, fmt.Sprintf(`SELECT taken FROM ticket_types WHERE id = %d;`, typeID))
	}

	t.Run("window set", func(t *testing.T) {
		calls := stubProvidersWith(t, d, `,"cancel_hours":"24"`)
		order, tok := buy("a", 40)
		if taken() != "2" {
			t.Fatalf("taken %s, want 2", taken())
		}
		a := serveManageAnswer(tok, map[string][]string{"cancel": {confirmValue(t, "cancel", tok, "")}})
		if a.status != http.StatusOK || !strings.Contains(a.body, "is cancelled") {
			t.Fatalf("%d %s", a.status, a.body)
		}
		if calls.stripe != 1 || taken() != "0" {
			t.Errorf("stripe refunds %d, taken %s", calls.stripe, taken())
		}
		if got := d.sql(t, fmt.Sprintf(`SELECT status FROM orders WHERE id = %d;`, order)); got != "refunded" {
			t.Errorf("order is %q", got)
		}
	})
	t.Run("no window", func(t *testing.T) {
		stubProvidersWith(t, d, "")
		order, tok := buy("b", 41)
		before := taken()
		a := serveManageAnswer(tok, map[string][]string{"cancel": {confirmValue(t, "cancel", tok, "")}})
		if a.status != http.StatusConflict {
			t.Errorf("%d %s", a.status, a.body)
		}
		if got := d.sql(t, fmt.Sprintf(`SELECT status FROM orders WHERE id = %d;`, order)); got != "paid" || taken() != before {
			t.Errorf("order %q, taken %s, want paid and %s", got, taken(), before)
		}
	})
}

func TestPGManageCancelWithoutRefund(t *testing.T) {
	f := slotFixture(t, needPG(t), 8, adultType)
	calls := stubProvidersWith(t, f.d, manageSettingsJSON+`,"cancel_refund":"none"`)
	order := f.paidOrder(t, f.slotID, "g", "stripe", "pi_1", item{"adult", 2})
	tok := f.manageToken(t, order, 1)
	a := serveManageAnswer(tok, map[string][]string{"cancel": {confirmValue(t, "cancel", tok, "")}})
	if a.status != http.StatusOK || !strings.Contains(a.body, "is cancelled") {
		t.Fatalf("%d %s", a.status, a.body)
	}
	if got := f.d.sql(t, fmt.Sprintf(`SELECT status || '/' || (paid_at IS NOT NULL) FROM orders WHERE id = %d;`, order)); got != "cancelled/true" {
		t.Errorf("order is %q, want cancelled/true", got)
	}
	if calls.stripe+calls.paypal != 0 {
		t.Error("a provider was called")
	}
	f.taken(t, 0)
}

// A GET without Sec-Fetch-User acts on nothing: the order and the slot stay.
func TestPGManageGetWithoutUserActivationChangesNothing(t *testing.T) {
	f := slotFixture(t, needPG(t), 4, adultType)
	stubProvidersWith(t, f.d, manageSettingsJSON)
	slotB := f.newSlot(t, 4, 3)
	order := f.paidOrder(t, f.slotID, "g1", "stripe", "pi_1", item{"adult", 1})
	tok := f.manageToken(t, order, 1)
	for _, q := range []map[string][]string{{"cancel": {confirmValue(t, "cancel", tok, "")}}, moveValue(t, tok, slotB)} {
		if r := serveManage(tok, q, false); r.Status != http.StatusOK {
			t.Errorf("%v: %d", q, r.Status)
		}
	}
	f.taken(t, 1)
	f.onSlot(slotB).taken(t, 0)
	if f.slotOf(t, order) != f.slotID {
		t.Error("the order moved")
	}
	if got := f.d.sql(t, fmt.Sprintf(`SELECT status FROM orders WHERE id = %d;`, order)); got != "paid" {
		t.Errorf("order is %q, want paid", got)
	}
}
