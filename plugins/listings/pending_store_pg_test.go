package main

import (
	"errors"
	"testing"
)

func pgEntry(t *testing.T, e *pgEnvT, entity string) {
	t.Helper()
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status) VALUES ($1, 'listing', 'open') ON CONFLICT DO NOTHING`, entity)
}

func TestPGPendingOwnership(t *testing.T) {
	e := openPG(t)
	a := pgContributor(t, e, "a@example.com")
	b := pgContributor(t, e, "b@example.com")
	id, err := saveDraft(a, 0, "create", "", "listing", "Designer", map[string]any{"x": "y"}, 30)
	if err != nil || id == 0 {
		t.Fatalf("saveDraft: %d %v", id, err)
	}
	row, err := ownPending(a, id)
	if err != nil || row.Name != "Designer" || row.State != "draft" || row.Attrs["x"] != "y" || row.Days != 30 {
		t.Fatalf("ownPending: %+v %v", row, err)
	}
	if _, err := ownPending(b, id); !errors.Is(err, errNoRows) {
		t.Errorf("other contributor reads: %v", err)
	}
	if _, err := saveDraft(b, id, "create", "", "listing", "Hijack", nil, 30); !errors.Is(err, errNoRows) {
		t.Errorf("other contributor saves: %v", err)
	}
	if err := sendPending(b, id, "create", "queued", ""); !errors.Is(err, errNoRows) {
		t.Errorf("other contributor sends: %v", err)
	}
	if _, err := saveDraft(a, id, "create", "", "listing", "Designer 2", nil, 14); err != nil {
		t.Fatal(err)
	}
	if err := sendPending(a, id, "create", "waiting_review", "first_post"); err != nil {
		t.Fatal(err)
	}
	if err := sendPending(a, id, "create", "queued", ""); !errors.Is(err, errNoRows) {
		t.Errorf("second send: %v", err)
	}
	row, _ = ownPending(a, id)
	if row.State != "waiting_review" || row.Reason != "first_post" || row.Name != "Designer 2" {
		t.Errorf("after send: %+v", row)
	}
	var active bool
	if err := dbJSON(`SELECT to_jsonb(last_active_at IS NOT NULL) FROM lst_contributors WHERE id = $1::bigint`, &active, a); err != nil || !active {
		t.Errorf("last_active_at not set: %v %v", active, err)
	}
	var other bool
	if err := dbJSON(`SELECT to_jsonb(last_active_at IS NOT NULL) FROM lst_contributors WHERE id = $1::bigint`, &other, b); err != nil || other {
		t.Errorf("other contributor touched: %v %v", other, err)
	}
	if _, err := saveDraft(a, 0, "create", "", "listing", "Big", map[string]any{"t": string(make([]byte, 13000))}, 30); !errors.Is(err, errTooLong) {
		t.Errorf("big attrs: %v", err)
	}
}

func TestPGPendingBusy(t *testing.T) {
	e := openPG(t)
	a := pgContributor(t, e, "a@example.com")
	pgEntry(t, e, "e1")
	if err := queueUpdate(nil, "e1", "listing", "Designer", "expire", map[string]any{"status": "closed"}); err != nil {
		t.Fatal(err)
	}
	if err := queueUpdate(&a, "e1", "listing", "Designer", "close", map[string]any{"status": "closed"}); !errors.Is(err, errBusy) {
		t.Errorf("second queued update: %v", err)
	}
	id, err := saveDraft(a, 0, "edit", "e1", "listing", "Designer", map[string]any{"body": "x"}, 30)
	if err != nil {
		t.Fatal(err)
	}
	if err := sendPending(a, id, "edit", "waiting_review", "text_edit"); !errors.Is(err, errBusy) {
		t.Errorf("send beside an open change: %v", err)
	}
	row, _ := ownPending(a, id)
	if row.State != "draft" {
		t.Errorf("state after busy send = %q", row.State)
	}
}

func TestPGManagedEntryAndPublished(t *testing.T) {
	e := openPG(t)
	a := pgContributor(t, e, "a@example.com")
	b := pgContributor(t, e, "b@example.com")
	pgEntry(t, e, "e1")
	pgEntry(t, e, "e2")
	if has, err := hasPublished(a); err != nil || has {
		t.Fatalf("hasPublished before: %v %v", has, err)
	}
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ('e1', $1, 'submission', 'approved', 1)`, a)
	if _, err := managedEntry(a, "e1"); !errors.Is(err, errNoRows) {
		t.Errorf("claim without expiry row: %v", err)
	}
	if has, _ := hasPublished(a); has {
		t.Error("hasPublished without expiry row")
	}
	seed(t, e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ('e1', '2027-01-01', 7, 30, 'open')`)
	row, err := managedEntry(a, "e1")
	if err != nil || row.EndsAt != "2027-01-01" || row.PendingID != 7 || row.Reopen != "open" || row.Status != "open" || row.Schema != "listing" {
		t.Fatalf("managedEntry: %+v %v", row, err)
	}
	if has, err := hasPublished(a); err != nil || !has {
		t.Errorf("hasPublished after: %v %v", has, err)
	}
	if _, err := managedEntry(b, "e1"); !errors.Is(err, errNoRows) {
		t.Errorf("B on A's entry: %v", err)
	}
	if has, _ := hasPublished(b); has {
		t.Error("hasPublished for B")
	}
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status) VALUES ('e1', $1, 'manual', 'pending')`, b)
	if _, err := managedEntry(b, "e1"); !errors.Is(err, errNoRows) {
		t.Errorf("pending claim: %v", err)
	}
	seed(t, e, `UPDATE lst_claims SET status = 'revoked', slot = NULL WHERE contributor_id = $1`, a)
	if _, err := managedEntry(a, "e1"); !errors.Is(err, errNoRows) {
		t.Errorf("revoked claim: %v", err)
	}
	if has, _ := hasPublished(a); has {
		t.Error("hasPublished after revoke")
	}
}
