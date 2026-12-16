package main

import (
	"fmt"
	"sync"
	"testing"
)

// pgSeedClaims makes one entry and n contributors with a pending claim each,
// and returns the claim ids.
func pgSeedClaims(t *testing.T, e *pgEnvT, entity string, n int) []int64 {
	t.Helper()
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug) VALUES ($1, 'listing') ON CONFLICT DO NOTHING`, entity)
	var ids []int64
	for i := range n {
		c := pgContributor(t, e, fmt.Sprintf("%s-c%d@example.com", entity, i))
		seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status) VALUES ($1, $2, 'manual', 'pending')`, entity, c)
		var id int64
		if err := dbJSON(`SELECT to_jsonb(id) FROM lst_claims WHERE contributor_id = $1::bigint`, &id, c); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

func TestPGApproveConcurrentCap(t *testing.T) {
	e := openPG(t)
	for round := range 5 {
		entity := fmt.Sprintf("p%d", round)
		ids := pgSeedClaims(t, e, entity, 8)
		var wg sync.WaitGroup
		for _, id := range ids {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, _, err := approveClaim(id, 3, "owner"); err != nil {
					t.Logf("round %d claim %d: %v", round, id, err) // a racer out of retries leaves its claim pending
				}
			}()
		}
		wg.Wait()
		if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE entity_id = $1 AND status = 'approved'`, entity); n != 3 {
			t.Fatalf("round %d: approved = %d, want exactly 3", round, n)
		}
		if n := count(t, e, `SELECT count(DISTINCT slot) FROM lst_claims WHERE entity_id = $1 AND status = 'approved' AND slot IN (1, 2, 3)`, entity); n != 3 {
			t.Errorf("round %d: slots are not 1, 2, 3", round)
		}
		if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE entity_id = $1 AND status = 'pending' AND slot IS NULL`, entity); n != 5 {
			t.Errorf("round %d: pending = %d, want 5", round, n)
		}
		if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = $1 AND claimed`, entity); n != 1 {
			t.Errorf("round %d: entry not claimed", round)
		}
	}
}

func TestPGApproveFullAndRepeat(t *testing.T) {
	e := openPG(t)
	ids := pgSeedClaims(t, e, "p1", 3)
	for _, id := range ids[:2] {
		if ok, full, err := approveClaim(id, 2, "owner"); !ok || full || err != nil {
			t.Fatalf("approve %d: ok=%v full=%v err=%v", id, ok, full, err)
		}
	}
	if ok, full, err := approveClaim(ids[2], 2, "owner"); ok || !full || err != nil {
		t.Errorf("third: ok=%v full=%v err=%v, want full", ok, full, err)
	}
	// An approved claim is not approved again, and is not "full" either.
	if ok, full, err := approveClaim(ids[0], 2, "owner"); ok || full || err != nil {
		t.Errorf("repeat: ok=%v full=%v err=%v", ok, full, err)
	}
	if ok, full, err := approveClaim(999999, 2, "owner"); ok || full || err != nil {
		t.Errorf("unknown: ok=%v full=%v err=%v", ok, full, err)
	}
	// A bigger limit frees the slot for the waiting one.
	if ok, _, err := approveClaim(ids[2], 3, ""); !ok || err != nil {
		t.Errorf("max 3: ok=%v err=%v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE id = $1 AND slot = 3 AND decided_by = '' AND decided_at IS NOT NULL AND attempts = 0`, ids[2]); n != 1 {
		t.Error("slot or decision not stored")
	}
}

func TestPGApproveOneEntryDoesNotUseAnotherEntrysSlots(t *testing.T) {
	e := openPG(t)
	a := pgSeedClaims(t, e, "pa", 1)
	b := pgSeedClaims(t, e, "pb", 1)
	for _, id := range []int64{a[0], b[0]} {
		if ok, _, err := approveClaim(id, 1, ""); !ok || err != nil {
			t.Fatalf("approve %d: ok=%v err=%v", id, ok, err)
		}
	}
}

func TestPGRevokeResyncAndManagers(t *testing.T) {
	e := openPG(t)
	ids := pgSeedClaims(t, e, "p1", 3)
	for _, id := range ids {
		approveClaim(id, 3, "owner")
	}
	if has, err := hasApproved("p1"); err != nil || !has {
		t.Fatalf("hasApproved = %v %v", has, err)
	}
	got, err := managersOf("p1")
	want := []string{"p1-c0@example.com", "p1-c1@example.com", "p1-c2@example.com"}
	if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("managers %v %v, want %v", got, err, want)
	}
	// Keep one: the others are revoked, slots freed, the entry stays claimed.
	if err := revokeClaims("p1", ids[1], "owner"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_claims WHERE status = 'revoked' AND slot IS NULL AND decided_by = 'owner'`); n != 2 {
		t.Errorf("revoked = %d, want 2", n)
	}
	if got, _ := managersOf("p1"); fmt.Sprint(got) != "[p1-c1@example.com]" {
		t.Errorf("managers after transfer %v", got)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'p1' AND claimed`); n != 1 {
		t.Error("entry lost claimed while a manager remains")
	}
	// Revoke all: claimed false, no managers, no approved claim.
	if err := revokeClaims("p1", 0, "owner"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'p1' AND NOT claimed`); n != 1 {
		t.Error("claimed stayed true after revoking every claim")
	}
	if has, _ := hasApproved("p1"); has {
		t.Error("hasApproved after revoke")
	}
	if got, err := managersOf("p1"); err != nil || len(got) != 0 {
		t.Errorf("managers %v %v", got, err)
	}
	// A manually drifted mark is re-derived.
	seed(t, e, `UPDATE lst_entries SET claimed = true WHERE entity_id = 'p1'`)
	if err := resyncClaimed("p1"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'p1' AND NOT claimed`); n != 1 {
		t.Error("resync did not clear claimed")
	}
}
