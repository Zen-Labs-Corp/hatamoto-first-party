package main

import (
	"errors"
	"fmt"
	"time"

	"hatamoto.dev/sdk"
)

const (
	batchMax   = 15              // entry writes per call
	syncBudget = 7 * time.Second // inside the 10 s default action timeout
	// cronSyncBudget is what the mail cron spends on entry writes after its
	// sends (mailBudget), inside the 10 s on_cron_mail timeout.
	cronSyncBudget = 3 * time.Second
	maxRetries     = 5 // failed attempts before a row shows as an error
	adoptTries     = 6 // slugs probed when adopting: S, S-2 .. S-6
)

// syncRow is one claimed fx_matches row. Op is create, update or delete.
type syncRow struct {
	ID       int64     `json:"id"`
	Op       string    `json:"op"`
	EntityID string    `json:"entity_id"`
	Slug     string    `json:"slug"`
	Version  int       `json:"version"`
	Tried    bool      `json:"tried"` // an earlier create call may have created the entry
	View     matchView `json:"-"`
}

// syncStore is the database side of the engine (sqlStore in production).
type syncStore interface {
	claim(max int) ([]syncRow, error)                           // lease rows
	markTrying(id int64) error                                  // create_tried_at = now()
	held(entityID string) (bool, error)                         // some row holds the entry
	recordCreated(id int64, entityID string, version int) error // entity_id; sync none, or update when the version moved
	markSynced(id int64, version int) error                     // sync none only if the version is unchanged
	removeRow(id int64) error
	release(ids []int64) error           // drop the leases
	failRow(id int64, code string) error // attempts+1; the 5th makes sync 'error'
}

type syncResult struct {
	Written, Left int
	Limited       bool
}

// syncBatch writes up to batchMax pending rows to the host. A rate-limited or
// unavailable host stops the batch without counting an attempt; every row not
// finished is released for the next caller.
func syncBatch(st syncStore, eh entityHost, loc *time.Location, now func() time.Time) (syncResult, error) {
	return syncBatchBudget(st, eh, loc, now, syncBudget)
}

// syncBatchBudget is syncBatch with its own time budget.
func syncBatchBudget(st syncStore, eh entityHost, loc *time.Location, now func() time.Time, budget time.Duration) (syncResult, error) {
	var res syncResult
	rows, err := st.claim(batchMax)
	if err != nil || len(rows) == 0 {
		return res, err
	}
	start := now()
	for i, row := range rows {
		if now().Sub(start) >= budget {
			res.Left = len(rows) - i
			return res, releaseRows(st, rows[i:])
		}
		wrote, err := syncRowOnce(st, eh, loc, row)
		if wrote {
			res.Written++
		}
		if err == nil {
			continue
		}
		code := hostCodeOf(err)
		if code == sdk.ErrRateLimited || code == sdk.ErrUnavailable {
			res.Limited = true
			res.Left = len(rows) - i
			return res, releaseRows(st, rows[i:])
		}
		res.Left = len(rows) - i - 1
		if code == "" {
			// A store failure: nothing can be recorded; give the rest back.
			return res, fmt.Errorf("sync row: %w", joinRelease(err, releaseRows(st, rows[i:])))
		}
		if ferr := st.failRow(row.ID, code); ferr != nil {
			return res, releaseRows(st, rows[i+1:])
		}
	}
	return res, nil
}

func releaseRows(st syncStore, rows []syncRow) error {
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return st.release(ids)
}

func joinRelease(err, rel error) error {
	if rel != nil {
		return fmt.Errorf("%w (release: %v)", err, rel)
	}
	return err
}

// syncRowOnce does one row. wrote reports a completed entry write. A host
// error is returned as is; any other error is the store's.
func syncRowOnce(st syncStore, eh entityHost, loc *time.Location, row syncRow) (wrote bool, err error) {
	switch row.Op {
	case "create":
		return createEntry(st, eh, loc, row)
	case "update":
		attrs, err := matchAttributes(row.View, loc, true)
		if err != nil {
			return false, err
		}
		if err := eh.update(row.EntityID, matchName(row.View), attrs); err != nil {
			return false, err
		}
		return true, st.markSynced(row.ID, row.Version)
	case "delete":
		if row.EntityID != "" {
			if err := eh.remove(row.EntityID); err != nil {
				return false, err
			}
		}
		return row.EntityID != "", st.removeRow(row.ID)
	}
	return false, nil
}

func createEntry(st syncStore, eh entityHost, loc *time.Location, row syncRow) (bool, error) {
	if row.Tried {
		adopted, err := adopt(st, eh, row)
		if err != nil || adopted {
			return false, err
		}
	}
	attrs, err := matchAttributes(row.View, loc, false)
	if err != nil {
		return false, err
	}
	if err := st.markTrying(row.ID); err != nil {
		if errors.Is(err, errRowGone) {
			return false, nil
		}
		return false, err
	}
	ref, err := eh.create(matchName(row.View), row.Slug, attrs)
	if err != nil {
		return false, err
	}
	if err := st.recordCreated(row.ID, ref.ID, row.Version); err != nil {
		// The entry exists but the row does not know it: remove it. If that
		// fails too, the next call adopts it.
		_ = eh.remove(ref.ID)
		if errors.Is(err, errRowGone) {
			return true, nil
		}
		return true, &sdk.HostError{Code: sdk.ErrInternal}
	}
	return true, nil
}

// adopt looks for the entry an earlier, interrupted create made: the row's
// slug or core's suffixed variants, the first one no row holds.
func adopt(st syncStore, eh entityHost, row syncRow) (bool, error) {
	for n := 1; n <= adoptTries; n++ {
		slug := row.Slug
		if n > 1 {
			slug = fmt.Sprintf("%s-%d", row.Slug, n)
		}
		ref, ok, err := eh.bySlug(slug)
		if err != nil {
			return false, err
		}
		if !ok {
			continue
		}
		held, err := st.held(ref.ID)
		if err != nil {
			return false, err
		}
		if held {
			continue
		}
		return true, st.recordCreated(row.ID, ref.ID, row.Version)
	}
	return false, nil
}
