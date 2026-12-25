package main

import (
	"fmt"
	"testing"
	"time"
)

// seedResources fills resources_cache: hall (exclusive, covers lawn and bar),
// lawn and bar (single), as the cache refresh would.
func seedResources(t *testing.T, e *pgEnvT) {
	t.Helper()
	seed(t, e, `INSERT INTO resources_cache (slug, entry_id, name, capacity, exclusive, covers) VALUES
		('hall', 'e1', 'Hall', 120, true, '["lawn","bar"]'),
		('lawn', 'e2', 'Lawn', 40, false, '[]'),
		('bar', 'e3', 'Bar', 20, false, '[]')`)
}

func guardSettings() settings {
	return settings{Dates: cleanDates(rawDates{ResourceType: "room"})}
}

// seedRequests adds n requests and returns their ids.
func seedRequests(t *testing.T, e *pgEnvT, n int) []int64 {
	t.Helper()
	seed(t, e, `INSERT INTO customers (name, email, email_key) VALUES ('Priya Shah', 'priya@example.com', 'priya@example.com')`)
	ids := make([]int64, n)
	for i := range ids {
		seed(t, e, fmt.Sprintf(`INSERT INTO requests (form_id, form_slug, submission_id, customer_id, status, submitted_at)
			SELECT 'f', 'quote-request', 's%d', id, 'new', now() FROM customers`, i))
		ids[i] = count(t, e, fmt.Sprintf(`SELECT id FROM requests WHERE submission_id = 's%d'`, i))
	}
	return ids
}

// guardDay is a day inside the booking window, n days from today.
func guardDay(n int) string { return time.Now().AddDate(0, 0, 10+n).Format(dateLayout) }

func TestPGHoldGuardSequential(t *testing.T) {
	e := openPG(t)
	seedResources(t, e)
	s := guardSettings()
	reqs := seedRequests(t, e, 3)
	exp := time.Now().Add(7 * 24 * time.Hour)
	d := guardDay(0)

	mustHold := func(res, day string, req int64, want bool) {
		t.Helper()
		ok, err := placeHold(s, res, day, req, 1, exp)
		if err != nil || ok != want {
			t.Fatalf("hold %s %s = %v, %v, want %v", res, day, ok, err, want)
		}
	}
	mustHold("lawn", d, reqs[0], true)
	mustHold("lawn", d, reqs[1], false) // same key: refused, no error
	mustHold("bar", d, reqs[1], true)   // different single resource: fine
	mustHold("hall", d, reqs[2], false) // exclusive refused while lawn is held
	if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date`, d); n != 2 {
		t.Errorf("rows on %s = %d, want 2", d, n)
	}

	// An exclusive hold writes covered rows; releasing it removes them.
	d2 := guardDay(1)
	mustHold("hall", d2, reqs[0], true)
	if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date AND state = 'covered' AND parent_id IS NOT NULL`, d2); n != 2 {
		t.Errorf("covered rows = %d, want 2", n)
	}
	mustHold("lawn", d2, reqs[1], false) // covered resource refused
	id := count(t, e, `SELECT id FROM dates WHERE date = $1::date AND resource = 'hall'`, d2)
	if ok, err := releaseHold(id); !ok || err != nil {
		t.Fatalf("release = %v, %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date`, d2); n != 0 {
		t.Errorf("rows after release = %d, want 0", n)
	}
	mustHold("lawn", d2, reqs[1], true)

	// The quote learns its date when the hold is for a request that has a quote.
	seed(t, e, `INSERT INTO quotes (request_id) VALUES ($1)`, reqs[2])
	d3 := guardDay(2)
	mustHold("bar", d3, reqs[2], true)
	if n := count(t, e, `SELECT count(*) FROM quotes WHERE request_id = $1 AND date_resource = 'bar' AND date_on = $2::date`, reqs[2], d3); n != 1 {
		t.Error("quote did not get date_resource/date_on")
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE resource = 'bar' AND date = $1::date AND quote_id IS NOT NULL AND hold_version = 1`, d3); n != 1 {
		t.Error("hold did not store quote_id and hold_version")
	}
}

func TestPGCloseReopenAndUnknown(t *testing.T) {
	e := openPG(t)
	seedResources(t, e)
	s := guardSettings()
	reqs := seedRequests(t, e, 1)
	exp := time.Now().Add(24 * time.Hour)
	d := guardDay(0)

	if ok, err := closeDate(s, "lawn", d); !ok || err != nil {
		t.Fatalf("close = %v, %v", ok, err)
	}
	if ok, _ := closeDate(s, "lawn", d); ok {
		t.Error("closing twice changed a row")
	}
	if ok, err := placeHold(s, "lawn", d, reqs[0], 0, exp); ok || err != nil {
		t.Errorf("hold on a closed date = %v, %v", ok, err)
	}
	if ok, err := placeHold(s, "hall", d, reqs[0], 0, exp); ok || err != nil {
		t.Errorf("exclusive hold over a closed resource = %v, %v", ok, err)
	}
	id := count(t, e, `SELECT id FROM dates WHERE resource = 'lawn' AND date = $1::date`, d)
	if ok, err := reopenDate(id); !ok || err != nil {
		t.Fatalf("reopen = %v, %v", ok, err)
	}
	if ok, err := placeHold(s, "lawn", d, reqs[0], 0, exp); !ok || err != nil {
		t.Errorf("hold after reopen = %v, %v", ok, err)
	}
	if ok, err := placeHold(s, "ghost", guardDay(5), reqs[0], 0, exp); ok || err != nil {
		t.Errorf("hold on an unknown resource = %v, %v", ok, err)
	}
	// Close all: every free resource, the held one stays.
	if ok, err := closeDate(s, "", d); !ok || err != nil {
		t.Fatalf("close all = %v, %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE date = $1::date AND state = 'closed'`, d); n != 2 {
		t.Errorf("closed rows = %d, want 2 (hall and bar)", n)
	}
}

