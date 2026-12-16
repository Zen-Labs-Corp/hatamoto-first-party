package main

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func pgPlan(t *testing.T, e *pgEnvT, spots int) int64 {
	t.Helper()
	var id int64
	err := e.pool.QueryRow(t.Context(),
		"INSERT INTO "+e.schema+".lst_plans (title, scope_kind, scope_ids, days, price_minor, currency, spots) VALUES ('Spot', 'category', '{cafes}', 30, 2900, 'GBP', $1) RETURNING id", spots).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPGTakeSlotRace(t *testing.T) {
	e := openPG(t)
	plan := pgPlan(t, e, 1)
	at := now()
	until := at.Add(30 * time.Minute)

	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, 2)
	for i, entity := range []string{"p1", "p2"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = takeSlot(plan, "cafes", entity, nil, false, until, at)
		}()
	}
	close(start)
	wg.Wait()

	won, lost := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case errors.Is(err, errJustTaken):
			lost++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if won != 1 || lost != 1 {
		t.Fatalf("won %d lost %d, want exactly one of each", won, lost)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_placements WHERE plan_id = $1 AND status = 'held'`, plan); n != 1 {
		t.Fatalf("held rows = %d, want 1", n)
	}

	// The hold runs out: the slot is free again for a third entry.
	later := until.Add(time.Minute)
	got, err := takeSlot(plan, "cafes", "p3", nil, false, later.Add(30*time.Minute), later)
	if err != nil || got.Slot != 1 {
		t.Fatalf("take after expiry = %+v, %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_placements WHERE plan_id = $1 AND status = 'cancelled'`, plan); n != 1 {
		t.Errorf("cancelled rows = %d, want the expired hold", n)
	}
}

func TestPGTakeSlotFillsInOrder(t *testing.T) {
	e := openPG(t)
	plan := pgPlan(t, e, 2)
	at := now()
	until := at.Add(time.Hour)
	for i, entity := range []string{"p1", "p2"} {
		got, err := takeSlot(plan, "cafes", entity, nil, false, until, at)
		if err != nil || got.Slot != i+1 || got.AmountMinor != 2900 || got.Currency != "GBP" {
			t.Fatalf("take %d = %+v, %v", i, got, err)
		}
	}
	if _, err := takeSlot(plan, "cafes", "p3", nil, false, until, at); !errors.Is(err, errJustTaken) {
		t.Errorf("full plan: %v, want errJustTaken", err)
	}
	// Another scope of the same plan has its own slots; one entry holds one
	// spot per plan and scope.
	if _, err := takeSlot(plan, "bars", "p1", nil, false, until, at); err != nil {
		t.Fatal(err)
	}
	if _, err := takeSlot(plan, "bars", "p1", nil, false, until, at); !errors.Is(err, errAlreadyLive) {
		t.Errorf("same entry twice: %v, want errAlreadyLive", err)
	}
}

func TestPGTakeSlotNoPlanAndComp(t *testing.T) {
	e := openPG(t)
	at := now()
	if _, err := takeSlot(999, "cafes", "p1", nil, false, at.Add(time.Hour), at); !errors.Is(err, errJustTaken) {
		t.Errorf("no plan: %v, want errJustTaken", err)
	}
	plan := pgPlan(t, e, 1)
	seed(t, e, `UPDATE lst_plans SET active = false WHERE id = $1`, plan)
	if _, err := takeSlot(plan, "cafes", "p1", nil, false, at.Add(time.Hour), at); !errors.Is(err, errJustTaken) {
		t.Errorf("inactive plan: %v, want errJustTaken", err)
	}
	seed(t, e, `UPDATE lst_plans SET active = true WHERE id = $1`, plan)
	got, err := takeSlot(plan, "cafes", "p1", nil, true, time.Time{}, at)
	if err != nil || got.AmountMinor != 0 {
		t.Fatalf("comp = %+v, %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_placements WHERE id = $1 AND status = 'active' AND comp AND starts_at = $2::timestamptz AND ends_at = $2::timestamptz + interval '30 days'`, got.ID, stamp(at)); n != 1 {
		t.Error("comp row is not active for the plan days from now")
	}
}
