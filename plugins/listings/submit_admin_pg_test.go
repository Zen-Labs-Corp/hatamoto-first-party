package main

import "testing"

func TestPGBizStage(t *testing.T) {
	e := openPG(t)
	who := pgContributor(t, e, "a@example.com")
	seed(t, e, `INSERT INTO lst_submissions (id, contributor_id, fields, name_key, status) VALUES
 (1, $1, '{"name":"Corran & Daughters","attrs":{}}'::jsonb, 'corrandaughters', 'open'),
 (2, $1, '{"name":"Other","attrs":{}}'::jsonb, 'other', 'published')`, who)

	for i := 0; i < 2; i++ {
		if n, err := dbExecN(stageBizSQL, int64(1)); err != nil || n != 1 {
			t.Fatalf("stage %d: %d, %v", i, n, err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM lst_submissions WHERE id = 1 AND status = 'sent' AND sent_at IS NOT NULL`); n != 1 {
		t.Error("the row is not sent")
	}
	var got struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	if err := dbJSON(declineBizSQL, &got, int64(1), "user-1"); err != nil || got.Email != "a@example.com" || got.Name != "Corran & Daughters" {
		t.Fatalf("decline after sent = %+v, %v", got, err)
	}
	if n, _ := dbExecN(stageBizSQL, int64(2)); n != 0 {
		t.Error("a published row was staged")
	}
	if err := dbJSON(declineBizSQL, &got, int64(2), "user-1"); err != errNoRows {
		t.Errorf("decline of a published row: %v", err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_submissions WHERE id = 2 AND status = 'published'`); n != 1 {
		t.Error("the published row changed")
	}
}
