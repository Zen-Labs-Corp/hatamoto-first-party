package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// subsFn answers forms.submissions for one form: the ids on the page at offset
// and the form's total, or an error.
type subsFn func(offset int) (page []string, total int, err error)

// withForms installs a forms.submissions fake over the current host.
func withForms(t *testing.T, forms map[string]subsFn) {
	t.Helper()
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnFormsSubmissions {
			return inner(fn, args, out)
		}
		a := args.(map[string]any)
		f, ok := forms[a["form_slug"].(string)]
		if !ok {
			return &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such form"}
		}
		page, total, err := f(a["offset"].(int))
		if err != nil {
			return err
		}
		items := make([]string, 0, len(page))
		for _, id := range page {
			items = append(items, fmt.Sprintf(`{"id":%q,"status":"new","data":{},"created_at":"2027-01-01T00:00:00Z"}`, id))
		}
		return json.Unmarshal([]byte(fmt.Sprintf(`{"items":[%s],"total":%d}`, strings.Join(items, ","), total)), out)
	}
}

// listFn serves a fixed newest-first id list.
func listFn(all []string, onCall func(offset int)) subsFn {
	return func(offset int) ([]string, int, error) {
		if onCall != nil {
			onCall(offset)
		}
		end := min(offset+subPageSize, len(all))
		if offset >= end {
			return nil, len(all), nil
		}
		return all[offset:end], len(all), nil
	}
}

// sweepTestHost is a fake host with enquiries in the given forms.
func sweepTestHost(t *testing.T, forms ...string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "SELECT DISTINCT form_slug") {
			return `["late"]`, nil // the only waiting form that still has rows
		}
		if strings.Contains(c.sql, "GROUP BY form_slug") {
			b, _ := json.Marshal(forms)
			return string(b), nil
		}
		if strings.Contains(c.sql, "SELECT submission_id AS s") {
			return `["gone1"]`, nil // the unmarked rows left after the delete
		}
		return dbClock, nil
	}
	return h
}

func sweepCalls(h *fakeHost, prefix string) []call {
	var out []call
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, prefix) {
			out = append(out, c)
		}
	}
	return out
}

func sweepSaved(t *testing.T, h *fakeHost) sweepState {
	t.Helper()
	var st sweepState
	raw, ok := h.kv[keySweep]
	if !ok {
		t.Fatal("enquiry_sweep not set")
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	return st
}

// withClock swaps the clock for the test.
func withClock(t *testing.T, f func() time.Time) {
	t.Helper()
	orig := now
	now = f
	t.Cleanup(func() { now = orig })
}

func farDeadline() time.Time { return now().Add(time.Hour) }

func TestSweepMarksPagesAndDeletesGoneRows(t *testing.T) {
	h := sweepTestHost(t, "enquiry")
	withForms(t, map[string]subsFn{"enquiry": listFn(ids("s", 0, 250), nil)})
	runEnquirySweep(sweepState{Pass: 4, Missed: map[string][]string{"enquiry": {"gone1", "gone2"}}}, farDeadline())

	updates := sweepCalls(h, "UPDATE lst_enquiries")
	if len(updates) != 3 {
		t.Fatalf("updates = %d", len(updates))
	}
	for _, u := range updates {
		if u.args[0] != int64(5) || u.args[1] != "enquiry" {
			t.Errorf("update args = %v", u.args)
		}
	}
	dels := sweepCalls(h, "DELETE FROM lst_enquiries")
	if len(dels) != 1 || dels[0].args[0] != "enquiry" || dels[0].args[1] != int64(5) || dels[0].args[2] != "2027-01-01T12:00:00Z" || dels[0].args[3] != `["gone1","gone2"]` {
		t.Fatalf("deletes = %+v", dels)
	}
	st := sweepSaved(t, h)
	if st.Pass != 5 || st.LastCompleteAt == "" || st.LastAttemptAt != "" || fmt.Sprint(st.Missed) != "map[enquiry:[gone1]]" {
		t.Fatalf("state = %+v", st)
	}
	if len(h.entityCalls) != 0 {
		t.Error("entities were read")
	}
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
	}
}

func TestSweepNoFormsCompletesAtOnce(t *testing.T) {
	h := sweepTestHost(t)
	runEnquirySweep(sweepState{}, farDeadline())
	if len(h.calls) != 2 { // the database clock and the forms query
		t.Fatalf("db calls = %d", len(h.calls))
	}
	if st := sweepSaved(t, h); st.Pass != 1 || st.LastCompleteAt == "" {
		t.Fatalf("state = %+v", st)
	}
}

