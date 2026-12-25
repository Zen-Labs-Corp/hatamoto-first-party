package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const feedTestURL = "https://admin.booking.com/ical/room-1.ics"

// icalFetchHost is a fake host with an http.fetch answer on top of newFakeHost.
// Each fetch moves the clock by tick. dueFeeds is the answer to the due-feeds
// query; events maps a UID to the answer of its upsert statement.
type icalFetchHost struct {
	*fakeHost
	status    int
	body      string
	truncated bool
	netErr    error
	tick      time.Duration
	clock     time.Time
	fetches   int
	dueFeeds  string
	events    map[string]string
	exports   string // the answer to the exported-runs query
}

func newICalFetchHost(t *testing.T) *icalFetchHost {
	h := &icalFetchHost{fakeHost: newFakeHost(t), status: 200, clock: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)}
	h.dueFeeds = fmt.Sprintf(`[{"id":1,"room_type_id":"courtyard","url":%q}]`, feedTestURL)
	orig := now
	now = func() time.Time { return h.clock }
	t.Cleanup(func() { now = orig })
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM stay_ical_feeds WHERE next_due"):
			return h.dueFeeds, nil
		case strings.Contains(c.sql, "'uids'"):
			return `{"kind":"entire_place","uids":[]}`, nil
		case strings.Contains(c.sql, "WITH act AS"):
			if h.exports != "" {
				return h.exports, nil
			}
			return "[]", nil
		case strings.Contains(c.sql, "INSERT INTO stay_ical_events"):
			if a, ok := h.events[c.args[1].(string)]; ok {
				return a, nil
			}
			return `{"id":7,"new":true,"placed":0,"clashes":0}`, nil
		}
		return "null", nil
	}
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnHTTPFetch {
			return inner(fn, args, out)
		}
		h.fetches++
		h.clock = h.clock.Add(h.tick)
		if h.netErr != nil {
			return h.netErr
		}
		return jsonInto(fmt.Sprintf(`{"status":%d,"body":%s,"truncated":%v}`, h.status, jsonText(h.body), h.truncated), out)
	}
	return h
}

// sqls returns the recorded statements that contain every word.
func (h *icalFetchHost) sqls(words ...string) []call {
	var out []call
	for _, c := range h.dbCalls() {
		ok := true
		for _, w := range words {
			ok = ok && strings.Contains(c.sql, w)
		}
		if ok {
			out = append(out, c)
		}
	}
	return out
}

