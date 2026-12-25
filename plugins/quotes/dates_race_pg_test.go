package main

import (
	"fmt"
	"strconv"
	"strings"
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

// ISC-7 and ISC-8: parallel paid events for two quotes on one date: one books,
// the other is a lost date, and the date has one booked row.
func TestPGRaceWebhookTwoQuotesOneDate(t *testing.T) {
	e := datesWebhookEnv(t, "room")
	for r := 0; r < raceRounds; r++ {
		q1, q2 := seedDatesQuote(t, e, 2*r+1), seedDatesQuote(t, e, 2*r+2)
		day := guardDay(r)
		seed(t, e, `UPDATE quotes SET date_resource = 'hall', date_on = $2::date WHERE id = $1`, q1.quote, day)
		seed(t, e, `UPDATE quotes SET date_resource = 'lawn', date_on = $2::date WHERE id = $1`, q2.quote, day)
		bodies := raceEvents(t, []string{q1.session, q2.session}, []string{"", ""}, r)
		paid, lost := 0, 0
		for _, b := range bodies {
			switch {
			case strings.Contains(b, `"paid"`):
				paid++
			case strings.Contains(b, `"lost_date"`):
				lost++
			default:
				t.Fatalf("round %d: reply %s", r, b)
			}
		}
		if paid != 1 || lost != 1 {
			t.Fatalf("round %d: %d paid, %d lost", r, paid, lost)
		}
		if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date AND state = 'booked'`, day); n != 1 {
			t.Fatalf("round %d: %d booked rows", r, n)
		}
	}
}

// raceEvents delivers one paid event per session behind a barrier.
func raceEvents(t *testing.T, sessions, metadata []string, round int) []string {
	t.Helper()
	out := make([]string, len(sessions))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range sessions {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, out[i] = paidEvent(fmt.Sprintf("evt_r%dx%d", round, i), sessions[i], metadata[i])
		}(i)
	}
	close(start)
	wg.Wait()
	return out
}

// The same event delivered in parallel books once and answers the rest as duplicates.
func TestPGRaceWebhookSameEvent(t *testing.T) {
	e := datesWebhookEnv(t, "room")
	q := seedDatesQuote(t, e, 1)
	day := guardDay(1)
	seed(t, e, `UPDATE quotes SET date_resource = 'hall', date_on = $2::date WHERE id = $1`, q.quote, day)
	out := make([]string, 6)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range out {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, out[i] = paidEvent("evt_same", q.session, "")
		}(i)
	}
	close(start)
	wg.Wait()
	paid := 0
	for _, b := range out {
		if strings.Contains(b, `"paid"`) {
			paid++
		} else if !strings.Contains(b, "duplicate") {
			t.Errorf("reply %s", b)
		}
	}
	if paid != 1 {
		t.Errorf("%d paid replies, want 1", paid)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date`, day); n != 3 {
		t.Errorf("rows = %d, want the booking and two covered rows", n)
	}
}

// ISC-8: the expiry of a hold racing its paid event: exactly one of "booked"
// and "released with a lost date".
func TestPGRaceExpiryVsBook(t *testing.T) {
	e := datesWebhookEnv(t, "room")
	for r := 0; r < raceRounds; r++ {
		q := seedDatesQuote(t, e, r+1)
		day := guardDay(r)
		hold := seedHold(t, e, "lawn", day, q, 1)
		seed(t, e, `UPDATE dates SET expires_at = now() - interval '1 hour' WHERE id = $1`, hold)
		// The session ended long ago, so no pending-payment grace applies.
		seed(t, e, `UPDATE payments SET expires_at = now() - interval '3 hours' WHERE session_id = $1`, q.session)
		md := `"date_id":"` + strconv.FormatInt(hold, 10) + `","hold_version":"1"`
		start := make(chan struct{})
		var wg sync.WaitGroup
		var body string
		var released int64
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, body = paidEvent(fmt.Sprintf("evt_%d", r), q.session, md)
		}()
		go func() {
			defer wg.Done()
			<-start
			released, _ = dbExecN(expireHoldSQL, webhookAt, hold)
		}()
		close(start)
		wg.Wait()
		booked := count(t, e, `SELECT count(*) FROM dates WHERE id = $1 AND state = 'booked'`, hold)
		gone := count(t, e, `SELECT count(*) FROM dates WHERE id = $1`, hold) == 0
		switch {
		case booked == 1 && released == 0 && strings.Contains(body, `"paid"`):
		case gone && released == 1 && strings.Contains(body, `"lost_date"`):
		default:
			t.Fatalf("round %d: booked %d gone %v released %d reply %s", r, booked, gone, released, body)
		}
	}
}

// An exclusive booking from a paid event against a single hold on a covered
// resource: one of them has the date.
func TestPGRaceWebhookBookingVsSingleHold(t *testing.T) {
	e := datesWebhookEnv(t, "room")
	s := guardSettings()
	for r := 0; r < raceRounds; r++ {
		q := seedDatesQuote(t, e, 2*r+1)
		other := seedDatesQuote(t, e, 2*r+2)
		day := guardDay(r)
		seed(t, e, `UPDATE quotes SET date_resource = 'hall', date_on = $2::date WHERE id = $1`, q.quote, day)
		start := make(chan struct{})
		var wg sync.WaitGroup
		var body string
		var held bool
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, body = paidEvent(fmt.Sprintf("evt_%d", r), q.session, "")
		}()
		go func() {
			defer wg.Done()
			<-start
			held, _ = placeHold(s, "lawn", day, other.req, 1, time.Now().Add(48*time.Hour))
		}()
		close(start)
		wg.Wait()
		hall := count(t, e, `SELECT count(*) FROM dates WHERE resource = 'hall' AND date = $1::date AND state = 'booked'`, day)
		switch {
		case hall == 1 && !held && strings.Contains(body, `"paid"`):
		case hall == 0 && held && strings.Contains(body, `"lost_date"`):
		default:
			t.Fatalf("round %d: hall booked %d, lawn held %v, reply %s", r, hall, held, body)
		}
		if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date AND resource = 'lawn'`, day); n != 1 {
			t.Fatalf("round %d: %d lawn rows", r, n)
		}
	}
}
