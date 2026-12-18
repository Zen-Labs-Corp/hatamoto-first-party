package main

import (
	"encoding/json"
	"slices"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	passBudget       = 7 * time.Second // the cron timeout is 10 s
	listPageSize     = 200
	smallestPage     = 10
	keyCursor        = "backfill_cursor"
	keyRequested     = "backfill_requested"
	keyCatchupFailed = "catchup_failed" // when a catchup pass last failed

	catchupBackoff = 10 * time.Minute // catchup waits this long after a failed pass
	catchupQuiet   = 30 * time.Second // an active pass saved more recently belongs to a running tick
)

// passState is the reconcile position, kept in the kv key backfill_cursor. A
// pass lists every configured content type in order, page by page; the sweep
// of stale rows runs only once the whole listing has been read.
type passState struct {
	StartedAt      string   `json:"started_at"` // database time the pass began
	Slugs          []string `json:"slugs"`
	SlugIdx        int      `json:"slug_idx"`
	Cursor         string   `json:"cursor"`
	Active         bool     `json:"active"`
	Limit          int      `json:"limit,omitempty"` // page size; halved when a page ran out of time
	LastCompleteAt string   `json:"last_complete_at"`
	RowsVer        int      `json:"rows_ver,omitempty"`   // rowsVersion of the last completed pass
	UpdatedAt      string   `json:"updated_at,omitempty"` // when the state was last saved (set by save)
}

// rowsVersion is the format of the index rows a pass writes. Bump it when rowFor
// writes new data: every install then runs one full pass after the upgrade.
// 2 = card data (company, place, pay, chips) in the ld column.
const rowsVersion = 2

// probeSize is how many of the newest entries of each type catchupDue checks.
const probeSize = 10

// request is the kv key backfill_requested: when the last import finished.
type request struct {
	At string `json:"at"`
}

func init() {
	guest.OnAction(sdk.ImportCompleted, onImport)
	guest.OnCron("maintain", onMaintain)
	guest.OnCron("catchup", onCatchup)
}

// onImport only marks the index for a reconcile: the event carries counts, not
// entries, and the next maintain tick lists them. Only this hook writes
// backfill_requested; only the cron writes backfill_cursor.
func onImport(sdk.ImportEvent) error {
	if err := kvSet(keyRequested, request{At: now().UTC().Format(time.RFC3339Nano)}); err != nil {
		logLine("listings: import mark failed")
	}
	return nil
}

// onMaintain runs one hourly tick: prune, then reconcile, within one budget.
// The enquiry cleanup runs first and only when due; it needs no settings.
func onMaintain(sdk.CronEvent) error {
	deadline := now().Add(passBudget)
	if st, ok := sweepDue(); ok {
		runEnquirySweep(st, deadline)
	}
	s, ok := readSettings()
	if !ok {
		logLine("listings: reconcile skipped, settings unreadable")
		return nil
	}
	reconcile(s, deadline)
	return nil
}

// onCatchup runs every minute: it reconciles only when the index is known to
// lag (never filled, a cut-off pass, an import, or a newest entry it does not
// hold). It never runs the enquiry cleanup and logs nothing on the quiet path.
func onCatchup(sdk.CronEvent) error {
	deadline := now().Add(passBudget)
	s, ok := readSettings()
	if !ok {
		return nil
	}
	var st passState
	if _, err := kvGet(keyCursor, &st); err != nil {
		return nil
	}
	var rq request
	_, _ = kvGet(keyRequested, &rq)
	if catchupDue(st, rq, s) && !catchupBackedOff() {
		if reconcile(s, deadline) {
			_ = kvSet(keyCatchupFailed, request{At: now().UTC().Format(time.RFC3339Nano)})
		}
	}
	return nil
}

// catchupBackedOff reports whether a catchup pass failed less than
// catchupBackoff ago. A failing pass is then left to the hourly maintain.
func catchupBackedOff() bool {
	var f request
	if found, err := kvGet(keyCatchupFailed, &f); err != nil || !found {
		return false
	}
	at, err := time.Parse(time.RFC3339Nano, f.At)
	return err == nil && now().Sub(at) < catchupBackoff
}

// catchupDue reports whether the index needs a reconcile now.
func catchupDue(st passState, rq request, s settings) bool {
	if st.Active && recentlySaved(st) {
		return false // a maintain or catchup tick is mid-pass
	}
	switch {
	case st.LastCompleteAt == "", st.Active, st.RowsVer < rowsVersion, !slices.Equal(st.Slugs, s.SchemaSlugs):
		return true
	case importedAfter(rq.At, st.LastCompleteAt):
		return true
	}
	return newestMissing(s)
}

// recentlySaved reports whether the pass state was saved within catchupQuiet.
func recentlySaved(st passState) bool {
	at, err := time.Parse(time.RFC3339Nano, st.UpdatedAt)
	return err == nil && now().Sub(at) < catchupQuiet
}

// newestMissing asks for the newest published entries of each configured type
// and reports whether the index lacks one of them (no row, or an older
// version).
func newestMissing(s settings) bool {
	for _, slug := range s.SchemaSlugs {
		var page struct {
			Items []entityDTO `json:"items"`
		}
		args := map[string]any{"schema_slug": slug, "status": "published", "limit": probeSize}
		if err := callHost(sdk.FnEntitiesList, args, &page); err != nil {
			continue // not found: no entries; any other error: try again next minute
		}
		type probe struct {
			ID      string `json:"id"`
			Version int    `json:"v"`
		}
		probes := make([]probe, 0, len(page.Items))
		for _, it := range page.Items {
			if it.ID != "" {
				probes = append(probes, probe{it.ID, it.Version})
			}
		}
		if len(probes) == 0 {
			continue
		}
		raw, err := json.Marshal(probes)
		if err != nil {
			return false
		}
		var res struct {
			N int `json:"n"`
		}
		err = dbJSON(`SELECT jsonb_build_object('n', count(*)) FROM lst_entries x JOIN jsonb_to_recordset($1::jsonb) AS r(id text, v int) ON x.entity_id = r.id AND x.version >= r.v`,
			&res, string(raw))
		if err != nil {
			return false
		}
		if res.N < len(probes) {
			return true
		}
	}
	return false
}

