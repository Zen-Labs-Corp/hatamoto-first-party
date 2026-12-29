package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestExportMePlanPG proves the member's own export carries the plan they pay
// for, not just the member row.
func TestExportMePlanPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO members (email, status, source, added_by, tier_slug, plan_status, plan_interval, current_period_end) `+
		`VALUES ('ada@example.com', 'active', 'form', 'form', 'pro', 'past_due', 'year', $1)`, time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC))
	var id int64
	if err := dbJSON(`SELECT id FROM members WHERE email = 'ada@example.com'`, &id); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Plan map[string]any `json:"plan"`
	}
	if err := dbJSON(sqlExportMe, &doc, id); err != nil {
		t.Fatal(err)
	}
	if doc.Plan["tier"] != "pro" || doc.Plan["status"] != "past_due" || doc.Plan["interval"] != "year" || doc.Plan["current_period_end"] == nil {
		b, _ := json.Marshal(doc.Plan)
		t.Fatalf("plan %s", b)
	}
}

// TestExportMeCarriesPlan guards the plan part of the export statement.
func TestExportMeCarriesPlan(t *testing.T) {
	for _, want := range []string{"'plan'", "'current_period_end'", "'status', plan_status", "'tier', tier_slug"} {
		if !strings.Contains(sqlExportMe, want) {
			t.Errorf("sqlExportMe lacks %s", want)
		}
	}
}
