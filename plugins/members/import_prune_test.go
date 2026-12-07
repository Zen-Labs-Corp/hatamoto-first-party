package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// impPrune is the import and snapshot tables the prune statements work on, in
// memory. It is replaced each time a prune model is installed.
var impPrune *impPruneModel

type impPruneModel struct {
	rows      []time.Time // created_at of staged rows
	runs      []time.Time // created_at of runs
	snapshots []time.Time // the day of each snapshot, midnight UTC
	cutoffs   map[string]time.Time
	limits    map[string]int
}

// useImportPrune registers the three import deletes next to the scaffold ones
// (usePruneModel calls it). The handlers apply the cutoff and the batch size
// they are given, as the statements do.
func (h *fakeHost) useImportPrune() {
	impPrune = &impPruneModel{cutoffs: map[string]time.Time{}, limits: map[string]int{}}
	del := func(name string, list *[]time.Time, day bool) dbHandler {
		return func(a []any) (string, int64, error) {
			cutoff, limit := argTime(a, 0), int(argInt(a, 1))
			impPrune.cutoffs[name], impPrune.limits[name] = cutoff, limit
			if day { // snapshots: the day before the cutoff's UTC date
				cutoff = cutoff.UTC().Truncate(24 * time.Hour)
			}
			var n int
			*list = slices.DeleteFunc(*list, func(c time.Time) bool {
				if n < limit && c.Before(cutoff) {
					n++
					return true
				}
				return false
			})
			return "null", int64(n), nil
		}
	}
	h.db[sqlPruneImportRows] = del("rows", &impPrune.rows, false)
	h.db[sqlPruneImportRuns] = del("runs", &impPrune.runs, false)
	h.db[sqlPruneSnapshots] = del("snapshots", &impPrune.snapshots, true)
}

func TestPruneImport(t *testing.T) {
	h, m := site(t)
	h.usePruneModel(m)
	impPrune.rows = []time.Time{t0.Add(-7*24*time.Hour - time.Second), t0.Add(-7*24*time.Hour + time.Second)}
	impPrune.runs = []time.Time{monthsAgo(13).Add(-time.Second), monthsAgo(13).Add(time.Second)}
	day := t0.Truncate(24 * time.Hour)
	impPrune.snapshots = []time.Time{day.AddDate(0, -36, -1), day.AddDate(0, -36, 0), day.AddDate(0, -35, 0)}
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(impPrune.rows) != 1 || len(impPrune.runs) != 1 || len(impPrune.snapshots) != 2 {
		t.Fatalf("left rows %d runs %d snapshots %d", len(impPrune.rows), len(impPrune.runs), len(impPrune.snapshots))
	}
	want := map[string]time.Time{
		"rows": t0.Add(-7 * 24 * time.Hour), "runs": t0.AddDate(0, -13, 0), "snapshots": t0.AddDate(0, -36, 0),
	}
	for k, w := range want {
		if !impPrune.cutoffs[k].Equal(w) {
			t.Errorf("%s cutoff %v, want %v", k, impPrune.cutoffs[k], w)
		}
		if impPrune.limits[k] != pruneBatch {
			t.Errorf("%s limit %d, want %d", k, impPrune.limits[k], pruneBatch)
		}
	}
}

func TestPruneImportStepFails(t *testing.T) {
	h, m := site(t)
	h.usePruneModel(m)
	h.db[sqlPruneImportRows] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "row ada@example.com"}
	}
	impPrune.runs = []time.Time{monthsAgo(14)}
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(impPrune.runs) != 0 {
		t.Fatal("a failing step stopped the later ones")
	}
	var logged bool
	for _, l := range h.logs {
		logged = logged || l == "prune: import rows "+sdk.ErrInternal
	}
	if !logged {
		t.Fatalf("logs %v", h.logs)
	}
	assertNoSecrets(t, h.logs)
	if strings.Contains(strings.Join(h.logs, " "), "ada@") {
		t.Fatal("message leaked")
	}
}
