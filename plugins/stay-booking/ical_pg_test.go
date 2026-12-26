package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// icalPG is a real-Postgres fixture with one feed whose calendar the test sets.
type icalPG struct {
	e      *pgEnvT
	rt     string
	plan   int64
	feed   int64
	body   string
	status int
}

func newICalPG(t *testing.T, units int) *icalPG {
	t.Helper()
	e := openPG(t)
	rt, plan := pgFixture(t, e, units)
	seed(t, e, `INSERT INTO stay_ical_feeds (room_type_id, channel, url, url_host, url_tail)
VALUES ($1, 'booking', $2, 'admin.booking.com', '.ics')`, rt, feedTestURL)
	p := &icalPG{e: e, rt: rt, plan: plan, status: 200}
	p.feed = count(t, e, `SELECT id FROM stay_ical_feeds`)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnHTTPFetch {
			return inner(fn, args, out)
		}
		return jsonInto(fmt.Sprintf(`{"status":%d,"body":%s}`, p.status, jsonText(p.body)), out)
	}
	return p
}

// calendar is a feed body with one all-day event per "uid check-in check-out".
func calendar(events ...string) string {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\n")
	for _, ev := range events {
		f := strings.Fields(ev)
		fmt.Fprintf(&b, "BEGIN:VEVENT\r\nUID:%s@example.test\r\nDTSTART;VALUE=DATE:%s\r\nDTEND;VALUE=DATE:%s\r\nSUMMARY:Reserved\r\nEND:VEVENT\r\n", f[0], f[1], f[2])
	}
	b.WriteString("END:VCALENDAR\r\n")
	return b.String()
}

// sync makes the feed due and runs the cron once.
func (p *icalPG) sync(t *testing.T) {
	t.Helper()
	seed(t, p.e, `UPDATE stay_ical_feeds SET next_due = now()`)
	runICal(newDeadline(icalBudget))
}

func (p *icalPG) icalNights(t *testing.T) int64 {
	return count(t, p.e, `SELECT count(*) FROM stay_nights WHERE ical_event_id IS NOT NULL AND source = 'ical' AND expires_at = 'infinity' AND hold_id IS NULL AND booking_id IS NULL`)
}

