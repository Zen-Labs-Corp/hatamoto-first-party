package main

import (
	"encoding/json"
	"slices"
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
	// Missed holds, per form, the submission ids whose row the last complete
	// walk of that form did not find. A row is deleted only when two complete
	// walks in a row missed it: a list that shifts mid-walk can hide a live
	// submission once. Ids only.
	Missed map[string][]string `json:"missed,omitempty"`
}

// sweepDue reports whether the cleanup should run now: never ran, last run
// (complete or not) over 9 hours ago, or the UTC hour is 4, 12 or 20 and the
// last run is over 6 hours old, so it runs every 8 hours. A complete run that
// missed rows is confirmed after an hour, so a purged response leaves the
// dashboard within about one sweep. A not-due tick costs one kv read; an
// unreadable state is not due.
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
	confirm := st.LastAttemptAt == "" && len(st.Missed) > 0 && age > time.Hour
	return st, confirm || age > 9*time.Hour || (t.Hour()%8 == 4 && age > 6*time.Hour)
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
	if err := dbJSON(`SELECT COALESCE(jsonb_agg(f ORDER BY p, f), '[]'::jsonb) FROM (SELECT form_slug AS f, max(sweep_pass) AS p FROM lst_enquiries GROUP BY form_slug ORDER BY 2, 1 LIMIT 5) y`, &forms); err != nil {
		logLine("listings: enquiry sweep cannot list forms")
		return
	}
	var waiting []string
	for form := range st.Missed {
		if !slices.Contains(forms, form) {
			waiting = append(waiting, form)
		}
	}
	var live []string
	if len(waiting) > 0 {
		raw, _ := json.Marshal(waiting)
		if err := dbJSON(`SELECT COALESCE(jsonb_agg(f), '[]'::jsonb) FROM (SELECT DISTINCT form_slug AS f FROM lst_enquiries WHERE form_slug IN (SELECT jsonb_array_elements_text($1::jsonb))) y`, &live, string(raw)); err != nil {
			logLine("listings: enquiry sweep cannot list forms")
			return
		}
	}
	all := true
	missed := map[string][]string{}
	// Forms past the per-run limit wait for a later run (the least recently
	// swept go first) and keep their earlier strike. A form with no rows left
	// has nothing to confirm, so its strike is dropped.
	for form, prior := range st.Missed {
		if slices.Contains(live, form) {
			missed[form] = prior
		}
	}
	for _, form := range forms[:min(len(forms), sweepMaxForms)] {
		m, ok := sweepForm(form, pass, started, st.Missed[form], deadline)
		switch {
		case ok:
			if len(m) > 0 {
				missed[form] = m
			}
		default:
			all = false
			if prior := st.Missed[form]; len(prior) > 0 {
				missed[form] = prior // an unfinished walk keeps the earlier strike
			}
		}
	}
	stamp := now().UTC().Format(time.RFC3339Nano)
	next := sweepState{Pass: pass, LastCompleteAt: st.LastCompleteAt, LastAttemptAt: stamp, Missed: missed}
	if all {
		next = sweepState{Pass: pass, LastCompleteAt: stamp, Missed: missed}
	} else {
		logLine("listings: enquiry sweep incomplete")
	}
	if err := kvSet(keySweep, next); err != nil {
		logLine("listings: enquiry sweep state not saved")
	}
}

// sweepForm marks the rows of one form whose submission still exists, then
// deletes the rows created before started that this and the previous complete
// walk both missed. It returns the ids missed now and whether the form was
// read in full and handled.
func sweepForm(form string, pass int64, started string, prior []string, deadline time.Time) ([]string, bool) {
	total0, offset := 0, 0
	for page := 0; page == 0 || offset < total0; page++ {
		if page >= sweepMaxPages || !now().Before(deadline) {
			return nil, false
		}
		items, total, err := readSubmissions(form, offset)
		if err != nil {
			if page == 0 && isNotFound(err) { // the form is gone: so are its submissions
				return nil, deleteGoneForm(form)
			}
			return nil, false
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
			return nil, false
		}
		offset += subPageSize
	}
	if offset < total0 {
		return nil, false
	}
	// Submissions that came or went during the walk shift the pages.
	if _, total, err := readSubmissions(form, 0); err != nil || total != total0 {
		return nil, false
	}
	return strikeForm(form, pass, started, prior)
}

// deleteGoneForm removes every row of a form core no longer has.
func deleteGoneForm(form string) bool {
	if _, err := dbExecN(`DELETE FROM lst_enquiries WHERE form_slug = $1`, form); err != nil {
		logLine("listings: enquiry sweep delete failed")
		return false
	}
	return true
}

// strikeForm deletes the unmarked rows that the previous complete walk also
// missed, then returns the ids still unmarked (capped; the rest wait for the
// next walk).
func strikeForm(form string, pass int64, started string, prior []string) ([]string, bool) {
	if len(prior) > 0 {
		raw, _ := json.Marshal(prior)
		if _, err := dbExecN(`DELETE FROM lst_enquiries WHERE form_slug = $1 AND sweep_pass <> $2 AND created_at < $3::timestamptz AND submission_id IN (SELECT jsonb_array_elements_text($4::jsonb))`, form, pass, started, string(raw)); err != nil {
			logLine("listings: enquiry sweep delete failed")
			return nil, false
		}
	}
	var missed []string
	if err := dbJSON(`SELECT COALESCE(jsonb_agg(s ORDER BY s), '[]'::jsonb) FROM (SELECT submission_id AS s FROM lst_enquiries WHERE form_slug = $1 AND sweep_pass <> $2 AND created_at < $3::timestamptz ORDER BY 1 LIMIT 1000) y`, &missed, form, pass, started); err != nil {
		logLine("listings: enquiry sweep cannot list misses")
		return nil, false
	}
	return missed, true
}
