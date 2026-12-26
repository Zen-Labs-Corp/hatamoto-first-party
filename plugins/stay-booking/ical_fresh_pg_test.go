package main

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"hatamoto.dev/sdk"
)

// fetchCounter counts http.fetch calls on top of the current host.
func fetchCounter(t *testing.T) *int {
	t.Helper()
	var n int
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnHTTPFetch {
			n++
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	return &n
}

// slotsInUse counts the fresh-read slots taken less than 10 seconds ago.
func slotsInUse(t *testing.T, p *icalPG) int64 {
	t.Helper()
	return count(t, p.e, `SELECT count(*) FROM stay_meta WHERE key LIKE 'fs:%' AND value::timestamptz >= now() - interval '10 seconds'`)
}

// TestFreshReadSlotsTakenPG: with both slots taken, a stale feed is not
// fetched and stays stale.
func TestFreshReadSlotsTakenPG(t *testing.T) {
	p := newICalPG(t, 1)
	p.body = calendar("a 20270314 20270316")
	seed(t, p.e, `UPDATE stay_ical_feeds SET last_ok_at = now() - interval '6 minutes'`)
	seed(t, p.e, `INSERT INTO stay_meta (key, value) VALUES ('fs:1', now()::text), ('fs:2', now()::text)`)
	fetches := fetchCounter(t)
	freshRead(p.rt, time.UTC, "2027-01-01")
	if *fetches != 0 || p.icalNights(t) != 0 {
		t.Fatalf("%d fetches, %d nights with no free slot", *fetches, p.icalNights(t))
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_meta WHERE key LIKE 'fr:%'`); n != 0 {
		t.Errorf("%d feed claims taken without a slot", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_feeds WHERE last_ok_at < now() - interval '5 minutes'`); n != 1 {
		t.Error("the feed is not still stale")
	}
}

// TestFreshReadSlotLeaseExpiresPG: slots older than the 10 s lease are free,
// are used, and are released after the read.
func TestFreshReadSlotLeaseExpiresPG(t *testing.T) {
	p := newICalPG(t, 1)
	p.body = calendar("a 20270314 20270316")
	seed(t, p.e, `UPDATE stay_ical_feeds SET last_ok_at = now() - interval '6 minutes'`)
	seed(t, p.e, `INSERT INTO stay_meta (key, value) VALUES ('fs:1', (now() - interval '11 seconds')::text), ('fs:2', (now() - interval '11 seconds')::text)`)
	fetches := fetchCounter(t)
	freshRead(p.rt, time.UTC, "2027-01-01")
	if *fetches != 1 || p.icalNights(t) != 2 {
		t.Fatalf("%d fetches, %d nights after the lease ran out, want 1 and 2", *fetches, p.icalNights(t))
	}
	if n := slotsInUse(t, p); n != 0 {
		t.Errorf("%d slots still in use after the read", n)
	}
}

// TestFreshReadUnclaimsUnreachedPG: feeds not reached for lack of time lose
// their claim; the one that was fetched (and failed) keeps it.
func TestFreshReadUnclaimsUnreachedPG(t *testing.T) {
	p := newICalPG(t, 1)
	seed(t, p.e, `INSERT INTO stay_ical_feeds (room_type_id, channel, url, url_host, url_tail) VALUES
($1, 'airbnb', 'https://www.airbnb.com/calendar/ical/2.ics', 'www.airbnb.com', '.ics'),
($1, 'vrbo', 'https://www.vrbo.com/icalendar/3.ics', 'www.vrbo.com', '.ics')`, p.rt)
	s := installSleepingFeeds(t, time.Now())
	freshRead(p.rt, time.UTC, "2027-01-01")
	if len(s.timeouts) != 1 {
		t.Fatalf("%d fetches, want 1", len(s.timeouts))
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_meta WHERE key = 'fr:' || $1::bigint`, p.feed); n != 1 {
		t.Error("the fetched feed lost its claim")
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_meta WHERE key LIKE 'fr:%'`); n != 1 {
		t.Errorf("%d claims after the read, want 1", n)
	}
	if n := slotsInUse(t, p); n != 0 {
		t.Errorf("%d slots still in use", n)
	}
	// The next hold reads the feeds that were not reached.
	freshRead(p.rt, time.UTC, "2027-01-01")
	if len(s.timeouts) != 2 {
		t.Errorf("%d fetches after the second hold, want 2", len(s.timeouts))
	}
}

// TestFreshReadFailingFeedReadOncePG: a failing feed is fetched once for two
// holds, and the slot is free again after each.
func TestFreshReadFailingFeedReadOncePG(t *testing.T) {
	p := newICalPG(t, 1)
	p.status = 500
	seed(t, p.e, `UPDATE stay_ical_feeds SET last_ok_at = now() - interval '6 minutes'`)
	fetches := fetchCounter(t)
	freshRead(p.rt, time.UTC, "2027-01-01")
	freshRead(p.rt, time.UTC, "2027-01-01")
	if *fetches != 1 {
		t.Fatalf("%d fetches for two holds, want 1", *fetches)
	}
	if n := slotsInUse(t, p); n != 0 {
		t.Errorf("%d slots still in use", n)
	}
}

// TestFreshReadNoStaleFeedNoSlotPG: nothing to read, no slot row written.
func TestFreshReadNoStaleFeedNoSlotPG(t *testing.T) {
	p := newICalPG(t, 1)
	seed(t, p.e, `UPDATE stay_ical_feeds SET last_ok_at = now()`)
	fetches := fetchCounter(t)
	freshRead(p.rt, time.UTC, "2027-01-01")
	if *fetches != 0 {
		t.Errorf("%d fetches for a fresh feed", *fetches)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_meta WHERE key LIKE 'fs:%' OR key LIKE 'fr:%'`); n != 0 {
		t.Errorf("%d slot or claim rows for a hold with nothing to read", n)
	}
}

// TestFreshReadForeignMetaRowsPG: stay_meta also holds rows that are not
// timestamps (the hmac key, form tokens in ms, once-markers). With sequential
// scans only, the claim must still work and never cast those values.
func TestFreshReadForeignMetaRowsPG(t *testing.T) {
	p := newICalPG(t, 1)
	p.body = calendar("a 20270314 20270316")
	seed(t, p.e, `UPDATE stay_ical_feeds SET last_ok_at = now() - interval '6 minutes'`)
	seed(t, p.e, `INSERT INTO stay_meta (key, value) VALUES ('hmac', 'deadbeefcafe'), ('ft:x', '1893456000000'), ('bu:1', 'x'), ('gm:1', 'x')`)
	ctx := context.Background()
	var conns []*pgxpool.Conn
	for i := 0; i < int(p.e.pool.Config().MaxConns); i++ {
		c, err := p.e.pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Exec(ctx, `SET enable_indexscan = off; SET enable_bitmapscan = off`); err != nil {
			t.Fatal(err)
		}
		conns = append(conns, c)
	}
	for _, c := range conns {
		c.Release()
	}
	t.Cleanup(func() {
		for range conns {
			if c, err := p.e.pool.Acquire(ctx); err == nil {
				_, _ = c.Exec(ctx, `RESET enable_indexscan; RESET enable_bitmapscan`)
				c.Release()
			}
		}
	})
	fetches := fetchCounter(t)
	freshRead(p.rt, time.UTC, "2027-01-01")
	if *fetches != 1 || p.icalNights(t) != 2 {
		t.Fatalf("%d fetches, %d nights with other rows in stay_meta, want 1 and 2", *fetches, p.icalNights(t))
	}
}

// TestFreshReadSeesOtherReaderPG: a fresh claim without a good read since
// means another request is reading; an older claim or a later good read does
// not. Nothing is fetched here in any case.
func TestFreshReadSeesOtherReaderPG(t *testing.T) {
	p := newICalPG(t, 1)
	p.body = calendar("a 20270314 20270316")
	seed(t, p.e, `UPDATE stay_ical_feeds SET last_ok_at = now() - interval '6 minutes'`)
	seed(t, p.e, `INSERT INTO stay_meta (key, value) SELECT 'fr:' || id, now()::text FROM stay_ical_feeds`)
	fetches := fetchCounter(t)
	if !freshRead(p.rt, time.UTC, "2027-01-01") || *fetches != 0 {
		t.Fatalf("a claim just taken was not seen (fetches %d)", *fetches)
	}
	seed(t, p.e, `UPDATE stay_meta SET value = (now() - interval '10 seconds')::text WHERE key LIKE 'fr:%'`)
	if freshRead(p.rt, time.UTC, "2027-01-01") || *fetches != 0 {
		t.Errorf("a claim older than 5 seconds counted as a reader (fetches %d)", *fetches)
	}
	seed(t, p.e, `UPDATE stay_meta SET value = now()::text WHERE key LIKE 'fr:%'`)
	seed(t, p.e, `UPDATE stay_ical_feeds SET last_ok_at = now() + interval '1 second'`)
	if freshRead(p.rt, time.UTC, "2027-01-01") {
		t.Error("a good read after the claim still counted as a reader")
	}
}
