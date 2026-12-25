package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestDeliveryRunSQLShape(t *testing.T) {
	// Only the six contract states are ever quoted as a state.
	states := map[string]bool{"to_send": true, "sent": true, "to_collect": true, "collected": true, "hold": true, "problem": true}
	for _, s := range []string{itemToSend, itemSent, itemToCollect, itemCollected, itemHold, itemProblem} {
		if !states[s] {
			t.Fatalf("state %q is not a contract state", s)
		}
	}
	for _, bad := range []string{"'outside'", "'no_address'"} {
		for _, ctx := range []string{"state = " + bad, "state IN (" + bad, "THEN " + bad + " ", "ELSE " + bad} {
			if strings.Contains(sqlRefreshRun, ctx) && !strings.Contains(sqlRefreshRun, "reason") {
				t.Fatalf("%s used as a state", bad)
			}
		}
	}
	// The state CASE yields only contract states; the reason CASE only reasons.
	stateCase := regexp.MustCompile(`SELECT r\.id, q\.id, q\.method, (CASE .*? END), CASE`).FindStringSubmatch(sqlRefreshRun)
	if stateCase == nil {
		t.Fatal("state CASE not found")
	}
	for _, m := range regexp.MustCompile(`(?:THEN|ELSE) '([a-z_]*)'`).FindAllStringSubmatch(stateCase[1], -1) {
		if !states[m[1]] {
			t.Fatalf("state CASE yields %q", m[1])
		}
	}
	// Refresh works on open runs only and protects done rows twice.
	if !strings.Contains(sqlRefreshRun, "dr.state = 'open'") {
		t.Fatal("refresh must be limited to open runs")
	}
	if strings.Count(sqlRefreshRun, "NOT IN ('sent', 'collected')") != 2 {
		t.Fatal("done items must be protected in the delete and in DO UPDATE")
	}
	if !strings.HasSuffix(sqlRefreshRun, "WHERE delivery_items.state NOT IN ('sent', 'collected')") {
		t.Fatal("DO UPDATE must be guarded")
	}
	// Editors see runs: no amounts.
	for _, q := range []string{sqlRefreshRun, sqlListRuns, sqlRunItems, sqlRunCounts, sqlDeliveryTiers} {
		if regexp.MustCompile(`(?i)amount|price`).MatchString(q) {
			t.Fatalf("delivery query reads money: %.60s", q)
		}
	}
}

func TestDeliveryRunInputs(t *testing.T) {
	if _, ok := cleanRunName("  "); ok {
		t.Fatal("empty name accepted")
	}
	if _, ok := cleanRunName(strings.Repeat("é", runNameMax+1)); ok {
		t.Fatal("long name accepted")
	}
	if n, ok := cleanRunName(" Spring\n run "); !ok || n != "Spring  run" {
		t.Fatalf("name %q %v", n, ok)
	}
	if _, err := createRun(1, "Run", "26-12-2026"); err == nil {
		t.Fatal("bad date accepted")
	}
}
