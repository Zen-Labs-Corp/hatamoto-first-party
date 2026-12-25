package main

import (
	"sync"
	"testing"
	"time"
)

const raceRounds = 20

// raceHold is one hold attempt in a race.
type raceHold struct {
	resource string
	req      int64
}

// raceOutcome is what one attempt returned.
type raceOutcome struct {
	ok  bool
	err error
}

// race starts every attempt behind one barrier and collects the outcomes.
func race(s settings, day string, exp time.Time, attempts []raceHold) []raceOutcome {
	out := make([]raceOutcome, len(attempts))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i, a := range attempts {
		wg.Add(1)
		go func(i int, a raceHold) {
			defer wg.Done()
			<-start
			ok, err := placeHold(s, a.resource, day, a.req, 1, exp)
			out[i] = raceOutcome{ok, err}
		}(i, a)
	}
	close(start)
	wg.Wait()
	return out
}

func wins(t *testing.T, out []raceOutcome) int {
	t.Helper()
	n := 0
	for _, o := range out {
		if o.err != nil {
			t.Errorf("a refused hold must not be an error: %v", o.err)
		}
		if o.ok {
			n++
		}
	}
	return n
}

func raceSetup(t *testing.T) (*pgEnvT, settings, []int64, time.Time) {
	t.Helper()
	e := openPG(t) // sets callHost before any goroutine starts
	seedResources(t, e)
	seed(t, e, `INSERT INTO resources_cache (slug, entry_id, name, capacity, exclusive, covers)
		VALUES ('hall2', 'e4', 'Hall 2', 80, true, '["lawn","bar"]')`)
	return e, guardSettings(), seedRequests(t, e, 8), time.Now().Add(7 * 24 * time.Hour)
}

// ISC-3: parallel holds on one resource and day, one wins.
func TestPGRaceHoldSameResource(t *testing.T) {
	e, s, reqs, exp := raceSetup(t)
	for r := 0; r < raceRounds; r++ {
		day := guardDay(r)
		var att []raceHold
		for _, id := range reqs {
			att = append(att, raceHold{"lawn", id})
		}
		if n := wins(t, race(s, day, exp, att)); n != 1 {
			t.Fatalf("round %d: %d holds won, want 1", r, n)
		}
		if n := count(t, e, `SELECT count(*) FROM dates WHERE resource = 'lawn' AND date = $1::date`, day); n != 1 {
			t.Fatalf("round %d: %d lawn rows, want 1", r, n)
		}
	}
}

// ISC-4: an exclusive and a single hold on one day, both start orders.
func TestPGRaceHoldExclusiveVsSingle(t *testing.T) {
	e, s, reqs, exp := raceSetup(t)
	for r := 0; r < raceRounds; r++ {
		day := guardDay(r)
		x, a := raceHold{"hall", reqs[0]}, raceHold{"lawn", reqs[1]}
		att := []raceHold{x, a}
		if r%2 == 1 {
			att = []raceHold{a, x}
		}
		if n := wins(t, race(s, day, exp, att)); n != 1 {
			t.Fatalf("round %d: %d holds won, want 1", r, n)
		}
		halls := count(t, e, `SELECT count(*) FROM dates WHERE resource = 'hall' AND date = $1::date AND state = 'held'`, day)
		lawnCovered := count(t, e, `SELECT count(*) FROM dates WHERE resource = 'lawn' AND date = $1::date AND state = 'covered'`, day)
		lawnHeld := count(t, e, `SELECT count(*) FROM dates WHERE resource = 'lawn' AND date = $1::date AND state = 'held'`, day)
		if !((halls == 1 && lawnCovered == 1 && lawnHeld == 0) || (halls == 0 && lawnHeld == 1)) {
			t.Fatalf("round %d: hall %d, lawn covered %d, lawn held %d", r, halls, lawnCovered, lawnHeld)
		}
	}
}

// ISC-5: two single resources on one day both succeed.
func TestPGRaceHoldTwoSingles(t *testing.T) {
	e, s, reqs, exp := raceSetup(t)
	for r := 0; r < raceRounds; r++ {
		day := guardDay(r)
		out := race(s, day, exp, []raceHold{{"lawn", reqs[0]}, {"bar", reqs[1]}})
		if n := wins(t, out); n != 2 {
			t.Fatalf("round %d: %d holds won, want 2", r, n)
		}
		if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date AND state = 'held'`, day); n != 2 {
			t.Fatalf("round %d: %d held rows, want 2", r, n)
		}
	}
}

// Two exclusives that share resources: one wins, the loser leaves no rows.
func TestPGRaceHoldTwoExclusives(t *testing.T) {
	e, s, reqs, exp := raceSetup(t)
	for r := 0; r < raceRounds; r++ {
		day := guardDay(r)
		if n := wins(t, race(s, day, exp, []raceHold{{"hall", reqs[0]}, {"hall2", reqs[1]}})); n != 1 {
			t.Fatalf("round %d: %d holds won, want 1", r, n)
		}
		if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date AND state = 'held'`, day); n != 1 {
			t.Fatalf("round %d: %d held rows, want 1", r, n)
		}
		if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date AND state = 'covered'`, day); n != 2 {
			t.Fatalf("round %d: %d covered rows, want 2 (the winner's, none of the loser's)", r, n)
		}
	}
}

// Many parallel holds across all resources: no day ever holds two non-covered
// rows that exclude each other.
func TestPGRaceHoldMixed(t *testing.T) {
	e, s, reqs, exp := raceSetup(t)
	for r := 0; r < raceRounds; r++ {
		day := guardDay(r)
		var att []raceHold
		for i, res := range []string{"hall", "hall2", "lawn", "bar", "lawn", "bar", "hall", "lawn"} {
			att = append(att, raceHold{res, reqs[i]})
		}
		wins(t, race(s, day, exp, att))
		bad := count(t, e, `SELECT count(*) FROM dates h JOIN dates o ON o.date = h.date AND o.resource <> h.resource
			WHERE h.date = $1::date AND h.resource IN ('hall', 'hall2') AND h.state = 'held' AND o.state <> 'covered'`, day)
		if bad != 0 {
			t.Fatalf("round %d: an exclusive hold shares its day with a non-covered row", r)
		}
	}
}
