package main

import "testing"

func TestPGSubmitDuplicates(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, name, published, facets) VALUES ('d1', 'listing', 'Corran & Daughters', true, '{"postcode":"KW4 2NP","phone":"01632 960 400"}'::jsonb)`)
	who := pgContributor(t, e, "a@example.com")
	seed(t, e, `INSERT INTO lst_submissions (contributor_id, fields, name_key, postcode_key, phone_key, status) VALUES ($1, '{}'::jsonb, 'openshop', 'AB11AA', '', 'open')`, who)
	seed(t, e, `INSERT INTO lst_submissions (contributor_id, fields, name_key, postcode_key, phone_key, status) VALUES ($1, '{}'::jsonb, 'goneshop', 'ZZ11ZZ', '', 'declined')`, who)

	type hit struct {
		Entity string `json:"entity"`
		Sub    *int64 `json:"sub"`
	}
	find := func(name, postcode, phone string) hit {
		var h hit
		if err := dbJSON(dupSQL, &h, name, postcode, phone, "postcode"); err != nil {
			t.Fatal(err)
		}
		return h
	}
	if h := find("corrandaughters", "KW42NP", ""); h.Entity != "d1" {
		t.Errorf("same name and postcode: %+v", h)
	}
	if h := find("othername", "XX11XX", "01632960400"); h.Entity != "d1" {
		t.Errorf("same phone: %+v", h)
	}
	if h := find("othername", "XX11XX", ""); h.Entity != "" || h.Sub != nil {
		t.Errorf("no match: %+v", h)
	}
	if h := find("openshop", "AB11AA", ""); h.Sub == nil {
		t.Errorf("open submission: %+v", h)
	}
	if h := find("goneshop", "ZZ11ZZ", ""); h.Sub != nil {
		t.Errorf("declined submission is a hit: %+v", h)
	}
}
