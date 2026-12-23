package main

import "testing"

func TestPGEnsureStartersTwice(t *testing.T) {
	e := openPG(t)
	for i := 0; i < 2; i++ {
		if err := ensureStarters(); err != nil {
			t.Fatalf("ensureStarters run %d: %v", i+1, err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_forms WHERE starter AND status = 'draft'`); n != 6 {
		t.Errorf("%d starter forms, want 6", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_form_versions v JOIN pti_forms f ON f.id = v.form
 WHERE f.starter AND v.version = 1 AND v.published_at IS NULL`); n != 6 {
		t.Errorf("%d draft version 1 rows, want 6", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_form_versions`); n != 6 {
		t.Errorf("%d version rows, want 6", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_consent_texts WHERE version = 1`); n != 4 {
		t.Errorf("%d consent texts, want 4", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_consent_texts`); n != 4 {
		t.Errorf("%d consent text rows, want 4", n)
	}
	forms, _, _ := loadStarters()
	for _, f := range forms {
		if n := count(t, e, `SELECT count(*) FROM pti_forms WHERE starter AND slug = $1 AND valid_months = $2`, f.Slug, f.ValidMonths); n != 1 {
			t.Errorf("starter %s: %d rows with valid_months %d", f.Slug, n, f.ValidMonths)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_forms WHERE starter AND short_form`); n != 5 {
		t.Errorf("%d starters with short_form, want 5", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_forms WHERE slug = 'referral' AND short_form`); n != 0 {
		t.Error("referral has short_form on")
	}
}

func TestPGEnsureStartersKeepsUserForm(t *testing.T) {
	e := openPG(t)
	forms, _, err := loadStarters()
	if err != nil {
		t.Fatal(err)
	}
	slug := forms[0].Slug
	seed(t, e, `INSERT INTO pti_forms (slug, title) VALUES ($1, 'My own form')`, slug)
	if err := ensureStarters(); err != nil {
		t.Fatal(err)
	}
	if err := ensureStarters(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_forms WHERE starter`); n != 5 {
		t.Errorf("%d starter forms, want 5 beside the user form", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_forms WHERE slug = $1 AND NOT starter AND title = 'My own form'`, slug); n != 1 {
		t.Error("the user form was changed")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_form_versions`); n != 5 {
		t.Errorf("%d version rows, want 5", n)
	}
}
