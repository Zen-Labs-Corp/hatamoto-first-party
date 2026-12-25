package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// scheduleHost fakes db.query with one jsonb cell and counts the queries.
func scheduleHost(t *testing.T, cell string) *int {
	t.Helper()
	queries := 0
	resetScheduleCache()
	t.Cleanup(resetScheduleCache)
	callHost = func(fn string, args, out any) error {
		if fn != "db.query" {
			t.Fatalf("unexpected host call %q", fn)
		}
		if !isVersionQuery(args) {
			queries++
		}
		return json.Unmarshal([]byte(`{"rows":[[`+cell+`]]}`), out)
	}
	return &queries
}

func TestLoadScheduleOneQuery(t *testing.T) {
	n := scheduleHost(t, `[{"entry_id":"s1","slug":"talk","title":"Talk","day":"2026-06-03","start_min":630,"end_min":660,"room":"A","kind":"session",
		"speakers":[{"name":"Ann","url":"/s/ann"},{"name":"Bo","url":""}]}]`)
	rows, capped, err := loadSchedule()
	if err != nil || capped || len(rows) != 1 || *n != 1 {
		t.Fatalf("rows=%v capped=%v err=%v queries=%d", rows, capped, err, *n)
	}
	if sp := rows[0].Speakers; len(sp) != 2 || sp[0].Name != "Ann" || sp[1].Name != "Bo" {
		t.Errorf("speakers = %+v", sp)
	}
}

func TestLoadScheduleCapped(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("[")
	for i := 0; i < maxPublicSessions+1; i++ {
		if i > 0 {
			sb.WriteString(",")
		}
		fmt.Fprintf(&sb, `{"entry_id":"s%d"}`, i)
	}
	sb.WriteString("]")
	scheduleHost(t, sb.String())
	rows, capped, err := loadSchedule()
	if err != nil || !capped || len(rows) != maxPublicSessions {
		t.Errorf("rows=%d capped=%v err=%v", len(rows), capped, err)
	}
}

func TestPickLocale(t *testing.T) {
	rows := []publicRow{{EntryID: "a", Locale: "en"}, {EntryID: "b", Locale: "de"}, {EntryID: "c", Locale: "de"}, {EntryID: "d"}}
	ids := func(rs []publicRow) string {
		var s string
		for _, r := range rs {
			s += r.EntryID
		}
		return s
	}
	if got := ids(pickLocale(rows, "en")); got != "ad" {
		t.Errorf("page locale: %q", got)
	}
	if got := ids(pickLocale(rows, "fr")); got != "bcd" {
		t.Errorf("majority locale: %q", got)
	}
}

func TestLocalTimeDST(t *testing.T) {
	loc, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	got, ok := localTime("2026-06-04", 630, loc)
	if !ok || got.UTC().Format("20060102T150405Z") != "20260604T093000Z" {
		t.Errorf("summer = %v %v", got, ok)
	}
	got, _ = localTime("2026-01-15", 630, loc)
	if got.UTC().Format("15:04") != "10:30" {
		t.Errorf("winter = %v", got)
	}
	// 2026-03-29 is the spring change day: 01:00 local does not exist.
	got, _ = localTime("2026-03-29", 120, loc)
	if got.Format(time.RFC3339) != "2026-03-29T02:00:00+01:00" {
		t.Errorf("change day = %v", got)
	}
	if _, ok := localTime("nope", 0, loc); ok {
		t.Error("bad day accepted")
	}
}

func TestLongDayLabel(t *testing.T) {
	if got := longDayLabel("2026-06-04"); got != "Thu 4 June" {
		t.Errorf("label = %q", got)
	}
	if got := longDayLabel("bogus"); got != "bogus" {
		t.Errorf("label = %q", got)
	}
}

func TestWhenText(t *testing.T) {
	r := publicRow{Day: "2026-06-03", StartMin: 630, EndMin: 660}
	if got := whenText(r); got != "Wed 3 June, 10:30-11:00" {
		t.Errorf("when = %q", got)
	}
}