func TestSweepBudgetHitKeepsTheRows(t *testing.T) {
	h := sweepTestHost(t, "enquiry")
	clock := now()
	withClock(t, func() time.Time { return clock })
	withForms(t, map[string]subsFn{"enquiry": listFn(ids("s", 0, 250), func(int) { clock = clock.Add(8 * time.Second) })})
	runEnquirySweep(sweepState{LastCompleteAt: "2026-12-30T00:00:00Z"}, clock.Add(7*time.Second))
	if len(sweepCalls(h, "DELETE")) != 0 {
		t.Fatal("deleted after a cut-off")
	}
	if len(sweepCalls(h, "UPDATE")) != 1 {
		t.Fatalf("updates = %d", len(sweepCalls(h, "UPDATE")))
	}
	st := sweepSaved(t, h)
	if st.LastCompleteAt != "2026-12-30T00:00:00Z" || st.LastAttemptAt == "" {
		t.Fatalf("state = %+v", st)
	}
	if len(h.logs) != 1 || h.logs[0] != "listings: enquiry sweep incomplete" {
		t.Fatalf("logs = %v", h.logs)
	}
}

func TestSweepPageCapKeepsTheRows(t *testing.T) {
	h := sweepTestHost(t, "enquiry")
	var calls int
	withForms(t, map[string]subsFn{"enquiry": func(offset int) ([]string, int, error) {
		calls++
		return []string{fmt.Sprint("s", offset)}, 20000, nil
	}})
	runEnquirySweep(sweepState{}, farDeadline())
	if calls != sweepMaxPages {
		t.Fatalf("pages read = %d", calls)
	}
	if len(sweepCalls(h, "DELETE")) != 0 {
		t.Fatal("deleted after the page cap")
	}
}

func TestSweepChangedTotalKeepsTheRows(t *testing.T) {
	h := sweepTestHost(t, "enquiry")
	all := ids("s", 0, 150)
	reads := 0
	withForms(t, map[string]subsFn{"enquiry": func(offset int) ([]string, int, error) {
		reads++
		page, total, _ := listFn(all, nil)(offset)
		if reads > 2 { // the end check
			total++
		}
		return page, total, nil
	}})
	runEnquirySweep(sweepState{}, farDeadline())
	if reads != 3 {
		t.Fatalf("reads = %d", reads)
	}
	if len(sweepCalls(h, "DELETE")) != 0 {
		t.Fatal("deleted after the total moved")
	}
	if st := sweepSaved(t, h); st.LastCompleteAt != "" || st.LastAttemptAt == "" {
		t.Fatalf("state = %+v", st)
	}
}

func TestSweepHostErrorsAndDeletedForm(t *testing.T) {
	h := sweepTestHost(t, "broken", "gone")
	withForms(t, map[string]subsFn{"broken": func(int) ([]string, int, error) {
		return nil, 0, &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}}) // "gone" is unknown: not_found
	runEnquirySweep(sweepState{}, farDeadline())
	dels := sweepCalls(h, "DELETE")
	if len(dels) != 1 || dels[0].args[0] != "gone" {
		t.Fatalf("deletes = %+v", dels)
	}
	if len(sweepCalls(h, "UPDATE")) != 0 {
		t.Error("marked rows of a form with no submissions")
	}
	if st := sweepSaved(t, h); st.LastCompleteAt != "" {
		t.Fatalf("state = %+v", st)
	}
}

func TestSweepTwoFormsOneCutOff(t *testing.T) {
	h := sweepTestHost(t, "a", "b")
	withForms(t, map[string]subsFn{
		"a": listFn(ids("a", 0, 10), nil),
		"b": func(int) ([]string, int, error) { return []string{"x"}, 20000, nil },
	})
	runEnquirySweep(sweepState{Missed: map[string][]string{"a": {"x"}}}, farDeadline())
	dels := sweepCalls(h, "DELETE")
	if len(dels) != 1 || dels[0].args[0] != "a" {
		t.Fatalf("deletes = %+v", dels)
	}
	if st := sweepSaved(t, h); st.LastCompleteAt != "" || st.LastAttemptAt == "" {
		t.Fatalf("state = %+v", st)
	}
}