func readTestdata(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestICalImportSyncsEvents(t *testing.T) {
	h := newICalFetchHost(t)
	h.body = readTestdata(t, "booking.ics")
	runICal(newDeadline(icalBudget))

	// Two live events: the past one and the cancelled one are dropped.
	if up := h.sqls("INSERT INTO stay_ical_events"); len(up) != 2 {
		t.Fatalf("%d event upserts, want 2", len(up))
	}
	if n := len(h.sqls("INSERT INTO stay_nights")); n != 2 {
		t.Errorf("%d placements, want 2", n)
	}
	if n := len(h.sqls("INSERT INTO stay_ical_clashes")); n != 2 {
		t.Errorf("%d clash writes, want 2", n)
	}
	rel := h.sqls("DELETE FROM stay_ical_events")
	if len(rel) != 1 {
		t.Fatalf("%d release statements", len(rel))
	}
	if uids, _ := rel[0].args[1].([]string); len(uids) != 2 || uids[0] != "bk-1001@example.test" || uids[1] != "bk-1002@example.test" {
		t.Errorf("kept uids = %v", rel[0].args[1])
	}
	ok := h.sqls("SET last_ok_at = now()")
	if len(ok) != 1 || ok[0].args[1] != 2 {
		t.Errorf("done update = %v", ok)
	}
	f := h.fakeHost
	for _, l := range f.logs {
		if strings.Contains(l, "example") || strings.Contains(l, "booking.com") {
			t.Errorf("log holds feed data: %q", l)
		}
	}
	if h.fetches != 1 {
		t.Errorf("%d fetches", h.fetches)
	}
}

func TestICalImportIgnoresOwnExport(t *testing.T) {
	h := newICalFetchHost(t)
	h.body = readTestdata(t, "echo.ics")
	// Our export says 10-14 April is taken: the second event repeats it.
	h.exports = `[{"first":"2027-04-10","end":"2027-04-14"}]`
	runICal(newDeadline(icalBudget))

	up := h.sqls("INSERT INTO stay_ical_events")
	if len(up) != 1 || up[0].args[1] != "air-3002@example.test" {
		t.Fatalf("event upserts = %v, want only the real booking", up)
	}
	if n := len(h.sqls("INSERT INTO stay_ical_clashes")); n != 1 {
		t.Errorf("%d clash writes, want the one of the real booking", n)
	}
	rel := h.sqls("DELETE FROM stay_ical_events")
	if len(rel) != 1 {
		t.Fatalf("%d release statements", len(rel))
	}
	if uids, _ := rel[0].args[1].([]string); len(uids) != 1 || uids[0] != "air-3002@example.test" {
		t.Errorf("kept uids = %v", rel[0].args[1])
	}
	if ok := h.sqls("SET last_ok_at = now()"); len(ok) != 1 || ok[0].args[1] != 1 {
		t.Errorf("done update = %v", ok)
	}
}

func TestICalImportUnchangedFeedWritesNoNights(t *testing.T) {
	h := newICalFetchHost(t)
	h.body = readTestdata(t, "booking.ics")
	done := `{"id":7,"new":false,"placed":2,"clashes":0}`
	h.events = map[string]string{"bk-1001@example.test": done, "bk-1002@example.test": done}
	runICal(newDeadline(icalBudget))
	if n := len(h.sqls("INSERT INTO stay_nights")) + len(h.sqls("INSERT INTO stay_ical_clashes")); n != 0 {
		t.Errorf("%d night or clash writes for an unchanged feed", n)
	}

	// A grown event (nothing placed yet) is placed, a half-placed one too, one with open clashes too.
	h = newICalFetchHost(t)
	h.body = readTestdata(t, "booking.ics")
	h.events = map[string]string{
		"bk-1001@example.test": `{"id":7,"new":false,"placed":0,"clashes":0}`,
		"bk-1002@example.test": `{"id":8,"new":false,"placed":1,"clashes":0}`,
	}
	runICal(newDeadline(icalBudget))
	if n := len(h.sqls("INSERT INTO stay_nights")); n != 2 {
		t.Errorf("%d placements, want 2", n)
	}
	h = newICalFetchHost(t)
	h.body = readTestdata(t, "booking.ics")
	one := `{"id":7,"new":false,"placed":1,"clashes":1}`
	h.events = map[string]string{"bk-1001@example.test": one, "bk-1002@example.test": one}
	runICal(newDeadline(icalBudget))
	if n := len(h.sqls("INSERT INTO stay_nights")); n != 2 {
		t.Errorf("%d placements for open clashes, want 2", n)
	}
}

func TestICalImportKeepsDataOnFailure(t *testing.T) {
	cases := map[string]func(h *icalFetchHost){
		"truncated": func(h *icalFetchHost) { h.truncated = true; h.body = readTestdata(t, "booking.ics") },
		"status":    func(h *icalFetchHost) { h.status = 500 },
		"html":      func(h *icalFetchHost) { h.body = "<html><body>maintenance</body></html>" },
		"network":   func(h *icalFetchHost) { h.netErr = errors.New("boom") },
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			h := newICalFetchHost(t)
			set(h)
			runICal(newDeadline(icalBudget))
			bad := h.sqls("SET last_error = $2")
			if len(bad) != 1 {
				t.Fatalf("%d error updates", len(bad))
			}
			if r, _ := bad[0].args[1].(string); r == "" || len(r) > 200 || strings.Contains(r, "booking.com") {
				t.Errorf("reason = %q", r)
			}
			for _, w := range []string{"DELETE FROM", "INSERT INTO stay_ical", "INSERT INTO stay_nights", "last_ok_at = now()"} {
				if n := len(h.sqls(w)); n != 0 {
					t.Errorf("%d statements with %q after a failed read", n, w)
				}
			}
		})
	}
}

func TestICalImportRefusesBadAddress(t *testing.T) {
	h := newICalFetchHost(t)
	h.dueFeeds = `[{"id":1,"room_type_id":"courtyard","url":"https://evil.example.test/a.ics"}]`
	runICal(newDeadline(icalBudget))
	if h.fetches != 0 || len(h.sqls("SET last_error = $2")) != 1 {
		t.Errorf("fetches %d, error updates %d", h.fetches, len(h.sqls("SET last_error = $2")))
	}
}

func TestICalImportBudget(t *testing.T) {
	h := newICalFetchHost(t)
	h.tick = time.Second
	h.body = "BEGIN:VCALENDAR\nEND:VCALENDAR\n"
	var feeds []string
	for i := 1; i <= 12; i++ {
		feeds = append(feeds, fmt.Sprintf(`{"id":%d,"room_type_id":"courtyard","url":%q}`, i, feedTestURL))
	}
	h.dueFeeds = "[" + strings.Join(feeds, ",") + "]"
	runICal(newDeadline(icalBudget))
	// A feed starts while 1.5 s or more of the 8 s are left: feeds at 8..2 s left.
	if got := len(h.sqls("SET last_ok_at = now()")); got != 7 || h.fetches != 7 {
		t.Errorf("synced %d feeds with %d fetches, want 7", got, h.fetches)
	}
}

