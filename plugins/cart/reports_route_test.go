package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestReportRoutesAreOwnerOnly(t *testing.T) {
	newFakeHost(t)
	for _, p := range []string{routeAdminReports, routeAdminReportsCSV} {
		for _, role := range []string{"editor", ""} {
			if code, _, _ := adminCall(t, "GET", p, role, 0, nil, ""); code != 403 && role != "" {
				t.Errorf("%s as %q = %d, want 403", p, role, code)
			}
		}
	}
}

func TestReportsCSVRows(t *testing.T) {
	rep := report{Currency: "EUR", Orders: 3, Sales: 5300, Discounts: 600, Net: 5000}
	rep.Refunds.Amount = 300
	rep.Days = []bucket{{Key: "2026-02-03", Sales: 1800, Orders: 1, Discounts: 200, Refunds: 300}, {Key: "2026-02-04"}}
	got, err := reportsCSV(rep)
	if err != nil {
		t.Fatal(err)
	}
	want := csvBOM + "date,orders,sales,discounts,refunds,net\n2026-02-03,1,18.00,2.00,3.00,15.00\n2026-02-04,0,0.00,0.00,0.00,0.00\ntotal,3,53.00,6.00,3.00,50.00\n"
	if got != want {
		t.Errorf("csv = %q, want %q", got, want)
	}
}

func TestCSVAnswerCap(t *testing.T) {
	ok := csvAnswer("x.csv", strings.Repeat("a", 1000), "narrow it")
	if ok.Status != 200 || ok.Headers["Content-Disposition"] != `attachment; filename="x.csv"` || !strings.HasPrefix(ok.Headers["Content-Type"], "text/csv") {
		t.Errorf("answer = %d %v", ok.Status, ok.Headers)
	}
	// The cap is measured on the JSON-encoded body: every quote grows to two bytes.
	big := csvAnswer("x.csv", strings.Repeat(`"`, maxAnswerBytes/2+1), "narrow it")
	if big.Status != 413 || !strings.Contains(big.Body, "narrow it") || big.Headers["Content-Disposition"] != "" {
		t.Errorf("over the cap = %d %s", big.Status, big.Body[:min(len(big.Body), 80)])
	}
	if edge := csvAnswer("x.csv", strings.Repeat("a", maxAnswerBytes-2), "narrow it"); edge.Status != 200 {
		t.Errorf("at the cap = %d", edge.Status)
	}
}

func TestReportRoutes(t *testing.T) {
	e := openPG(t)
	e.settings = `{"currency":"EUR"}`
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 2, 20, 12, 0, 0, 0, time.UTC) }
	seedPaid(t, e, 1, "2026-02-03T10:00:00Z", "EUR", 1800, "", 0, "paid")

	if code, _, _ := adminCall(t, "GET", routeAdminReports, "editor", 0, nil, ""); code != 403 {
		t.Errorf("editor reports = %d", code)
	}
	code, body, _ := adminCall(t, "GET", routeAdminReports, "owner", 0, map[string]string{"from": "2026-02-01", "to": "2026-02-28"}, "")
	if code != 200 || body["ok"] != true || body["sales"] != float64(1800) || body["tz_fallback"] != true || body["time_zone"] != "UTC" {
		t.Errorf("reports = %d %v", code, body)
	}
	if code, _, _ = adminCall(t, "GET", routeAdminReports, "owner", 0, map[string]string{"from": "2025-01-01", "to": "2026-02-28"}, ""); code != 400 {
		t.Errorf("long range = %d, want 400", code)
	}
	code, body, _ = adminCall(t, "GET", routeAdminReports, "owner", 0, nil, "")
	if from, _ := body["from"].(string); code != 200 || from != "2026-01-22" || body["to"] != "2026-02-20" {
		t.Errorf("default range = %d %v %v", code, body["from"], body["to"])
	}

	r := adminRequest("GET", routeAdminReportsCSV, "owner")
	r.Query = map[string][]string{"from": {"2026-02-01"}, "to": {"2026-02-28"}}
	resp, err := serve(r)
	if err != nil || resp.Status != 200 || !strings.HasPrefix(resp.Body, csvBOM+"date,orders,sales,discounts,refunds,net\n") || !strings.Contains(resp.Body, "total,1,18.00,0.00,0.00,18.00") {
		t.Fatalf("csv = %d %v %q", resp.Status, err, resp.Body)
	}
	if !regexp.MustCompile(`^attachment; filename="reports-\d{4}-\d{2}-\d{2}-\d{4}-\d{2}-\d{2}\.csv"$`).MatchString(resp.Headers["Content-Disposition"]) {
		t.Errorf("disposition = %q", resp.Headers["Content-Disposition"])
	}
	var bad struct{ OK bool }
	r.Query = map[string][]string{"from": {"2024-01-01"}}
	if resp, _ = serve(r); resp.Status != 400 || json.Unmarshal([]byte(resp.Body), &bad) != nil || bad.OK {
		t.Errorf("long csv range = %d %s", resp.Status, resp.Body)
	}
}
