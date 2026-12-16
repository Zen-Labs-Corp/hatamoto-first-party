package main

import (
	"sync"
	"testing"
	"time"
)

// raceNow is the clock of the race tests: five days before the booked day.
var raceNow = time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC)

func dinnerReq(clock string, party int, svc int64) holdRequest {
	return holdRequest{Date: "2027-01-15", Time: clock, Party: party, ServiceID: svc}
}

func serviceID(t *testing.T, e *pgEnvT, name string) int64 {
	t.Helper()
	return count(t, e, `SELECT id FROM tb_services WHERE name = $1`, name)
}

// raceHolds fires every request at once, behind a start barrier.
func raceHolds(t *testing.T, reqs []holdRequest) []holdResult {
	t.Helper()
	results := make([]holdResult, len(reqs))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, r := range reqs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			res, err := hold(r)
			if err != nil {
				t.Errorf("hold %d: %v", i, err)
				return
			}
			results[i] = res
		}()
	}
	close(start)
	wg.Wait()
	return results
}

func repeat(r holdRequest, n int) []holdRequest {
	out := make([]holdRequest, n)
	for i := range out {
		out[i] = r
	}
	return out
}

func tally(results []holdResult) (held, unavailable int) {
	for _, r := range results {
		switch r.Status {
		case "held":
			held++
		case "unavailable":
			unavailable++
		}
	}
	return
}

// countsMatch fails when tb_slot_counts differs from what the live holds and
// the confirmed bookings add up to, or when a claim has no live owner.
func countsMatch(t *testing.T, e *pgEnvT) {
	t.Helper()
	bad := count(t, e, `SELECT count(*) FROM (
  SELECT service_id, slot_at, sum(covers) AS covers, sum(arrivals) AS arrivals FROM (
    SELECT h.service_id, x.c AS slot_at, h.party AS covers, CASE WHEN x.o = 1 THEN h.party ELSE 0 END AS arrivals
      FROM tb_holds h, unnest(h.slots) WITH ORDINALITY AS x(c, o)
    UNION ALL
    SELECT b.service_id, x.c, b.party, CASE WHEN x.o = 1 THEN b.party ELSE 0 END
      FROM tb_bookings b, unnest(b.slots) WITH ORDINALITY AS x(c, o) WHERE b.status IN ('confirmed', 'no_show', 'seated', 'left')) u
  GROUP BY service_id, slot_at) calc
FULL JOIN tb_slot_counts k ON k.service_id = calc.service_id AND k.slot_at = calc.slot_at
WHERE COALESCE(calc.covers, 0) <> COALESCE(k.covers, 0) OR COALESCE(calc.arrivals, 0) <> COALESCE(k.arrivals, 0)`)
	if bad != 0 {
		t.Errorf("%d cells whose counters differ from the live holds and confirmed bookings", bad)
	}
	orphans := count(t, e, `SELECT count(*) FROM tb_table_claims c
WHERE NOT EXISTS (SELECT 1 FROM tb_holds h WHERE h.id = c.hold_id) AND NOT EXISTS (SELECT 1 FROM tb_bookings b WHERE b.id = c.booking_id AND b.status IN ('confirmed', 'no_show', 'seated', 'left'))
  AND c.expires_at > now()`)
	if orphans != 0 {
		t.Errorf("%d live claims without a hold or a confirmed booking", orphans)
	}
}

