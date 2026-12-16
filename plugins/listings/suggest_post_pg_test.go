package main

import (
	"testing"
)

func TestPGSuggestionReplaces(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug) VALUES ('p1', 'listing') ON CONFLICT DO NOTHING`)
	first, second := pgContributor(t, e, "a@example.com"), pgContributor(t, e, "b@example.com")
	seed(t, e, `INSERT INTO lst_suggestions (entity_id, contributor_id, fields, status) VALUES ('p1', $1, '{"phone":"old"}'::jsonb, 'published')`, first)

	for i, who := range []int64{first, second} {
		var row struct {
			ID int64 `json:"id"`
		}
		fields := `{"phone":"0123` + string(rune('0'+i)) + `"}`
		if err := dbJSON(upsertSuggestionSQL, &row, "p1", who, fields); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM lst_suggestions WHERE entity_id = 'p1' AND status = 'open' AND contributor_id = $1 AND fields->>'phone' = '01231'`, second); n != 1 {
		t.Errorf("open rows of the second contributor = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_suggestions WHERE entity_id = 'p1'`); n != 2 {
		t.Errorf("rows = %d, want the published one and one open", n)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_suggestions WHERE status = 'published' AND fields->>'phone' = 'old'`); n != 1 {
		t.Error("the published row changed")
	}
}
