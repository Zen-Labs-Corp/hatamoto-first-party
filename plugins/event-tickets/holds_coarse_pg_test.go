package main

import (
	"strconv"
	"strings"
	"sync"
	"testing"
)

var coarseKey = []byte("0123456789abcdef0123456789abcdef")

// coarseHold is one hold of qty adult places behind the coarse limits.
func (f *slotFix) coarseHold(slot int64, who string, qty int) (holdResult, bool, error) {
	return f.clientHold(coarseLimits(coarseKey, slot, settings{}), slot, who, qty)
}

// coarseBurst runs one hold of qty places per time in parallel and returns
// how many were held and how many refused by a limit.
func (f *slotFix) coarseBurst(t *testing.T, slots []int64, qty int) (held, capped int) {
	t.Helper()
	var wg sync.WaitGroup
	var mu sync.Mutex
	start := make(chan struct{})
	for i, s := range slots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res, c, err := f.coarseHold(s, "burst"+strconv.Itoa(i)+"-"+strconv.FormatInt(s, 10), qty)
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
	return held, capped
}

// moreSlots adds n times of the given capacity, two a day from day 3 on.
func (f *slotFix) moreSlots(t *testing.T, n, capacity int) []int64 {
	t.Helper()
	var out []int64
	for i := 0; i < n; i++ {
		out = append(out, f.newSlot(t, capacity, 3+i/2))
	}
	return out
}

// Real Postgres: a burst of full-size holds without visitor keys on one time
// and on many others holds one place per time and at most the site limit, and
// leaves days with no held time.
func TestPGCoarseBurstIsCapped(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	others := f.moreSlots(t, 60, 8)

	same := make([]int64, 10)
	for i := range same {
		same[i] = f.slotID
	}
	if held, _ := f.coarseBurst(t, same, 8); held != 1 {
		t.Errorf("%d holds on the burst time, want 1 (its capacity)", held)
	}
	f.coarseBurst(t, others, 8)

	pending := atoi(t, d.sql(t, `SELECT count(*) FROM orders WHERE status = 'pending';`))
	if pending > 12 {
		t.Errorf("%d open holds on the site, want at most 12", pending)
	}
	if got := d.sql(t, `SELECT coalesce(max(n), 0) FROM (SELECT count(*) n FROM orders WHERE status = 'pending' GROUP BY slot_id) x;`); atoi(t, got) > 2 {
		t.Errorf("%s open holds on one time, want at most 2", got)
	}

	// The burst reached every day of the fixture; the site limit keeps days open.
	ids := make([]string, len(others))
	for i, id := range others {
		ids[i] = strconv.FormatInt(id, 10)
	}
	burstDays := `SELECT starts_at::date FROM slots WHERE id IN (` + strings.Join(ids, ",") + `)`
	days := atoi(t, d.sql(t, `SELECT count(DISTINCT d) FROM (`+burstDays+`) b(d);`))
	full := atoi(t, d.sql(t, `SELECT count(*) FROM (SELECT starts_at::date FROM slots WHERE starts_at::date IN (`+burstDays+`) GROUP BY 1 HAVING bool_and(taken >= capacity)) x;`))
	if days != 30 {
		t.Fatalf("burst touched %d days, want 30", days)
	}
	if full >= days || full > 6 {
		t.Errorf("%d of %d burst days have every time taken, want at most 6", full, days)
	}

	// Every refusal (time row, site row, slot full) gave its leases back:
	// each open hold keeps one lease on its time row and one on the site row.
	if got := atoi(t, d.sql(t, `SELECT coalesce(sum(jsonb_array_length(leases)), 0) FROM hold_clients;`)); got != 2*pending {
		t.Errorf("%d leases for %d open holds, want %d", got, pending, 2*pending)
	}
}

// Real Postgres: a buyer books while the site limit is not used up.
func TestPGCoarseBuyerBooksBelowTheCap(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	slots := f.moreSlots(t, 10, 8)
	if held, capped := f.coarseBurst(t, slots, 8); held != 10 || capped != 0 {
		t.Fatalf("held %d, capped %d, want 10 and 0", held, capped)
	}
	if res, c, err := f.coarseHold(f.slotID, "buyer", 2); err != nil || c || res.OrderID == nil {
		t.Errorf("buyer below the cap: %+v %v %v", res, c, err)
	}
}

// Real Postgres: once the site limit is used up a buyer is refused, and books
// again after the holds lapse.
func TestPGCoarseBuyerBooksAfterLapse(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 8, adultType)
	slots := f.moreSlots(t, 12, 8)
	if held, capped := f.coarseBurst(t, slots, 8); held != 12 || capped != 0 {
		t.Fatalf("held %d, capped %d, want 12 and 0", held, capped)
	}
	before := orderCount(t, d)
	if _, c, err := f.coarseHold(f.slotID, "buyer", 2); err != nil || !c {
		t.Fatalf("buyer over the site cap: capped %v, %v", c, err)
	}
	if n := orderCount(t, d); n != before {
		t.Errorf("%d orders, want %d", n, before)
	}
	d.sql(t, `UPDATE hold_clients SET leases = coalesce((SELECT jsonb_agg(jsonb_set(e, '{u}', to_jsonb(now() - interval '1 minute'))) FROM jsonb_array_elements(leases) e), '[]');
UPDATE orders SET expires_at = now() - interval '1 minute';`)
	if _, _, err := releaseLapsed("", 100); err != nil {
		t.Fatal(err)
	}
	if res, c, err := f.coarseHold(f.slotID, "buyer", 2); err != nil || c || res.OrderID == nil {
		t.Errorf("buyer after the holds lapsed: %+v %v %v", res, c, err)
	}
}

// Real Postgres: a time takes two open holds, the third is refused.
func TestPGCoarseSlotCap(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 50, adultType)
	for i := 0; i < 3; i++ {
		res, c, err := f.coarseHold(f.slotID, "g"+strconv.Itoa(i), 1)
		if err != nil {
			t.Fatal(err)
		}
		if i < 2 && (c || res.OrderID == nil) {
			t.Errorf("hold %d refused: %+v %v", i, res, c)
		}
		if i == 2 && !c {
			t.Errorf("third hold of one time was not refused: %+v", res)
		}
	}
	if n := orderCount(t, d); n != 2 {
		t.Errorf("%d orders, want 2", n)
	}
}
