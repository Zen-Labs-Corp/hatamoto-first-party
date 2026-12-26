package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// sleepingFeeds makes fetches take as long as their timeout and then fail,
// like a channel that does not answer; every fetch moves the fake clock.
type sleepingFeeds struct {
	timeouts []int
	clock    *time.Time
}

// installSleepingFeeds replaces the clock and wraps http.fetch.
func installSleepingFeeds(t *testing.T, start time.Time) *sleepingFeeds {
	t.Helper()
	s := &sleepingFeeds{clock: &start}
	orig := now
	now = func() time.Time { return *s.clock }
	t.Cleanup(func() { now = orig })
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnHTTPFetch {
			return inner(fn, args, out)
		}
		ms := args.(map[string]any)["timeout_ms"].(int)
		s.timeouts = append(s.timeouts, ms)
		*s.clock = s.clock.Add(time.Duration(ms) * time.Millisecond)
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "timeout"}
	}
	t.Cleanup(func() { callHost = inner })
	return s
}

// staleFeedsAnswer is n feeds of a home with a taken slot, as staleFeedsSQL
// would answer.
func staleFeedsAnswer(n int) string {
	var parts []string
	for i := 1; i <= n; i++ {
		parts = append(parts, fmt.Sprintf(`{"id":%d,"room_type_id":"h1","url":"https://www.airbnb.com/calendar/ical/%d.ics"}`, i, i))
	}
	return `{"slot":"fs:1","stamp":"2027-01-01 12:00:00+00","busy":false,"feeds":[` + strings.Join(parts, ",") + "]}"
}

func TestFreshReadIsBoundedAndTouchesNothing(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == staleFeedsSQL {
			return staleFeedsAnswer(4), nil
		}
		return "null", nil
	}
	start := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	s := installSleepingFeeds(t, start)
	if freshRead("h1", time.UTC, "2027-01-01") {
		t.Error("freshRead reported another reader after reading itself")
	}

	if len(s.timeouts) != 1 {
		t.Fatalf("%d fetches, want 1 (the others have no time left): %v", len(s.timeouts), s.timeouts)
	}
	if s.timeouts[0] > 2000 || s.timeouts[0] < minCallLeftMS {
		t.Errorf("timeout_ms %d, want 1500..2000", s.timeouts[0])
	}
	if spent := s.clock.Sub(start); spent > 2*time.Second {
		t.Errorf("spent %v, want at most 2s", spent)
	}
	calls := h.dbCalls()
	if len(calls) != 2 || calls[0].sql != staleFeedsSQL || calls[1].sql != releaseFreshSQL {
		t.Fatalf("db calls %d, want the claim then the release", len(calls))
	}
	if a := calls[1].args; len(a) != 3 || a[0] != "fs:1" || a[1] != "2027-01-01 12:00:00+00" || a[2] != "{2,3,4}" {
		t.Errorf("release args %v, want the slot, its stamp and the 3 unreached feeds", a)
	}
	kept := 0
	for _, l := range h.logs {
		if l == "stay-booking fresh read: kept stored data" {
			kept++
		} else {
			t.Errorf("unexpected log %q", l)
		}
	}
	if kept != 1 {
		t.Errorf("%d log lines, want 1", kept)
	}
}

func TestFreshReadNoSlotNoFetch(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"slot":null,"stamp":null,"busy":true,"feeds":[]}`, nil
	}
	s := installSleepingFeeds(t, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	freshRead("h1", time.UTC, "2027-01-01")
	if len(s.timeouts) != 0 {
		t.Errorf("fetched %v without a slot", s.timeouts)
	}
	if calls := h.dbCalls(); len(calls) != 2 || calls[1].sql != freshReadingSQL {
		t.Errorf("%d db calls, want the claim then the reader check", len(calls))
	}
	if len(h.logs) != 1 || h.logs[0] != "stay-booking fresh read: kept stored data" {
		t.Errorf("logs %v, want the one fixed line", h.logs)
	}
}

func TestFreshReadNoStaleFeedsNoFetch(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"slot":null,"stamp":null,"busy":false,"feeds":[]}`, nil }
	s := installSleepingFeeds(t, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	freshRead("h1", time.UTC, "2027-01-01")
	if len(s.timeouts) != 0 || len(h.logs) != 0 {
		t.Errorf("fetches %v logs %v for no stale feed", s.timeouts, h.logs)
	}
	if !strings.Contains(staleFeedsSQL, "interval '5 minutes'") || freshStale != 5*time.Minute {
		t.Error("the stale age is not 5 minutes")
	}
}

