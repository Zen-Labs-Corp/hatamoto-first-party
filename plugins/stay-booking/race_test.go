package main

import (
	"fmt"
	"sync"
	"testing"
)

// fixture seeds one room type (max 2 adults), units labelled 101.. and a
// plan "std" with a base price of 100.00 for one and two adults.
func pgFixture(t *testing.T, e *pgEnvT, units int) (roomType string, planID int64) {
	t.Helper()
	roomType = "rt-1"
	seed(t, e, `INSERT INTO stay_room_types (id, slug, name, max_adults) VALUES ($1, 'casa-albero', 'Casa Albero double', 2)`, roomType)
	for i := range units {
		seed(t, e, `INSERT INTO stay_units (room_type_id, label) VALUES ($1, $2)`, roomType, fmt.Sprint(101+i))
	}
	seed(t, e, `INSERT INTO stay_rate_plans (code, name) VALUES ('std', 'Standard')`)
	planID = count(t, e, `SELECT id FROM stay_rate_plans WHERE code = 'std'`)
	seed(t, e, `INSERT INTO stay_prices (rate_plan_id, room_type_id, adults, cents) VALUES ($1, $2, 1, 10000), ($1, $2, 2, 10000)`, planID, roomType)
	return roomType, planID
}

func stayReq(roomType string, planID int64, in, out string) holdRequest {
	return holdRequest{RoomTypeID: roomType, RatePlanID: planID, CheckIn: in, CheckOut: out, Adults: 2}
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

// noPartialNights fails when a hold's night rows differ from the nights it
// claims, or a night is not owned by a hold.
func noPartialNights(t *testing.T, e *pgEnvT) {
	t.Helper()
	bad := count(t, e, `SELECT count(*) FROM stay_holds h
		WHERE h.nights_held <> (SELECT count(*) FROM stay_nights n WHERE n.hold_id = h.id)`)
	if bad != 0 {
		t.Errorf("%d holds whose nights_held differs from their night rows", bad)
	}
	orphans := count(t, e, `SELECT count(*) FROM stay_nights n WHERE NOT EXISTS (SELECT 1 FROM stay_holds h WHERE h.id = n.hold_id)`)
	if orphans != 0 {
		t.Errorf("%d night rows without a hold", orphans)
	}
}

func TestRaceLastUnit(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 1)
	res := raceHolds(t, repeat(stayReq(rt, plan, "2027-03-10", "2027-03-13"), 50))
	if held, un := tally(res); held != 1 || un != 49 {
		t.Fatalf("held %d, unavailable %d; want 1 and 49", held, un)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_nights`); n != 3 {
		t.Errorf("stay_nights = %d, want 3", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_holds`); n != 1 {
		t.Errorf("stay_holds = %d, want 1", n)
	}
	noPartialNights(t, e)
}

func TestRaceOverlapping(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 1)
	var reqs []holdRequest
	reqs = append(reqs, repeat(stayReq(rt, plan, "2027-03-10", "2027-03-12"), 25)...)
	reqs = append(reqs, repeat(stayReq(rt, plan, "2027-03-11", "2027-03-14"), 25)...)
	res := raceHolds(t, reqs)
	if held, un := tally(res); held != 1 || un != 49 {
		t.Fatalf("held %d, unavailable %d; want 1 and 49", held, un)
	}
	want := count(t, e, `SELECT check_out - check_in FROM stay_holds`)
	if n := count(t, e, `SELECT count(*) FROM stay_nights`); n != want {
		t.Errorf("stay_nights = %d, want the %d nights of the winning hold", n, want)
	}
	noPartialNights(t, e)
}

func TestRaceThreeUnits(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 3)
	res := raceHolds(t, repeat(stayReq(rt, plan, "2027-03-10", "2027-03-13"), 50))
	held, un := tally(res)
	if held != 3 || un != 47 {
		t.Fatalf("held %d, unavailable %d; want 3 and 47", held, un)
	}
	units := map[int64]bool{}
	for _, r := range res {
		if r.Status == "held" {
			units[r.UnitID] = true
		}
	}
	if len(units) != 3 {
		t.Errorf("held units = %v, want 3 distinct", units)
	}
	rows := count(t, e, `SELECT count(*) FROM stay_nights`)
	distinct := count(t, e, `SELECT count(*) FROM (SELECT DISTINCT unit_id, night FROM stay_nights) d`)
	if rows != 9 || distinct != 9 {
		t.Errorf("night rows %d, distinct (unit, night) %d; want 9 and 9", rows, distinct)
	}
	noPartialNights(t, e)
}