func TestICalFeedHostOK(t *testing.T) {
	for host, want := range map[string]bool{
		"admin.booking.com": true, "ADMIN.Booking.com": true, "a.b.airbnb.com": true, "www.expedia.com": true,
		"www.vrbo.com": true, "calendar.google.com": true, "outlook.office365.com": true, "p42-caldav.icloud.com": true,
		"icloud.com": false, "outlook.live.com": false, "www.holidu.com": false, "www.hipcamp.com": false, "office365.com": false,
		"booking.com": false, "airbnb.com": false, "evil.booking.com.example.test": false,
		"notbooking.com": false, "mail.google.com": false, "google.com": false, "": false,
	} {
		if got := feedHostOK(host); got != want {
			t.Errorf("feedHostOK(%q) = %v, want %v", host, got, want)
		}
	}
	for raw, want := range map[string]bool{
		feedTestURL: true,
		"https://outlook.office365.com/owa/calendar/abc/def/calendar.ics": true,
		"https://p42-caldav.icloud.com/published/2/xyz":                   true,
		"https://icloud.com/x":                                   false,
		"https://outlook.live.com/x":                             false,
		"https://www.holidu.com/x":                               false,
		"webcal://p42-caldav.icloud.com/published/2/xyz":         false,
		"http://admin.booking.com/x":                             false,
		"https://user@admin.booking.com/x":                       false,
		"https://admin.booking.com:8443/x":                       false,
		"https://admin.booking.com/" + strings.Repeat("a", 2048): false,
	} {
		if got := feedURLOK(raw); got != want {
			t.Errorf("feedURLOK(%.40q) = %v, want %v", raw, got, want)
		}
	}
}

func TestICalImportSQLGuardWords(t *testing.T) {
	assertGuardWords(t, placeEventSQL)
}

// icalBodyOf builds a calendar of n one-night events starting at first (a
// YYYYMMDD day, counted forward by day).
func icalBodyOf(n int, uidPrefix string, first time.Time) string {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\n")
	for i := 0; i < n; i++ {
		d := first.AddDate(0, 0, i%300)
		fmt.Fprintf(&b, "BEGIN:VEVENT\r\nUID:%s%d\r\nDTSTART;VALUE=DATE:%s\r\nDTEND;VALUE=DATE:%s\r\nEND:VEVENT\r\n",
			uidPrefix, i, d.Format(icsDate), d.AddDate(0, 0, 1).Format(icsDate))
	}
	return b.String() + "END:VCALENDAR\r\n"
}

func TestICalImportPastEventsDoNotCountTowardCap(t *testing.T) {
	h := newICalFetchHost(t)
	// 2100 past events first, then 3 future ones: the future ones must be kept.
	h.body = strings.TrimSuffix(icalBodyOf(2100, "old", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), "END:VCALENDAR\r\n") +
		strings.TrimPrefix(icalBodyOf(3, "new", time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)), "BEGIN:VCALENDAR\r\n")
	runICal(newDeadline(icalBudget))
	if n := len(h.sqls("INSERT INTO stay_ical_events")); n != 3 {
		t.Fatalf("%d event upserts, want 3", n)
	}
	if len(h.sqls("SET last_ok_at = now()")) != 1 {
		t.Error("sync did not finish")
	}
}

func TestICalImportOverCapIsAnError(t *testing.T) {
	h := newICalFetchHost(t)
	h.body = icalBodyOf(maxICalStays+1, "ev", time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC))
	runICal(newDeadline(icalBudget))
	if len(h.sqls("SET last_error = $2")) != 1 {
		t.Fatal("no last_error recorded")
	}
	for _, w := range []string{"DELETE FROM", "INSERT INTO stay_ical", "INSERT INTO stay_nights", "last_ok_at = now()"} {
		if n := len(h.sqls(w)); n != 0 {
			t.Errorf("%d statements with %q after an over-cap feed", n, w)
		}
	}
}

func icalOneEvent(uid, in, out string) string {
	return "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTART;VALUE=DATE:" + in + "\r\nDTEND;VALUE=DATE:" + out + "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
}