func TestFreshReadFailsOpenOnDatabaseError(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	s := installSleepingFeeds(t, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	freshRead("h1", time.UTC, "2027-01-01")
	if len(s.timeouts) != 0 {
		t.Error("fetched after a database error")
	}
}

func TestEarlier(t *testing.T) {
	a, b := newDeadline(time.Second), newDeadline(2*time.Second)
	if earlier(a, b) != a || earlier(b, a) != a || earlier(deadline{}, b) != b || earlier(a, deadline{}) != a {
		t.Error("earlier does not pick the sooner deadline")
	}
}

// TestFreshReadPG: a feed read more than 5 minutes ago is read before the hold
// and its nights are taken; one read 4 minutes ago is left alone.
func TestFreshReadPG(t *testing.T) {
	p := newICalPG(t, 1)
	p.body = calendar("a 20270314 20270316")
	seed(t, p.e, `UPDATE stay_ical_feeds SET last_ok_at = now() - interval '4 minutes'`)
	freshRead(p.rt, time.UTC, "2027-01-01")
	if n := p.icalNights(t); n != 0 {
		t.Fatalf("a feed read 4 minutes ago was read again (%d nights)", n)
	}
	seed(t, p.e, `UPDATE stay_ical_feeds SET last_ok_at = now() - interval '6 minutes'`)
	freshRead(p.rt, time.UTC, "2027-01-01")
	if n := p.icalNights(t); n != 2 {
		t.Fatalf("%d imported nights after the fresh read, want 2", n)
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_feeds WHERE last_ok_at > now() - interval '1 minute' AND fail_count = 0`); n != 1 {
		t.Error("the good fresh read was not recorded")
	}
	if res, err := hold(stayReq(p.rt, p.plan, "2027-03-14", "2027-03-16")); err != nil || res.Status == "held" {
		t.Errorf("hold of the nights taken on the channel = %+v, %v", res, err)
	}
}

// TestFreshReadFailurePG: a feed that fails is left as it was: no count, no mail.
func TestFreshReadFailurePG(t *testing.T) {
	p := newICalPG(t, 1)
	p.status = 500
	seed(t, p.e, `UPDATE stay_ical_feeds SET last_ok_at = now() - interval '6 minutes', fail_count = 1`)
	freshRead(p.rt, time.UTC, "2027-01-01")
	if n := count(t, p.e, `SELECT count(*) FROM stay_ical_feeds WHERE fail_count = 1 AND last_error IS NULL AND last_ok_at < now() - interval '5 minutes'`); n != 1 {
		t.Error("the failed fresh read changed the feed row")
	}
	if n := count(t, p.e, `SELECT count(*) FROM stay_mail_queue`); n != 0 {
		t.Errorf("%d mails queued by a fresh read", n)
	}
}

// TestFreshReadBackOffPG: a feed that keeps failing is read once per 5 minutes,
// not on every hold; two holds in a row fetch it once.
func TestFreshReadBackOffPG(t *testing.T) {
	p := newICalPG(t, 1)
	p.status = 500
	seed(t, p.e, `UPDATE stay_ical_feeds SET last_ok_at = now() - interval '6 minutes'`)
	var fetches int
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnHTTPFetch {
			fetches++
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	freshRead(p.rt, time.UTC, "2027-01-01")
	freshRead(p.rt, time.UTC, "2027-01-01")
	if fetches != 1 {
		t.Fatalf("%d fetches for two holds on a failing feed, want 1", fetches)
	}
	seed(t, p.e, `UPDATE stay_meta SET value = (now() - interval '6 minutes')::text WHERE key LIKE 'fr:%'`)
	freshRead(p.rt, time.UTC, "2027-01-01")
	if fetches != 2 {
		t.Fatalf("%d fetches after the back-off, want 2", fetches)
	}
}

// TestFreshReadReportsOtherReader: a request that reads nothing says so when
// another request is reading a feed of the room type, and fails open.
func TestFreshReadReportsOtherReader(t *testing.T) {
	for name, tc := range map[string]struct {
		answer string
		err    error
		want   bool
	}{
		"other reader": {answer: "true", want: true},
		"no reader":    {answer: "false", want: false},
		"error":        {err: fmt.Errorf("db down"), want: false},
	} {
		h := newFakeHost(t)
		h.answer = func(c call) (string, error) {
			if c.sql == freshReadingSQL {
				return tc.answer, tc.err
			}
			return `{"slot":null,"stamp":null,"busy":false,"feeds":[]}`, nil
		}
		s := installSleepingFeeds(t, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
		if got := freshRead("h1", time.UTC, "2027-01-01"); got != tc.want {
			t.Errorf("%s: freshRead = %v, want %v", name, got, tc.want)
		}
		if len(s.timeouts) != 0 {
			t.Errorf("%s: fetched %v while another request reads", name, s.timeouts)
		}
	}
}
