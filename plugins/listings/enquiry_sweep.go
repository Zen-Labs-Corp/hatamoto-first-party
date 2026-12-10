package main

import (
	"encoding/json"
	"time"
)

const (
	sweepMaxPages = 80 // 8000 submissions of one form per run
	sweepMaxForms = 5
	keySweep      = "enquiry_sweep"
)

// sweepState is kept in the kv key enquiry_sweep.
type sweepState struct {
	Pass           int64  `json:"pass"`
	LastCompleteAt string `json:"last_complete_at"`
	LastAttemptAt  string `json:"last_attempt_at"`
}

// sweepDue reports whether the daily cleanup should run now: never ran, last
// run (complete or not) over 26 hours ago, or it is 04:00 UTC and the last run is over
// 20 hours old. A not-due tick costs one kv read; an unreadable state is not due.
func sweepDue() (sweepState, bool) {
	var st sweepState
	if _, err := kvGet(keySweep, &st); err != nil {
		return st, false
	}
	last, ok := latestRun(st)
	if !ok {
		return st, true
	}
	t := now().UTC()
	age := t.Sub(last)
	return st, age > 26*time.Hour || (t.Hour() == 4 && age > 20*time.Hour)
}

// latestRun is the time of the newest sweep, complete or not: an attempt that
// did not finish backs off like a complete one, so it cannot take the shared
// budget every hour. ok is false when no run time is known.
func latestRun(st sweepState) (time.Time, bool) {
	var latest time.Time
	for _, s := range []string{st.LastCompleteAt, st.LastAttemptAt} {
		if s == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return time.Time{}, false
		}
		latest = later(latest, t)
	}
	return latest, !latest.IsZero()
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// runEnquirySweep deletes the rows whose core submission is gone. A form is
// pruned only after every submission was read and the total did not move; a
// partial walk deletes nothing.
func runEnquirySweep(st sweepState, deadline time.Time) {
	pass := st.Pass + 1
	started, err := dbNow()
	if err != nil {
		logLine("listings: enquiry sweep cannot start")
		return
	}
	var forms []string
	if err := dbJSON(`SELECT COALESCE(jsonb_agg(f ORDER BY f), '[]'::jsonb) FROM (SELECT DISTINCT form_slug AS f FROM lst_enquiries ORDER BY 1 LIMIT 5) y`, &forms); err != nil {
		logLine("listings: enquiry sweep cannot list forms")
		return
	}
	all := true
	for _, form := range forms[:min(len(forms), sweepMaxForms)] {
		if !sweepForm(form, pass, started, deadline) {
			all = false
		}
	}
	stamp := now().UTC().Format(time.RFC3339Nano)
	next := sweepState{Pass: pass, LastCompleteAt: st.LastCompleteAt, LastAttemptAt: stamp}
	if all {
		next = sweepState{Pass: pass, LastCompleteAt: stamp}
	} else {
		logLine("listings: enquiry sweep incomplete")
	}
	if err := kvSet(keySweep, next); err != nil {
		logLine("listings: enquiry sweep state not saved")
	}
}

// sweepForm marks the rows of one form whose submission still exists, then
// deletes the unmarked rows created before started. It reports whether the
// form was read in full and pruned.
func sweepForm(form string, pass int64, started string, deadline time.Time) bool {
	total0, offset := 0, 0
	for page := 0; page == 0 || offset < total0; page++ {
		if page >= sweepMaxPages || !now().Before(deadline) {
			return false
		}
		items, total, err := readSubmissions(form, offset)
		if err != nil {
			if page == 0 && isNotFound(err) { // the form is gone: so are its submissions
				return pruneForm(form, pass, started)
			}
			return false
		}
		if page == 0 {
			total0 = total
		}
		if len(items) == 0 {
			break
		}
		ids := make([]string, 0, len(items))
		for _, it := range items {
			if it.ID != "" {
				ids = append(ids, it.ID)
			}
		}
		raw, _ := json.Marshal(ids)
		if err := dbExec(`UPDATE lst_enquiries SET sweep_pass = $1 WHERE form_slug = $2 AND submission_id IN (SELECT jsonb_array_elements_text($3::jsonb))`, pass, form, string(raw)); err != nil {
			return false
		}
		offset += subPageSize
	}
	if offset < total0 {
		return false
	}
	// Submissions that came or went during the walk shift the pages.
	if _, total, err := readSubmissions(form, 0); err != nil || total != total0 {
		return false
	}
	return pruneForm(form, pass, started)
}

func pruneForm(form string, pass int64, started string) bool {
	if _, err := dbExecN(`DELETE FROM lst_enquiries WHERE form_slug = $1 AND sweep_pass <> $2 AND created_at < $3::timestamptz`, form, pass, started); err != nil {
		logLine("listings: enquiry sweep delete failed")
		return false
	}
	return true
}
