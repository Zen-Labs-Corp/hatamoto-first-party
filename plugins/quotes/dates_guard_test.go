package main

import (
	"strings"
	"testing"
	"time"
)

// guardSQL lists every statement of the guard, for the shape checks.
var guardSQL = map[string]string{
	"hold": holdSQL, "close": closeSQL, "closeAll": closeAllSQL, "extend": extendSQL,
	"release": releaseSQL, "reopen": reopenSQL, "queueAdd": queueAddSQL, "queueRemove": queueRemoveSQL,
}

func TestGuardSQLShape(t *testing.T) {
	for name, sql := range guardSQL {
		first := strings.ToUpper(strings.Fields(sql)[0])
		if first != "WITH" && first != "INSERT" && first != "UPDATE" && first != "DELETE" {
			t.Errorf("%s starts with %s", name, first)
		}
		if strings.Contains(sql, ";") {
			t.Errorf("%s holds more than one statement", name)
		}
		for _, w := range migrationWord.FindAllString(strings.ToLower(sql), -1) {
			if migrationGuardWords[w] || strings.HasPrefix(w, "pg_") {
				t.Errorf("%s holds the refused word %q", name, w)
			}
		}
	}
	if strings.Contains(holdSQL, "ON CONFLICT") {
		t.Error("holdSQL must fail on a key conflict, not skip it")
	}
}

func TestGuardedExecRetriesOnceOnError(t *testing.T) {
	h := newFakeHost(t)
	calls := 0
	h.answer = func(call) (string, error) {
		calls++
		return "null", errBadDate
	}
	if _, err := guardedExec("DELETE FROM dates"); err == nil {
		t.Fatal("two errors must surface")
	}
	if calls != 2 {
		t.Errorf("statement ran %d times, want 2", calls)
	}
}

func TestPlaceHoldRefusesBadDays(t *testing.T) {
	h := newFakeHost(t)
	h.siteInfo = `{"title":"T","time_zone":"UTC"}`
	s := settings{Dates: cleanDates(rawDates{ResourceType: "room"})}
	exp := time.Now().Add(time.Hour)
	for _, day := range []string{"2001-01-01", "not-a-date", "2999-01-01", "2030-02-30"} {
		if ok, err := placeHold(s, "hall", day, 1, 0, exp); ok || err == nil {
			t.Errorf("day %q = %v, %v, want a refusal", day, ok, err)
		}
	}
	if ok, err := placeHold(s, "Bad Slug", time.Now().AddDate(0, 0, 3).Format(dateLayout), 1, 0, exp); ok || err == nil {
		t.Errorf("bad slug accepted: %v %v", ok, err)
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a refused day must not reach the db")
	}
}
