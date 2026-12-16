package main

import "testing"

func TestPGSuggestionDecline(t *testing.T) {
	e := openPG(t)
	who := pgContributor(t, e, "a@example.com")
	seed(t, e, `INSERT INTO lst_suggestions (id, entity_id, contributor_id, fields, status) VALUES (1, 'p1', $1, '{"phone":"1"}'::jsonb, 'sent'), (2, 'p2', $1, '{"phone":"2"}'::jsonb, 'published')`, who)

	var got struct {
		Email    string `json:"email"`
		EntityID string `json:"entity_id"`
	}
	if err := dbJSON(declineSuggestionSQL, &got, int64(1), "user-1"); err != nil || got.Email != "a@example.com" || got.EntityID != "p1" {
		t.Fatalf("decline = %+v, %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_suggestions WHERE id = 1 AND status = 'declined' AND decided_by = 'user-1' AND decided_at IS NOT NULL`); n != 1 {
		t.Error("the row was not declined by the user")
	}
	if err := dbJSON(declineSuggestionSQL, &got, int64(2), "user-1"); err != errNoRows {
		t.Errorf("decline of a published row: %v, want no rows", err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_suggestions WHERE id = 2 AND status = 'published'`); n != 1 {
		t.Error("the published row changed")
	}
	if n, err := dbExecN(stageSuggestionSQL, int64(1), "2020-01-01T00:00:00Z"); err != nil || n != 0 {
		t.Errorf("stage of a declined row: %d, %v", n, err)
	}
}

func TestPGStageSuggestionNeedsTheVersionSeen(t *testing.T) {
	e := openPG(t)
	who := pgContributor(t, e, "a@example.com")
	seed(t, e, `INSERT INTO lst_suggestions (id, entity_id, contributor_id, fields) VALUES (1, 'p1', $1, '{"phone":"1"}'::jsonb)`, who)
	var seen string
	if err := dbJSON(`SELECT to_jsonb(created_at) FROM lst_suggestions WHERE id = 1`, &seen); err != nil {
		t.Fatal(err)
	}
	// the manager sends a newer version: same row id, created_at reset
	if err := dbJSON(upsertSuggestionSQL, &struct{}{}, "p1", who, `{"phone":"2"}`); err != nil {
		t.Fatal(err)
	}
	if n, err := dbExecN(stageSuggestionSQL, int64(1), seen); err != nil || n != 0 {
		t.Fatalf("stage of the old version: %d, %v", n, err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_suggestions WHERE id = 1 AND status = 'open' AND sent_at IS NULL`); n != 1 {
		t.Fatal("the newer version was marked sent")
	}
	if err := dbJSON(`SELECT to_jsonb(created_at) FROM lst_suggestions WHERE id = 1`, &seen); err != nil {
		t.Fatal(err)
	}
	if n, err := dbExecN(stageSuggestionSQL, int64(1), seen); err != nil || n != 1 {
		t.Fatalf("stage of the current version: %d, %v", n, err)
	}
}