func TestRaceBackToBack(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 1)
	res := raceHolds(t, []holdRequest{
		stayReq(rt, plan, "2027-03-10", "2027-03-12"),
		stayReq(rt, plan, "2027-03-12", "2027-03-14"),
	})
	if held, _ := tally(res); held != 2 {
		t.Fatalf("results = %+v, want both held", res)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_nights`); n != 4 {
		t.Errorf("stay_nights = %d, want 4", n)
	}
	noPartialNights(t, e)
}

func TestRaceLapsedTakeover(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 1)
	first, err := hold(stayReq(rt, plan, "2027-03-10", "2027-03-13"))
	if err != nil || first.Status != "held" {
		t.Fatalf("first hold = %+v, %v", first, err)
	}
	seed(t, e, `UPDATE stay_holds SET expires_at = now() - interval '1 minute'`)
	seed(t, e, `UPDATE stay_nights SET expires_at = now() - interval '1 minute'`)

	second, err := hold(stayReq(rt, plan, "2027-03-10", "2027-03-13"))
	if err != nil || second.Status != "held" {
		t.Fatalf("a lapsed hold blocked a new one: %+v, %v", second, err)
	}
	if second.HoldID == first.HoldID {
		t.Fatal("the new hold reuses the lapsed hold id")
	}
	released, err := releaseLapsed(50)
	if err != nil || released != 1 {
		t.Fatalf("releaseLapsed = %d, %v; want 1", released, err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_nights WHERE hold_id = $1`, second.HoldID); n != 3 {
		t.Errorf("nights of the new hold = %d, want 3 intact", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_holds`); n != 1 {
		t.Errorf("stay_holds = %d, want 1", n)
	}
	if again, err := releaseLapsed(50); err != nil || again != 0 {
		t.Errorf("second releaseLapsed = %d, %v; want 0", again, err)
	}
	noPartialNights(t, e)
}

func TestAvailabilityPGHeldUnit(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 1)
	q := availQuery{CheckIn: "2027-03-10", CheckOut: "2027-03-13", Adults: 2, RoomTypeID: rt, RatePlanID: plan}
	state := func(want bool, reason, when string) {
		t.Helper()
		offers, err := availability(q)
		if err != nil || len(offers) != 1 {
			t.Fatalf("%s: offers = %+v, %v", when, offers, err)
		}
		if offers[0].Available != want || offers[0].Reason != reason {
			t.Errorf("%s: available %v reason %q; want %v %q", when, offers[0].Available, offers[0].Reason, want, reason)
		}
	}
	state(true, "", "nothing held")

	h, err := hold(stayReq(rt, plan, "2027-03-10", "2027-03-13"))
	if err != nil || h.Status != "held" {
		t.Fatalf("hold = %+v, %v", h, err)
	}
	state(false, "sold_out", "live hold")

	seed(t, e, `UPDATE stay_nights SET expires_at = now() - interval '1 minute'`)
	state(true, "", "lapsed hold")

	seed(t, e, `UPDATE stay_nights SET booking_id = 7, expires_at = NULL`)
	state(false, "sold_out", "booked nights")
}

func TestAvailabilityPGLowestUnit(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 2)
	q := availQuery{CheckIn: "2027-03-10", CheckOut: "2027-03-12", Adults: 2, RoomTypeID: rt, RatePlanID: plan}
	unit := func() int64 {
		t.Helper()
		offers, err := availability(q)
		if err != nil || len(offers) != 1 || !offers[0].Available {
			t.Fatalf("offers = %+v, %v", offers, err)
		}
		return offers[0].UnitID
	}
	lowest := count(t, e, `SELECT min(id) FROM stay_units`)
	if got := unit(); got != lowest {
		t.Errorf("nothing held: unit %d, want the lowest %d", got, lowest)
	}
	h, err := hold(stayReq(rt, plan, "2027-03-10", "2027-03-12"))
	if err != nil || h.Status != "held" || h.UnitID != lowest {
		t.Fatalf("hold = %+v, %v; want unit %d", h, err, lowest)
	}
	if got := unit(); got == lowest {
		t.Errorf("unit %d is held but offered", got)
	}
}
