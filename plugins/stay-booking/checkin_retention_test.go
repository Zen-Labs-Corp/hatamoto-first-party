package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func clockAt(t *testing.T, y int, m time.Month, d int) {
	t.Helper()
	old := now
	t.Cleanup(func() { now = old })
	now = func() time.Time { return time.Date(y, m, d, 3, 0, 0, 0, time.UTC) }
}

func TestCheckinRetentionCutoffFromClock(t *testing.T) {
	cases := []struct {
		settings string
		day      int
		want     string
	}{
		{`{}`, 10, "2027-05-11"},                      // 30 days
		{`{"retention_id_days":7}`, 10, "2027-06-03"}, // the setting applies at once
		{`{"retention_id_days":1825}`, 10, "2022-06-11"},
	}
	for _, c := range cases {
		h := newCheckinHost(t)
		h.settings = c.settings
		clockAt(t, 2027, 6, c.day)
		if err := checkinRetention(never); err != nil {
			t.Fatal(err)
		}
		first := h.callsOf(sdk.FnDBExec)[0]
		if first.args[0] != c.want || first.args[1] != "2027-06-10T03:00:00Z" {
			t.Errorf("%s: args %v, want cut %s", c.settings, first.args, c.want)
		}
	}
}

func TestCheckinRetentionStatementsClearEverything(t *testing.T) {
	h := newCheckinHost(t)
	h.affected = func(call) int64 { return 0 }
	clockAt(t, 2027, 6, 10)
	if err := checkinRetention(never); err != nil {
		t.Fatal(err)
	}
	execs := h.callsOf(sdk.FnDBExec)
	if len(execs) != 4 {
		t.Fatalf("%d statements, want 4 (guests, signatures, orphan guests, orphan rows)", len(execs))
	}
	for _, col := range []string{"fields_sealed = ''", "fields_masked", "first_name = ''", "surname = ''", "nationality = ''", "birth_date = NULL", "deleted_at"} {
		if !strings.Contains(execs[0].sql, col) {
			t.Errorf("guest statement does not clear %s", col)
		}
	}
	for _, col := range []string{"signed_name = ''", "signed_at = NULL", "id_deleted_at"} {
		if !strings.Contains(execs[1].sql, col) {
			t.Errorf("signature statement does not clear %s", col)
		}
	}
	if set, _, _ := strings.Cut(execs[1].sql, "WHERE"); strings.Contains(set, "status") {
		t.Error("retention must not change the check-in status")
	}
	for _, c := range execs {
		assertGuardWords(t, c.sql)
		if strings.Contains(c.sql, "now()") {
			t.Errorf("the clock is read in SQL: %.60q", c.sql)
		}
	}
}

func TestCheckinRetentionBatches(t *testing.T) {
	h := newCheckinHost(t)
	var answers = []int64{200, 200, 7} // the first statement runs three bounded batches
	i := 0
	h.affected = func(c call) int64 {
		if i < len(answers) {
			i++
			return answers[i-1]
		}
		return 0
	}
	clockAt(t, 2027, 6, 10)
	if err := checkinRetention(never); err != nil {
		t.Fatal(err)
	}
	// 3 batches of the first statement, then one each of the other three.
	if n := len(h.callsOf(sdk.FnDBExec)); n != 6 {
		t.Errorf("%d statements, want 6", n)
	}
}

func TestCheckinRetentionBoundedByBatchCount(t *testing.T) {
	h := newCheckinHost(t)
	h.affected = func(call) int64 { return retainBatch }
	clockAt(t, 2027, 6, 10)
	if err := checkinRetention(never); err != nil {
		t.Fatal(err)
	}
	if n := len(h.callsOf(sdk.FnDBExec)); n != 4*retainBatches {
		t.Errorf("%d statements, want %d", n, 4*retainBatches)
	}
}

func TestCheckinRetentionOverBudgetCallsNothing(t *testing.T) {
	h := newCheckinHost(t)
	clockAt(t, 2027, 6, 10)
	if err := checkinRetention(func() bool { return true }); err != nil || len(h.callsOf(sdk.FnDBExec)) != 0 {
		t.Errorf("err %v, %d calls", err, len(h.callsOf(sdk.FnDBExec)))
	}
}

func TestCheckinRetentionStopsOnHostError(t *testing.T) {
	h := newCheckinHost(t)
	callHost0 := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBExec {
			return &sdk.HostError{Code: sdk.ErrTimeout, Message: "Marta Lindqvist"}
		}
		return callHost0(fn, args, out)
	}
	clockAt(t, 2027, 6, 10)
	if err := checkinRetention(never); err == nil {
		t.Fatal("no error")
	}
	if n := len(h.callsOf(sdk.FnDBExec)); n != 0 {
		t.Errorf("%d statements ran after the failure", n)
	}
}

func TestMaintainRunsCheckinRetentionAfterPrune(t *testing.T) {
	h := newCheckinHost(t)
	var order []string
	h.db = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "DELETE FROM stay_bookings"):
			order = append(order, "prune")
			return `0`, nil
		case strings.Contains(c.sql, "UPDATE stay_bookings SET status = 'expired'"):
			return `[]`, nil
		case strings.Contains(c.sql, "UPDATE stay_checkin_guests"):
			order = append(order, "retention")
		}
		return `{"released":0}`, nil
	}
	h.affected = func(call) int64 { return 0 }
	callHost0 := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesList {
			return jsonInto(`{"items":[],"next_cursor":""}`, out)
		}
		return callHost0(fn, args, out)
	}
	clockAt(t, 2027, 6, 10)
	maintain(time.Second)
	if strings.Join(order, " ") != "prune retention" {
		t.Errorf("order %v", order)
	}
}

func TestIdDeletesOn(t *testing.T) {
	if got := idDeletesOn("2027-06-15", 30); got != "2027-07-16" {
		t.Errorf("deletes on %q", got)
	}
	if got := idDeletesOn("junk", 30); got != "" {
		t.Errorf("junk date: %q", got)
	}
}