func TestRaceLastTablePG(t *testing.T) {
	e := openPG(t)
	setNow(t, raceNow)
	seedVenue(t, e, 1)
	res := raceHolds(t, repeat(dinnerReq("19:00", 2, serviceID(t, e, "Dinner")), 20))
	if held, un := tally(res); held != 1 || un != 19 {
		t.Fatalf("held %d, unavailable %d; want 1 and 19", held, un)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims`); n != 6 {
		t.Errorf("claims = %d, want 6 cells of one table", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_holds`); n != 1 {
		t.Errorf("holds = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings`); n != 1 {
		t.Errorf("bookings = %d, want 1", n)
	}
	countsMatch(t, e)
}

func TestRaceOverlappingTimesPG(t *testing.T) {
	e := openPG(t)
	setNow(t, raceNow)
	seedVenue(t, e, 1)
	id := serviceID(t, e, "Dinner")
	reqs := append(repeat(dinnerReq("19:00", 2, id), 10), repeat(dinnerReq("19:15", 2, id), 10)...)
	if held, un := tally(raceHolds(t, reqs)); held != 1 || un != 19 {
		t.Fatalf("held %d, unavailable %d; want 1 and 19", held, un)
	}
	countsMatch(t, e)
}

// TestRaceComboAndSinglePG: a combination of T1 and T2 against single holds of
// T1, straight on holdSQL so the table sets are fixed: only one wins.
func TestRaceComboAndSinglePG(t *testing.T) {
	e := openPG(t)
	setNow(t, raceNow)
	seedVenue(t, e, 2)
	svc := service{ID: serviceID(t, e, "Dinner"), Name: "Dinner"}
	t1 := count(t, e, `SELECT min(id) FROM tb_tables`)
	t2 := count(t, e, `SELECT max(id) FROM tb_tables`)
	start := time.Date(2027, 1, 15, 19, 0, 0, 0, time.UTC)
	mk := func(tables ...int64) holdArgs {
		return holdArgs{Svc: svc, Start: start, Dwell: 90 * time.Minute, Party: 2, Tables: tables, Cells: cells(start, 90*time.Minute),
			HoldMin: 10, CoverCap: noLimit, PaceCap: noLimit}
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	gate := make(chan struct{})
	for i := range 20 {
		args := mk(t1)
		if i%2 == 0 {
			args = mk(t2, t1) // combination, ids in any order
		}
		args.Manage, args.ICS = string(rune('a'+i))+"m", string(rune('a'+i))+"i"
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			if _, err := runHold(args); err == nil {
				mu.Lock()
				won++
				mu.Unlock()
			} else if !isLostRace(err) {
				t.Errorf("hold %d: %v", i, err)
			}
		}()
	}
	close(gate)
	wg.Wait()
	if won != 1 {
		t.Errorf("%d holds won the same table, want 1", won)
	}
	// A lost statement leaves nothing: claims belong to the one hold.
	if n := count(t, e, `SELECT count(DISTINCT hold_id) FROM tb_table_claims`); n != 1 {
		t.Errorf("claims of %d holds remain", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_holds`) + count(t, e, `SELECT count(*) FROM tb_bookings`); n != 2 {
		t.Errorf("hold and booking rows = %d, want 2", n)
	}
	countsMatch(t, e)
}

func seedCoversService(t *testing.T, e *pgEnvT, capacity int) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO tb_services (name, weekdays, first_seating, last_seating, turn_1_2, turn_3_4, turn_5_6, turn_7_plus, mode, covers_cap)
		VALUES ('Lunch', '{1,2,3,4,5,6,7}', '12:00', '14:00', 60, 60, 60, 60, 'covers', $1)`, capacity)
	return serviceID(t, e, "Lunch")
}

func TestRaceLastCoversPG(t *testing.T) {
	e := openPG(t)
	setNow(t, raceNow)
	id := seedCoversService(t, e, 6)
	first := raceHolds(t, []holdRequest{{Date: "2027-01-15", Time: "12:00", Party: 4, ServiceID: id}})
	if held, _ := tally(first); held != 1 {
		t.Fatalf("the party of 4 was not held: %+v", first)
	}
	res := raceHolds(t, repeat(holdRequest{Date: "2027-01-15", Time: "12:00", Party: 2, ServiceID: id}, 20))
	if held, un := tally(res); held != 1 || un != 19 {
		t.Fatalf("held %d, unavailable %d; want 1 and 19", held, un)
	}
	if n := count(t, e, `SELECT max(covers) FROM tb_slot_counts`); n != 6 {
		t.Errorf("most covers in a cell = %d, want the cap of 6", n)
	}
	countsMatch(t, e)
}

// expireHolds makes every hold and its claims lapse.
func expireHolds(t *testing.T, e *pgEnvT) {
	t.Helper()
	seed(t, e, `UPDATE tb_holds SET expires_at = now() - interval '1 minute'`)
	seed(t, e, `UPDATE tb_table_claims SET expires_at = now() - interval '1 minute' WHERE booking_id IS NULL`)
}

// TestLapsedTakeoverPG: a lapsed hold never blocks; the next hold takes its
// table over and the old hold's release leaves the new claims alone.
func TestLapsedTakeoverPG(t *testing.T) {
	e := openPG(t)
	setNow(t, raceNow)
	seedVenue(t, e, 1)
	id := serviceID(t, e, "Dinner")
	if held, _ := tally(raceHolds(t, repeat(dinnerReq("19:00", 2, id), 1))); held != 1 {
		t.Fatal("first hold failed")
	}
	expireHolds(t, e)
	// hold() releases lapsed holds first, so run the takeover on the SQL: the
	// old hold row is still there when the new claim goes over its cells.
	svc := service{ID: id, Name: "Dinner"}
	start := time.Date(2027, 1, 15, 19, 0, 0, 0, time.UTC)
	tbl := count(t, e, `SELECT min(id) FROM tb_tables`)
	out, err := runHold(holdArgs{Svc: svc, Start: start, Dwell: 90 * time.Minute, Party: 2, Tables: []int64{tbl},
		Cells: cells(start, 90*time.Minute), HoldMin: 10, Manage: "m2", ICS: "i2", CoverCap: noLimit, PaceCap: noLimit})
	if err != nil {
		t.Fatalf("the takeover failed: %v", err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims WHERE hold_id = $1`, out.HoldID); n != 6 {
		t.Errorf("new hold owns %d claims, want 6", n)
	}
	if n, err := releaseLapsed(50); err != nil || n != 1 {
		t.Fatalf("release = %d, %v; want the old hold only", n, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims WHERE hold_id = $1`, out.HoldID); n != 6 {
		t.Errorf("the release took %d of the new hold's claims", 6-n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE status = 'expired'`); n != 1 {
		t.Errorf("expired bookings = %d, want 1", n)
	}
	countsMatch(t, e)
}

// TestReleaseLapsedOncePG: two releases give the counters back once.
func TestReleaseLapsedOncePG(t *testing.T) {
	e := openPG(t)
	setNow(t, raceNow)
	seedVenue(t, e, 1)
	id := serviceID(t, e, "Dinner")
	if held, _ := tally(raceHolds(t, repeat(dinnerReq("19:00", 2, id), 1))); held != 1 {
		t.Fatal("hold failed")
	}
	expireHolds(t, e)
	var wg sync.WaitGroup
	var mu sync.Mutex
	total := 0
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := releaseLapsed(50)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			total += n
			mu.Unlock()
		}()
	}
	wg.Wait()
	if total != 1 {
		t.Errorf("released %d holds in total, want 1", total)
	}
	if n := count(t, e, `SELECT coalesce(sum(covers), 0) + coalesce(sum(arrivals), 0) FROM tb_slot_counts`); n != 0 {
		t.Errorf("counters hold %d after the release", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims`); n != 0 {
		t.Errorf("%d claims left", n)
	}
	countsMatch(t, e)
}