func TestICalImportPGPlacesAndIsIdempotent(t *testing.T) {
	p := newICalPG(t, 2)
	p.body = calendar("a 20270314 20270316", "b 20270316 20270318")
	p.sync(t)
	if n := p.icalNights(t); n != 4 {
		t.Fatalf("%d imported nights, want 4", n)
	}
	if n := count(t, p.e, `SELECT count(DISTINCT unit_id) FROM stay_nights`); n != 1 {
		t.Errorf("back-to-back stays use %d units, want the lowest one", n)
	}
	if n := count(t, p.e, `SELECT last_count FROM stay_ical_feeds`); n != 2 {
		t.Errorf("last_count = %d", n)
	}
	p.sync(t)
	if n := p.icalNights(t); n != 4 {
		t.Errorf("second run: %d nights", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_events`); n != 2 {
		t.Errorf("%d events", n)
	}

	// A UID that disappears releases its nights; a moved one is placed again.
	p.body = calendar("a 20270320 20270321")
	p.sync(t)
	if n := p.icalNights(t); n != 1 {
		t.Errorf("after move and removal: %d nights, want 1", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_nights WHERE night = '2027-03-20'`); n != 1 {
		t.Errorf("the moved event is not on its new night")
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_events`); n != 1 {
		t.Errorf("%d events after removal", n)
	}

	// A failed read keeps everything and records the reason.
	p.status = 500
	p.sync(t)
	if n := p.icalNights(t); n != 1 {
		t.Errorf("failed read changed the nights: %d", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_feeds WHERE last_error IS NOT NULL`); n != 1 {
		t.Error("no last_error after a failed read")
	}
}

func TestICalImportPGSkipsImpossibleDates(t *testing.T) {
	p := newICalPG(t, 1)
	p.body = calendar("zero 00000101 20270320", "a 20270314 20270316")
	p.sync(t)
	if n := p.icalNights(t); n != 2 {
		t.Fatalf("%d imported nights, want 2", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_feeds WHERE last_error IS NOT NULL`); n != 0 {
		t.Error("the feed failed on a year-0000 event")
	}
}

func TestICalImportPGClashesWithBooking(t *testing.T) {
	p := newICalPG(t, 1)
	seed(t, p.e, `INSERT INTO stay_nights (unit_id, night, booking_id) SELECT id, '2027-03-15', 1 FROM stay_units`)
	p.body = calendar("a 20270314 20270317")
	p.sync(t)
	if n := count(t, p.e, `SELECT count(*) FROM stay_nights WHERE night = '2027-03-15' AND booking_id = 1 AND ical_event_id IS NULL AND source = 'direct'`); n != 1 {
		t.Error("the booking night was changed")
	}
	if n := p.icalNights(t); n != 2 {
		t.Errorf("%d imported nights, want the 2 free ones", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_clashes WHERE night = '2027-03-15'`); n != 1 {
		t.Errorf("%d clash rows, want 1", n)
	}
	queued := func() int64 {
		return count(t, p.e, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'owner_channel_clash' AND ref_id = (SELECT id FROM stay_ical_events)`)
	}
	if n := queued(); n != 1 {
		t.Errorf("%d clash emails queued, want 1", n)
	}
	p.sync(t)
	if n := queued(); n != 1 {
		t.Errorf("%d clash emails after a repeated read, want 1", n)
	}
	// A sent email is deleted; the same clash does not queue another.
	seed(t, p.e, `DELETE FROM stay_mail_queue`)
	p.sync(t)
	if n := queued(); n != 0 {
		t.Errorf("%d clash emails re-queued for a standing clash", n)
	}
	// The clash clears when the night frees up.
	seed(t, p.e, `DELETE FROM stay_nights WHERE booking_id = 1`)
	p.sync(t)
	if n := p.icalNights(t); n != 3 {
		t.Errorf("%d imported nights after the booking went, want 3", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_clashes`); n != 0 {
		t.Errorf("%d clash rows left", n)
	}
}

// A channel night that lands on a live unpaid hold queues one email; a lapsed
// hold is taken over by the import and queues none.
func TestICalClashWithLiveHoldQueuesPG(t *testing.T) {
	for name, lapsed := range map[string]bool{"live hold": false, "lapsed hold": true} {
		p := newICalPG(t, 1)
		res, err := hold(stayReq(p.rt, p.plan, "2027-03-15", "2027-03-16"))
		if err != nil || res.Status != "held" {
			t.Fatalf("%s: hold = %+v, %v", name, res, err)
		}
		if lapsed {
			seed(t, p.e, `UPDATE stay_nights SET expires_at = now() - interval '1 minute'`)
			seed(t, p.e, `UPDATE stay_holds SET expires_at = now() - interval '1 minute'`)
		}
		p.body = calendar("a 20270314 20270317")
		p.sync(t)
		want := int64(1)
		if lapsed {
			want = 0
		}
		if n := count(t, p.e, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'owner_channel_clash'`); n != want {
			t.Errorf("%s: %d clash emails, want %d", name, n, want)
		}
		if lapsed {
			if n := p.icalNights(t); n != 3 {
				t.Errorf("%s: %d imported nights, want 3", name, n)
			}
		}
	}
}

// Two channels clashing with each other is no booking: clash rows, no email.
func TestICalClashWithOtherEventQueuesNothingPG(t *testing.T) {
	p := newICalPG(t, 1)
	seed(t, p.e, `INSERT INTO stay_ical_feeds (room_type_id, channel, url, url_host, url_tail)
VALUES ($1, 'airbnb', $2, 'admin.booking.com', '.ics')`, p.rt, "https://admin.booking.com/ical/room-2.ics")
	p.body = calendar("a 20270314 20270317")
	p.sync(t) // both feeds read the same calendar: the second finds the unit taken
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_clashes`); n == 0 {
		t.Fatal("no clash rows for two overlapping channel events")
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_mail_queue`); n != 0 {
		t.Errorf("%d emails queued for a clash between channels", n)
	}
}

func TestICalImportPGBlocksSearchAndHold(t *testing.T) {
	p := newICalPG(t, 1)
	p.body = calendar("a 20270314 20270316")
	p.sync(t)
	res, err := hold(stayReq(p.rt, p.plan, "2027-03-14", "2027-03-16"))
	if err != nil || res.Status != "unavailable" {
		t.Fatalf("hold over an imported night = %+v, %v", res, err)
	}
	res, err = hold(stayReq(p.rt, p.plan, "2027-03-15", "2027-03-17"))
	if err != nil || res.Status != "unavailable" {
		t.Fatalf("overlapping hold = %+v, %v", res, err)
	}
	offers, err := availability(availQuery{CheckIn: "2027-03-14", CheckOut: "2027-03-16", Adults: 2, RoomTypeID: p.rt})
	if err != nil || len(offers) == 0 {
		t.Fatalf("availability: %v %v", offers, err)
	}
	for _, o := range offers {
		if o.Available || o.FreeUnits != 0 {
			t.Errorf("offer %+v is bookable over an imported night", o)
		}
	}
	free, err := freeFrom([]string{p.rt}, stayQuery{CheckIn: "2027-03-14", CheckOut: "2027-03-16"})
	if err != nil || free[p.rt] != "2027-03-16" {
		t.Errorf("freeFrom = %v, %v; want the night after the import", free, err)
	}
	// The night right after is bookable.
	if res, err = hold(stayReq(p.rt, p.plan, "2027-03-16", "2027-03-18")); err != nil || res.Status != "held" {
		t.Errorf("hold after the import = %+v, %v", res, err)
	}
}

func TestICalImportPGTakesOverLapsedHold(t *testing.T) {
	p := newICalPG(t, 1)
	res, err := hold(stayReq(p.rt, p.plan, "2027-03-14", "2027-03-16"))
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	// A live hold wins over the import.
	p.body = calendar("a 20270314 20270316")
	p.sync(t)
	if n := p.icalNights(t); n != 0 {
		t.Fatalf("import took %d nights of a live hold", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_clashes`); n != 2 {
		t.Errorf("%d clashes, want 2", n)
	}
	// Once the hold has lapsed the nights are the import's.
	seed(t, p.e, `UPDATE stay_nights SET expires_at = now() - interval '1 minute' WHERE hold_id IS NOT NULL`)
	seed(t, p.e, `UPDATE stay_holds SET expires_at = now() - interval '1 minute'`)
	p.sync(t)
	if n := p.icalNights(t); n != 2 {
		t.Errorf("%d imported nights after the hold lapsed, want 2", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_clashes`); n != 0 {
		t.Errorf("%d clashes after takeover", n)
	}
}

// TestICalImportPGSurvivesMaintenance runs the writers that delete nights and
// checks they leave imported nights alone (every one filters on a hold or
// booking id, and a hold never takes over an 'infinity' night).
func TestICalImportPGSurvivesMaintenance(t *testing.T) {
	p := newICalPG(t, 2)
	p.body = calendar("a 20270314 20270316")
	p.sync(t)
	// A lapsed hold elsewhere, so the sweeps have work to do.
	res, err := hold(stayReq(p.rt, p.plan, "2027-05-10", "2027-05-12"))
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	seed(t, p.e, `UPDATE stay_nights SET expires_at = now() - interval '1 minute' WHERE hold_id IS NOT NULL`)
	seed(t, p.e, `UPDATE stay_holds SET expires_at = now() - interval '1 minute'`)
	never := func() bool { return false }
	if n, err := releaseLapsed(100); err != nil || n != 1 {
		t.Fatalf("releaseLapsed = %d, %v", n, err)
	}
	if err := expireHeldBookings(never); err != nil {
		t.Fatal(err)
	}
	if err := pruneOldBookings(1, never); err != nil {
		t.Fatal(err)
	}
	if n := p.icalNights(t); n != 2 {
		t.Errorf("%d imported nights after maintenance, want 2", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_nights WHERE hold_id IS NOT NULL`); n != 0 {
		t.Errorf("%d hold nights left", n)
	}
	// Cancelling the lapsed hold's nights must not have moved the import.
	if n := count(t, p.e, `SELECT count(*) FROM stay_nights WHERE night IN ('2027-03-14','2027-03-15') AND source = 'ical'`); n != 2 {
		t.Errorf("imported nights moved")
	}
}

func TestICalImportPGHoldRace(t *testing.T) {
	p := newICalPG(t, 1)
	heldRounds := int64(0)
	for i := range 10 {
		day := fmt.Sprintf("2027-04-%02d", 1+2*i)
		next := fmt.Sprintf("2027-04-%02d", 2+2*i)
		p.body = calendar(fmt.Sprintf("r%d %s %s", i, strings.ReplaceAll(day, "-", ""), strings.ReplaceAll(next, "-", "")))
		seed(t, p.e, `UPDATE stay_ical_feeds SET next_due = now()`)
		start := make(chan struct{})
		var wg sync.WaitGroup
		var res holdResult
		var herr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			res, herr = hold(stayReq(p.rt, p.plan, day, next))
		}()
		go func() {
			defer wg.Done()
			<-start
			runICal(newDeadline(icalBudget))
		}()
		close(start)
		wg.Wait()
		if herr != nil {
			t.Fatalf("round %d: %v", i, herr)
		}
		rows := count(t, p.e, `SELECT count(*) FROM stay_nights WHERE night = $1::date`, day)
		imported := count(t, p.e, `SELECT count(*) FROM stay_nights WHERE night = $1::date AND ical_event_id IS NOT NULL`, day)
		clashes := count(t, p.e, `SELECT count(*) FROM stay_ical_clashes WHERE night = $1::date`, day)
		if rows != 1 {
			t.Fatalf("round %d: %d rows for the night, want exactly 1", i, rows)
		}
		if res.Status == "held" {
			heldRounds++
		}
		switch {
		case res.Status == "held" && (imported != 0 || clashes != 1):
			t.Errorf("round %d: hold won but imported=%d clashes=%d", i, imported, clashes)
		case res.Status != "held" && (imported != 1 || clashes != 0):
			t.Errorf("round %d: import won but imported=%d clashes=%d (hold %s)", i, imported, clashes, res.Status)
		}
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'owner_channel_clash'`); n != heldRounds {
		t.Errorf("%d clash emails for %d rounds the hold won", n, heldRounds)
	}
}

// feedDay is the compact date n days from the hotel's today, as a feed writes it.
func feedDay(n int) string {
	s, _ := readFlowSettings()
	return now().In(s.Loc).AddDate(0, 0, n).Format("20060102")
}

func TestICalImportPGLongStayUnderWayKeepsItsNights(t *testing.T) {
	p := newICalPG(t, 1)
	p.body = calendar("a " + feedDay(-60) + " " + feedDay(30))
	for i := 0; i < 2; i++ {
		p.sync(t)
		if n := p.icalNights(t); n != 30 {
			t.Fatalf("sync %d: %d nights, want the 30 still to come", i+1, n)
		}
		if n := count(t, p.e, `SELECT count(*) FROM stay_ical_events`); n != 1 {
			t.Fatalf("sync %d: %d events", i+1, n)
		}
	}
}

// An event that started yesterday keeps its real dates: it is not an arrival
// today and still shows its real length.
func TestICalImportPGStartedEventIsNotAnArrival(t *testing.T) {
	p := newICalPG(t, 1)
	p.body = calendar("a " + feedDay(-1) + " " + feedDay(2))
	for i := 0; i < 2; i++ {
		p.sync(t)
		if n := p.icalNights(t); n != 2 {
			t.Fatalf("sync %d: %d nights, want the 2 still to come", i+1, n)
		}
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_events WHERE check_in = $1::date AND check_out = $2::date`,
		now().AddDate(0, 0, -1).Format(dateLayout), now().AddDate(0, 0, 2).Format(dateLayout)); n != 1 {
		t.Fatalf("the event row does not keep the feed's dates")
	}
	_, body := adminGet(t, "/admin/today", asEditor, nil)
	if body["arriving"] != 0.0 {
		t.Errorf("an event under way is listed as arriving: %v", body)
	}
}

// A grown event puts its new nights on the unit it already holds, even when a
// lower-id unit has become free.
func TestICalImportPGGrownEventStaysOnItsUnit(t *testing.T) {
	p := newICalPG(t, 2)
	d := func(n int) string { return now().AddDate(0, 0, n).Format(dateLayout) }
	seedBookingNights(t, p.e, "BLOCK001", "confirmed", "101", "Ito", d(0), d(1))
	p.body = calendar("a " + feedDay(0) + " " + feedDay(2))
	p.sync(t) // 101 is taken on the first night, so the event goes to 102
	seed(t, p.e, `DELETE FROM stay_nights WHERE booking_id IS NOT NULL`)
	p.body = calendar("a " + feedDay(0) + " " + feedDay(4))
	p.sync(t)
	if n := count(t, p.e, `SELECT count(*) FROM stay_nights n JOIN stay_units u ON u.id = n.unit_id WHERE n.ical_event_id IS NOT NULL AND u.label = '102'`); n != 4 {
		t.Errorf("%d nights on unit 102, want all 4", n)
	}
}

func TestICalImportPGEventThatBecameLongIsNotReleased(t *testing.T) {
	p := newICalPG(t, 1)
	p.body = calendar("a " + feedDay(2) + " " + feedDay(5))
	p.sync(t)
	if n := p.icalNights(t); n != 3 {
		t.Fatalf("%d nights, want 3", n)
	}
	p.body = calendar("a " + feedDay(2) + " " + feedDay(150))
	p.sync(t)
	if n := p.icalNights(t); n != 148 {
		t.Errorf("%d nights after the event grew, want 148", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_events`); n != 1 {
		t.Errorf("%d events", n)
	}
}

func TestICalImportPGLongOwnerBlockStaysBlocked(t *testing.T) {
	p := newICalPG(t, 1)
	p.body = calendar("owner " + feedDay(10) + " " + feedDay(210))
	for i := 0; i < 2; i++ {
		p.sync(t)
		if n := p.icalNights(t); n != 200 {
			t.Fatalf("sync %d: %d nights, want 200", i+1, n)
		}
	}
}

// An event cut at the horizon slides by a day every day. The nights it keeps
// are not deleted and placed again: only the first goes and one is added.
func TestICalImportPGSlidingHorizonLeavesKeptNightsAlone(t *testing.T) {
	p := newICalPG(t, 1)
	p.body = calendar("a " + feedDay(0) + " " + feedDay(900))
	p.sync(t)
	if n := p.icalNights(t); n != icalHorizonDays {
		t.Fatalf("%d nights, want %d", n, icalHorizonDays)
	}
	version := func() map[string]string {
		rows, err := p.e.pool.Query(context.Background(), `SELECT night::text, xmin::text FROM `+p.e.schema+`.stay_nights`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		m := map[string]string{}
		for rows.Next() {
			var night, xmin string
			if err := rows.Scan(&night, &xmin); err != nil {
				t.Fatal(err)
			}
			m[night] = xmin
		}
		return m
	}
	before := version()
	first := feedDay(0)

	orig := now
	now = func() time.Time { return orig().AddDate(0, 0, 1) }
	t.Cleanup(func() { now = orig })
	p.sync(t)
	after := version()
	if n := p.icalNights(t); n != icalHorizonDays {
		t.Fatalf("next day: %d nights, want %d", n, icalHorizonDays)
	}
	kept, added := 0, 0
	for night, xmin := range after {
		old, was := before[night]
		switch {
		case !was:
			added++
		case old != xmin:
			t.Errorf("night %s was rewritten", night)
		default:
			kept++
		}
	}
	if kept != icalHorizonDays-1 || added != 1 {
		t.Errorf("kept %d, added %d; want %d and 1", kept, added, icalHorizonDays-1)
	}
	if _, still := after[first[:4]+"-"+first[4:6]+"-"+first[6:]]; still {
		t.Error("the night that is now past is still held")
	}
}

func TestICalEchoPG(t *testing.T) {
	p := newICalPG(t, 1)
	seed(t, p.e, `UPDATE stay_room_types SET stay_kind = 'entire_place' WHERE id = $1`, p.rt)
	seed(t, p.e, `INSERT INTO stay_nights (unit_id, night, booking_id) SELECT id, d::date, 1 FROM stay_units, generate_series('2027-03-10'::date, '2027-03-13', interval '1 day') d`)
	// A channel reads our export back: same dates under its own UID, and ours.
	p.body = calendar("a 20270310 20270314", "b 20270310 20270314")
	p.sync(t)
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_events`); n != 0 {
		t.Errorf("%d event rows for an echo, want 0", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_clashes`); n != 0 {
		t.Errorf("%d clash rows for an echo, want 0", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_feeds WHERE last_ok_at IS NOT NULL AND last_error IS NULL`); n != 1 {
		t.Error("the read was not recorded as good")
	}
	// An event stored before the filter existed stays, with its clashes: it is
	// never reclassified, whatever its dates.
	seed(t, p.e, `INSERT INTO stay_ical_events (feed_id, uid, check_in, check_out) VALUES ($1, 'old@example.test', '2027-03-10', '2027-03-14')`, p.feed)
	p.body = calendar("old 20270310 20270314")
	p.sync(t)
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_events`); n != 1 {
		t.Errorf("%d event rows after the next read, want the stored one", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_clashes`); n != 4 {
		t.Errorf("%d clashes for the stored event, want 4", n)
	}
	p.sync(t)
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_events`); n != 1 {
		t.Errorf("%d event rows after a second read, want 1", n)
	}
}

// TestICalEchoHoldIsNotEchoPG: a channel booking on the dates of a live hold
// is a real double booking, not an echo, and stays after the hold is paid.
func TestICalEchoHoldIsNotEchoPG(t *testing.T) {
	p := newICalPG(t, 1)
	seed(t, p.e, `UPDATE stay_room_types SET stay_kind = 'entire_place' WHERE id = $1`, p.rt)
	res, err := hold(stayReq(p.rt, p.plan, "2027-03-14", "2027-03-16"))
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	p.body = calendar("a 20270314 20270316")
	p.sync(t)
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_events`); n != 1 {
		t.Fatalf("%d event rows, want 1", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_clashes`); n != 2 {
		t.Errorf("%d clashes, want 2", n)
	}
	// The hold turns into a booking with the same run: the event stays.
	seed(t, p.e, `UPDATE stay_nights SET booking_id = 1, hold_id = NULL, expires_at = 'infinity' WHERE hold_id IS NOT NULL`)
	p.sync(t)
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_events`); n != 1 {
		t.Errorf("%d event rows after the booking, want 1", n)
	}
}

// TestICalEchoRoomsNoDateRulePG: on a room type (not a whole home) equal dates
// are no echo; only our UID is.
func TestICalEchoRoomsNoDateRulePG(t *testing.T) {
	p := newICalPG(t, 1)
	seed(t, p.e, `INSERT INTO stay_nights (unit_id, night, booking_id) SELECT id, d::date, 1 FROM stay_units, generate_series('2027-03-10'::date, '2027-03-13', interval '1 day') d`)
	p.body = calendar("a 20270310 20270314")
	p.sync(t)
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_events`); n != 1 {
		t.Errorf("%d event rows for a room type, want 1", n)
	}
}