func TestICalImportKeepsLongEventsClamped(t *testing.T) { // today 2027-01-01
	for name, c := range map[string][6]string{
		"stay under way":   {"20261001", "20270115", "2026-10-01", "2027-01-15", "2027-01-01", "2027-01-15"},
		"owner block":      {"20270301", "20270918", "2027-03-01", "2027-09-18", "2027-03-01", "2027-09-18"}, // 200 nights
		"until 2099":       {"20270301", "20991231", "2027-03-01", "2099-12-31", "2027-03-01", "2028-12-31"},
		"started long ago": {"20250101", "20270110", "2025-01-01", "2027-01-10", "2027-01-01", "2027-01-10"},
	} {
		t.Run(name, func(t *testing.T) {
			h := newICalFetchHost(t)
			h.body = icalOneEvent("x", c[0], c[1])
			runICal(newDeadline(icalBudget))
			up := h.sqls("INSERT INTO stay_ical_events")
			if len(up) != 1 || up[0].args[3] != c[2] || up[0].args[4] != c[3] || up[0].args[5] != c[4] || up[0].args[6] != c[5] {
				t.Fatalf("upserts = %+v, want the row %s..%s and the nights %s..%s", up, c[2], c[3], c[4], c[5])
			}
			del := h.sqls("DELETE FROM stay_ical_events")
			if len(del) != 1 || len(del[0].args) != 2 || !strings.Contains(fmt.Sprint(del[0].args[1]), "x") {
				t.Errorf("the event is not kept at release: %+v", del)
			}
		})
	}
}

func TestICalImportSkipsEventsBeyondHorizon(t *testing.T) {
	h := newICalFetchHost(t)
	h.body = icalOneEvent("x", "20300101", "20300103")
	runICal(newDeadline(icalBudget))
	if n := len(h.sqls("INSERT INTO stay_ical_events")) + len(h.sqls("INSERT INTO stay_nights")); n != 0 {
		t.Fatalf("%d writes for an event beyond the horizon", n)
	}
	if len(h.sqls("SET last_ok_at = now()")) != 1 || len(h.sqls("SET last_error = $2")) != 0 {
		t.Error("a skipped event must not fail the feed")
	}
}

func TestICalImportSkipsEventsWithImpossibleDates(t *testing.T) {
	h := newICalFetchHost(t)
	good := icalOneEvent("good", "20270314", "20270316")
	bad := strings.NewReplacer("BEGIN:VCALENDAR\r\n", "", "END:VCALENDAR\r\n", "")
	h.body = "BEGIN:VCALENDAR\r\n" + bad.Replace(icalOneEvent("zero", "00000101", "00000102")) +
		bad.Replace(icalOneEvent("zero-start", "00000101", "20270320")) + bad.Replace(good) + "END:VCALENDAR\r\n"
	runICal(newDeadline(icalBudget))
	up := h.sqls("INSERT INTO stay_ical_events")
	if len(up) != 1 || up[0].args[1] != "good" {
		t.Fatalf("upserts = %+v, want only the good event", up)
	}
	if len(h.sqls("SET last_ok_at = now()")) != 1 || len(h.sqls("SET last_error = $2")) != 0 {
		t.Error("an impossible date must not fail the feed")
	}
}

func TestICalImportClampsToHorizon(t *testing.T) {
	h := newICalFetchHost(t) // today 2027-01-01, horizon 2028-12-31 (2028 is a leap year)
	h.body = icalOneEvent("x", "20281220", "20290301")
	runICal(newDeadline(icalBudget))
	up := h.sqls("INSERT INTO stay_ical_events")
	if len(up) != 1 || up[0].args[4] != "2029-03-01" || up[0].args[6] != "2028-12-31" {
		t.Fatalf("upserts = %+v", up)
	}
}

func TestICalImportDatabaseErrorIsRecorded(t *testing.T) {
	h := newICalFetchHost(t)
	h.body = readTestdata(t, "booking.ics")
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "INSERT INTO stay_ical_events") {
			return "", errors.New("db down")
		}
		return inner(c)
	}
	runICal(newDeadline(icalBudget))
	bad := h.sqls("SET last_error = $2")
	if len(bad) != 1 {
		t.Fatalf("%d error updates, want 1", len(bad))
	}
	for _, w := range []string{"DELETE FROM stay_ical_events", "last_ok_at = now()"} {
		if n := len(h.sqls(w)); n != 0 {
			t.Errorf("%d statements with %q after a database error", n, w)
		}
	}
}

func TestReadFeedReturnsReasonAndWritesNothing(t *testing.T) {
	h := newICalFetchHost(t)
	h.status = 500
	f := feedRow{ID: 1, RoomTypeID: "courtyard", URL: feedTestURL}
	reason, done, err := readFeed(f, time.UTC, "2027-01-01", newDeadline(icalBudget))
	if reason == "" || done || err != nil {
		t.Fatalf("reason %q, done %v, err %v", reason, done, err)
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("%d statements from readFeed on a failed read", n)
	}
	h.status = 200
	h.body = readTestdata(t, "booking.ics")
	if reason, done, err := readFeed(f, time.UTC, "2027-01-01", newDeadline(icalBudget)); reason != "" || !done || err != nil {
		t.Errorf("good read: reason %q, done %v, err %v", reason, done, err)
	}
}