// reconcile continues the pass in progress or starts a new one, and reads
// pages until the listing is complete, the deadline passes or a call fails.
// A cut-off pass deletes nothing; the next tick resumes from the saved state.
// It reports failed when a call or a write failed, not when time ran out.
func reconcile(s settings, deadline time.Time) (failed bool) {
	var st passState
	if _, err := kvGet(keyCursor, &st); err != nil {
		logLine("listings: reconcile state unreadable")
		return true
	}
	var rq request
	_, _ = kvGet(keyRequested, &rq)

	if !st.Active || !slices.Equal(st.Slugs, s.SchemaSlugs) || importedSince(rq, st) {
		started, err := dbNow()
		if err != nil {
			logLine("listings: reconcile cannot start")
			return true
		}
		st = passState{StartedAt: started, Slugs: s.SchemaSlugs, Active: true, LastCompleteAt: st.LastCompleteAt}
		if !save(st) {
			return true
		}
	}

	res := newResolver(unlimitedCalls, deadline)
	limit := st.Limit
	if limit < smallestPage {
		limit = listPageSize
	}
	for st.SlugIdx < len(st.Slugs) {
		if !now().Before(deadline) {
			return false
		}
		slug := st.Slugs[st.SlugIdx]
		args := map[string]any{"schema_slug": slug, "status": "published", "limit": limit}
		if st.Cursor != "" {
			args["cursor"] = st.Cursor
		}
		var page struct {
			Items      []entityDTO `json:"items"`
			NextCursor string      `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &page); err != nil {
			switch {
			case isNotFound(err): // the type has no entries
				page.Items, page.NextCursor = nil, ""
			case isInvalid(err) && limit > smallestPage:
				// The page was over the host's result cap: ask for fewer entries.
				limit = smallerPage(limit)
				continue
			case isInvalid(err) && st.Cursor != "":
				// The cursor is no longer valid: start a new pass next tick.
				st.Active = false
				save(st)
				return false
			default:
				logLine("listings: reconcile list failed")
				return true
			}
		}
		rows := make([]entryRow, 0, len(page.Items))
		for _, e := range page.Items {
			if e.ID == "" || e.Status != "published" {
				continue
			}
			if e.SchemaSlug == "" {
				e.SchemaSlug = slug
			}
			row := rowFor(e, s)
			withRefs(&row, e, s, res)
			rows = append(rows, row)
		}
		if res.truncated() {
			// The pass ran out of time resolving: write nothing, and ask for a
			// smaller page next tick so the cursor can move.
			st.Limit = max(limit/2, smallestPage)
			save(st)
			logLine("listings: reconcile page cut, page size halved")
			return false
		}
		if err := upsertRows(rows); err != nil {
			logLine("listings: reconcile write failed")
			return true
		}
		st.Cursor = page.NextCursor
		if st.Cursor == "" {
			st.SlugIdx++
		}
		if !save(st) {
			return true
		}
	}

	// Every configured type was read in full: rows this pass did not touch
	// (updated_at before it began) belong to entries that are gone.
	if err := dbExec(`DELETE FROM lst_entries WHERE updated_at < $1::timestamptz`, st.StartedAt); err != nil {
		logLine("listings: reconcile sweep failed")
		return true
	}
	bumpIndexVersion()
	st.Active, st.Cursor, st.RowsVer = false, "", rowsVersion
	if done, err := dbNow(); err == nil {
		st.LastCompleteAt = done
	} else {
		st.LastCompleteAt = now().UTC().Format(time.RFC3339Nano)
	}
	return !save(st)
}

// smallerPage is the next page size after a page the host refused as too
// large: 200, 50, 10.
func smallerPage(n int) int {
	if n > 50 {
		return 50
	}
	return smallestPage
}

// importedSince reports whether an import finished after the pass began.
func importedSince(rq request, st passState) bool {
	return importedAfter(rq.At, st.StartedAt)
}

// importedAfter reports whether the import time at is a valid time after ref.
func importedAfter(at, ref string) bool {
	a, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return false
	}
	r, err := time.Parse(time.RFC3339Nano, ref)
	return err == nil && a.After(r)
}

// dbNow returns the database clock as RFC 3339 text. The sweep compares
// updated_at with a value from the same clock.
func dbNow() (string, error) {
	var res struct {
		T string `json:"t"`
	}
	if err := dbJSON(`SELECT jsonb_build_object('t', now())`, &res); err != nil {
		return "", err
	}
	if _, err := time.Parse(time.RFC3339Nano, res.T); err != nil {
		return "", err
	}
	return res.T, nil
}

func save(st passState) bool {
	st.UpdatedAt = now().UTC().Format(time.RFC3339Nano)
	if err := kvSet(keyCursor, st); err != nil {
		logLine("listings: reconcile state not saved")
		return false
	}
	return true
}

// logLine writes one warning without entry data. A failing log call is ignored.
func logLine(msg string) {
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": msg}, nil)
}
