package main

import "testing"

// TestInsertStudentEmptyNamePG proves an empty name is stored as ” (members.name is NOT NULL).
func TestInsertStudentEmptyNamePG(t *testing.T) {
	openPG(t)
	m, err := insertStudent("noname@example.com", "", "enrol_ref1")
	if err != nil || m == nil || m.Name != "" {
		t.Fatalf("empty name: %+v %v", m, err)
	}
	m2, err := insertStudent("named@example.com", "Nia", "")
	if err != nil || m2 == nil || m2.Name != "Nia" {
		t.Fatalf("named: %+v %v", m2, err)
	}
	var row []struct {
		Name string `json:"name"`
		Null bool   `json:"null"`
	}
	if err := dbJSON(`SELECT coalesce(jsonb_agg(jsonb_build_object('name', name, 'null', checkout_ref IS NULL)), '[]'::jsonb) FROM members WHERE email = $1`, &row, "named@example.com"); err != nil {
		t.Fatal(err)
	}
	if len(row) != 1 || row[0].Name != "Nia" || !row[0].Null {
		t.Errorf("stored row %+v", row)
	}
}
