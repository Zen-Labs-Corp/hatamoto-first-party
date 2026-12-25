package main

import (
	"testing"
	"time"
)

// failFeed runs one read of the feed while the channel answers 500.
func (p *icalPG) failFeed(t *testing.T) {
	t.Helper()
	p.status = 500
	if err := syncFeed(feedRow{ID: p.feed, RoomTypeID: p.rt, URL: feedTestURL}, time.UTC, "2027-01-01", newDeadline(icalBudget)); err != nil {
		t.Fatal(err)
	}
}

// TestFeedAlertPG: the third failure in a row queues one "broken" row, more
// failures none, the next good read one "recovered" row and a clean count.
func TestFeedAlertPG(t *testing.T) {
	p := newICalPG(t, 1)
	queued := func(kind string) int64 {
		return count(t, p.e, `SELECT count(*) FROM stay_mail_queue WHERE kind = $1 AND ref_id = $2`, kind, p.feed)
	}
	for i := 0; i < 2; i++ {
		p.failFeed(t)
	}
	if n := queued(mailOwnerFeedBroken); n != 0 {
		t.Fatalf("%d broken rows after 2 failures, want 0", n)
	}
	p.failFeed(t)
	if n := queued(mailOwnerFeedBroken); n != 1 {
		t.Fatalf("%d broken rows after 3 failures, want 1", n)
	}
	for i := 0; i < 10; i++ {
		p.failFeed(t)
	}
	if n := queued(mailOwnerFeedBroken); n != 1 {
		t.Errorf("%d broken rows after 13 failures, want 1", n)
	}
	if n := count(t, p.e, `SELECT fail_count FROM stay_ical_feeds WHERE id = $1`, p.feed); n != 13 {
		t.Errorf("fail_count %d, want 13", n)
	}

	// A storage error is no failure of the feed.
	p.status = 200
	p.body = calendar("a 20270314 20270316")
	seed(t, p.e, `ALTER TABLE stay_ical_events RENAME TO stay_ical_events_off`)
	err := syncFeed(feedRow{ID: p.feed, RoomTypeID: p.rt, URL: feedTestURL}, time.UTC, "2027-01-01", newDeadline(icalBudget))
	seed(t, p.e, `ALTER TABLE stay_ical_events_off RENAME TO stay_ical_events`)
	if err == nil {
		t.Fatal("expected a storage error")
	}
	if n := count(t, p.e, `SELECT fail_count FROM stay_ical_feeds WHERE id = $1`, p.feed); n != 13 {
		t.Errorf("fail_count %d after a storage error, want 13", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_feeds WHERE id = $1 AND alerted_at IS NOT NULL`, p.feed); n != 1 {
		t.Error("a storage error cleared the alert")
	}

	if err := syncFeed(feedRow{ID: p.feed, RoomTypeID: p.rt, URL: feedTestURL}, time.UTC, "2027-01-01", newDeadline(icalBudget)); err != nil {
		t.Fatal(err)
	}
	if n := queued(mailOwnerFeedRecovered); n != 1 {
		t.Errorf("%d recovered rows, want 1", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_feeds WHERE id = $1 AND fail_count = 0 AND alerted_at IS NULL`, p.feed); n != 1 {
		t.Error("the good read did not clear the count and the alert")
	}
	// A second good read queues nothing more.
	if err := syncFeed(feedRow{ID: p.feed, RoomTypeID: p.rt, URL: feedTestURL}, time.UTC, "2027-01-01", newDeadline(icalBudget)); err != nil {
		t.Fatal(err)
	}
	if n := queued(mailOwnerFeedRecovered); n != 1 {
		t.Errorf("%d recovered rows after a second read, want 1", n)
	}
}