func TestSweepDueRules(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2027, 1, 1, h, m, 0, 0, time.UTC) }
	cases := []struct {
		name    string
		clock   time.Time
		last    string
		wantDue bool
	}{
		{"04:30 and 7 h ago", at(4, 30), "2026-12-31T21:30:00Z", true},
		{"12:30 and 7 h ago", at(12, 30), "2027-01-01T05:30:00Z", true},
		{"20:10 and 7 h ago", at(20, 10), "2027-01-01T13:10:00Z", true},
		{"04:30 and 5 h ago", at(4, 30), "2026-12-31T23:30:00Z", false},
		{"13:30 and 7 h ago", at(13, 30), "2027-01-01T06:30:00Z", false},
		{"05:30 and 8 h ago", at(5, 30), "2026-12-31T21:30:00Z", false},
		{"15:00 and 10 h ago", at(15, 0), "2027-01-01T05:00:00Z", true},
		{"15:00 and exactly 9 h ago", at(15, 0), "2027-01-01T06:00:00Z", false},
		{"never", at(12, 0), "", true},
		{"recent", at(4, 30), "2027-01-01T03:00:00Z", false},
		{"12:30 UTC seen from UTC+5", time.Date(2027, 1, 1, 17, 30, 0, 0, time.FixedZone("x", 5*3600)), "2027-01-01T05:30:00Z", true},
		{"13:30 UTC seen from UTC+5", time.Date(2027, 1, 1, 18, 30, 0, 0, time.FixedZone("x", 5*3600)), "2027-01-01T06:30:00Z", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newFakeHost(t)
			withClock(t, func() time.Time { return c.clock })
			if c.last != "" {
				h.kv[keySweep] = json.RawMessage(fmt.Sprintf(`{"pass":2,"last_complete_at":%q}`, c.last))
			}
			if _, due := sweepDue(); due != c.wantDue {
				t.Errorf("due = %v, want %v", due, c.wantDue)
			}
			if len(h.calls) != 0 || len(h.kvCalls) != 1 {
				t.Errorf("db calls %d, kv calls %d", len(h.calls), len(h.kvCalls))
			}
		})
	}
	for _, c := range []struct {
		name, state string
		due         bool
	}{
		{"complete with misses, 61 minutes ago", `{"pass":2,"last_complete_at":"2027-01-01T10:59:00Z","missed":{"apply":["5"]}}`, true},
		{"complete with misses, 30 minutes ago", `{"pass":2,"last_complete_at":"2027-01-01T11:30:00Z","missed":{"apply":["5"]}}`, false},
		{"incomplete attempt with misses, 2 h ago", `{"pass":2,"last_complete_at":"2027-01-01T05:00:00Z","last_attempt_at":"2027-01-01T10:00:00Z","missed":{"apply":["5"]}}`, false},
		{"complete without misses, 61 minutes ago", `{"pass":2,"last_complete_at":"2027-01-01T10:59:00Z"}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newFakeHost(t)
			withClock(t, func() time.Time { return at(12, 0) })
			h.kv[keySweep] = json.RawMessage(c.state)
			if _, due := sweepDue(); due != c.due {
				t.Errorf("due = %v, want %v", due, c.due)
			}
		})
	}
	t.Run("kv error", func(t *testing.T) {
		newFakeHost(t)
		inner := callHost
		callHost = func(fn string, args, out any) error {
			if fn == sdk.FnKVGet {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
			}
			return inner(fn, args, out)
		}
		if _, due := sweepDue(); due {
			t.Error("due after a kv error")
		}
	})
}

func TestSweepIncompleteAttemptBacksOff(t *testing.T) {
	h := newFakeHost(t)
	// The last complete run is old, but an attempt ran an hour ago.
	h.kv[keySweep] = json.RawMessage(`{"pass":3,"last_complete_at":"2026-12-25T00:00:00Z","last_attempt_at":"2027-01-01T11:00:00Z"}`)
	if _, due := sweepDue(); due {
		t.Fatal("an incomplete attempt an hour ago is due again")
	}
	h.kv[keySweep] = json.RawMessage(`{"pass":3,"last_complete_at":"2026-12-25T00:00:00Z","last_attempt_at":"2026-12-31T08:00:00Z"}`)
	if _, due := sweepDue(); !due {
		t.Fatal("an attempt over 9 h ago is not due")
	}
}

// A row missed by one complete walk only (a list that shifted mid-walk) is
// kept and remembered; it is deleted by the next complete walk that misses it.
func TestSweepDeletesOnlyAfterTwoMisses(t *testing.T) {
	h := sweepTestHost(t, "enquiry")
	withForms(t, map[string]subsFn{"enquiry": listFn(ids("s", 0, 10), nil)})
	runEnquirySweep(sweepState{}, farDeadline())
	if len(sweepCalls(h, "DELETE")) != 0 {
		t.Fatal("deleted after a single miss")
	}
	st := sweepSaved(t, h)
	if fmt.Sprint(st.Missed) != "map[enquiry:[gone1]]" {
		t.Fatalf("missed = %v", st.Missed)
	}
	runEnquirySweep(st, farDeadline())
	dels := sweepCalls(h, "DELETE")
	if len(dels) != 1 || dels[0].args[3] != `["gone1"]` {
		t.Fatalf("deletes = %+v", dels)
	}
}

// A form past the per-run limit keeps the strike it earned in an earlier run.
func TestSweepKeepsStrikeOfFormsNotVisited(t *testing.T) {
	h := sweepTestHost(t, "enquiry")
	withForms(t, map[string]subsFn{"enquiry": listFn(ids("s", 0, 5), nil)})
	runEnquirySweep(sweepState{Missed: map[string][]string{"late": {"gone9"}}}, farDeadline())
	if got := fmt.Sprint(sweepSaved(t, h).Missed); got != "map[enquiry:[gone1] late:[gone9]]" {
		t.Fatalf("missed = %s", got)
	}
}

// A form whose rows are all gone (for example removed by the purge hook) drops
// its strike, so the sweep does not stay on the hourly confirm cadence.
func TestSweepDropsStrikeOfFormsWithoutRows(t *testing.T) {
	h := sweepTestHost(t, "enquiry")
	withForms(t, map[string]subsFn{"enquiry": listFn(ids("s", 0, 5), nil)})
	runEnquirySweep(sweepState{Missed: map[string][]string{"gone": {"x"}}}, farDeadline())
	if got := fmt.Sprint(sweepSaved(t, h).Missed); got != "map[enquiry:[gone1]]" {
		t.Fatalf("missed = %s", got)
	}
}
