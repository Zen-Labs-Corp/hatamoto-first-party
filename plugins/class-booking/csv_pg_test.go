package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPGCustomersCSV(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	e.settings = `{"timezone":"UTC"}`
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	formula := named(t, e, "=HYPERLINK(\"http://x\")", "f@example.test")
	attended := named(t, e, "Ann", "ann@example.test")
	seed(t, e, `UPDATE cb_customers SET phone = '+49 30 1234' WHERE id = $1`, attended)
	named(t, e, "Cy", "cy@example.test")
	gone := named(t, e, "Gone Person", "gone@example.test")
	if _, err := anonymiseCustomer(gone, "owner", "1"); err != nil {
		t.Fatal(err)
	}
	past := seedSession(t, e, "c9", 5, time.Now().Add(-72*time.Hour).Truncate(time.Minute))
	future := seedSession(t, e, "c8", 5, time.Now().Add(72*time.Hour).Truncate(time.Minute))
	for session, status := range map[int64]string{past: "attended", future: "booked"} {
		seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
			SELECT id, $2, starts_at, ends_at, $3, 'desk' FROM cb_sessions WHERE id = $1`, session, attended, status)
	}
	seedCredits(t, e, attended, 2, "", "all")
	seedMembership(t, e, formula, 0, "", "all")

	code, headers, body := csvRequest(t)
	if code != http.StatusOK || headers["Content-Type"] != "text/csv; charset=utf-8" {
		t.Fatalf("%d %v", code, headers)
	}
	lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
	if len(lines) != 1+3 {
		t.Fatalf("%d lines, want the header and 3 customers:\n%s", len(lines), body)
	}
	if strings.Contains(body, "Gone") || strings.Contains(body, "deleted-") {
		t.Error("an anonymised customer is exported")
	}
	if !strings.Contains(body, `"'=HYPERLINK(""http://x"")"`) {
		t.Errorf("the formula name is not escaped:\n%s", body)
	}
	visit := time.Now().Add(-72 * time.Hour).UTC().Format(dayLayout)
	if !strings.Contains(body, "Ann,ann@example.test,'+49 30 1234,"+time.Now().UTC().Format(dayLayout)+","+visit+",2,\n") {
		t.Errorf("Ann's line is not as expected (last visit is the attended class only):\n%s", body)
	}
	if !strings.Contains(body, ",0,Sample\n") {
		t.Errorf("the membership column is missing:\n%s", body)
	}
}