func TestPGExtendAndQueue(t *testing.T) {
	e := openPG(t)
	seedResources(t, e)
	s := guardSettings()
	reqs := seedRequests(t, e, 2)
	exp := time.Now().Add(24 * time.Hour).Truncate(time.Second)
	d := guardDay(0)
	if ok, err := placeHold(s, "lawn", d, reqs[0], 1, exp); !ok || err != nil {
		t.Fatal(ok, err)
	}
	seed(t, e, `UPDATE dates SET reminded_at = now(), warned_at = now()`)
	id := count(t, e, `SELECT id FROM dates`)
	if ok, err := extendHold(id, 3); !ok || err != nil {
		t.Fatalf("extend = %v, %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM dates WHERE id = $1 AND reminded_at IS NULL AND warned_at IS NULL
		AND expires_at = $2::timestamptz + interval '3 days'`, id, exp.UTC().Format(time.RFC3339)); n != 1 {
		t.Error("extend did not move expires_at and clear the reminder marks")
	}
	if ok, err := queueAdd("lawn", d, reqs[1]); !ok || err != nil {
		t.Fatalf("queue add = %v, %v", ok, err)
	}
	if ok, _ := queueAdd("lawn", d, reqs[1]); ok {
		t.Error("queued twice")
	}
	if ok, _ := queueAdd("lawn", d, reqs[0]); !ok {
		t.Error("second request not queued")
	}
	if n := count(t, e, `SELECT position FROM date_queue WHERE request_id = $1`, reqs[0]); n != 2 {
		t.Errorf("position = %d, want 2", n)
	}
	qid := count(t, e, `SELECT id FROM date_queue WHERE request_id = $1`, reqs[1])
	if ok, err := queueRemove(qid); !ok || err != nil {
		t.Fatalf("queue remove = %v, %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM date_queue`); n != 1 {
		t.Errorf("queue rows = %d, want 1", n)
	}
	// A closed row cannot be extended or released as a hold.
	if ok, _ := closeDate(s, "bar", d); !ok {
		t.Fatal("close bar")
	}
	cid := count(t, e, `SELECT id FROM dates WHERE resource = 'bar'`)
	if ok, _ := releaseHold(cid); ok {
		t.Error("release removed a closed row")
	}
	if ok, _ := extendHold(cid, 1); ok {
		t.Error("extend changed a closed row")
	}
}
