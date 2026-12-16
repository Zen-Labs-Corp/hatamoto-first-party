package main

import (
	"slices"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	passBudget   = 7 * time.Second // the cron timeout is 10 s
	listPageSize = 200
	smallestPage = 10
	keyCursor    = "backfill_cursor"
	keyRequested = "backfill_requested"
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
}

// request is the kv key backfill_requested: when the last import finished.
type request struct {
	At string `json:"at"`
}

func init() {
	guest.OnAction(sdk.ImportCompleted, onImport)
	guest.OnCron("maintain", onMaintain)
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

// reconcile continues the pass in progress or starts a new one, and reads
// pages until the listing is complete, the deadline passes or a call fails.
// A cut-off pass deletes nothing; the next tick resumes from the saved state.
func reconcile(s settings, deadline time.Time) {
	var st passState
	if _, err := kvGet(keyCursor, &st); err != nil {
		logLine("listings: reconcile state unreadable")
		return
	}
	var rq request
	_, _ = kvGet(keyRequested, &rq)

	if !st.Active || !slices.Equal(st.Slugs, s.SchemaSlugs) || importedSince(rq, st) {
		started, err := dbNow()
		if err != nil {
			logLine("listings: reconcile cannot start")
			return
		}
		st = passState{StartedAt: started, Slugs: s.SchemaSlugs, Active: true, LastCompleteAt: st.LastCompleteAt}
		if !save(st) {
			return
		}
	}

	res := newResolver(unlimitedCalls, deadline)
	limit := st.Limit
	if limit < smallestPage {
		limit = listPageSize
	}
	for st.SlugIdx < len(st.Slugs) {
		if !now().Before(deadline) {
			return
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
				return
			default:
				logLine("listings: reconcile list failed")
				return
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
			return
		}
		if err := upsertRows(rows); err != nil {
			logLine("listings: reconcile write failed")
			return
		}
		st.Cursor = page.NextCursor
		if st.Cursor == "" {
			st.SlugIdx++
		}
		if !save(st) {
			return
		}
	}

	// Every configured type was read in full: rows this pass did not touch
	// (updated_at before it began) belong to entries that are gone.
	if err := dbExec(`DELETE FROM lst_entries WHERE updated_at < $1::timestamptz`, st.StartedAt); err != nil {
		logLine("listings: reconcile sweep failed")
		return
	}
	bumpIndexVersion()
	st.Active, st.Cursor = false, ""
	if done, err := dbNow(); err == nil {
		st.LastCompleteAt = done
	} else {
		st.LastCompleteAt = now().UTC().Format(time.RFC3339Nano)
	}
	save(st)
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
	at, err := time.Parse(time.RFC3339Nano, rq.At)
	if err != nil {
		return false
	}
	started, err := time.Parse(time.RFC3339Nano, st.StartedAt)
	return err == nil && at.After(started)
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
