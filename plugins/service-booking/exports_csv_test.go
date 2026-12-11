package main

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func csvGet(t *testing.T, pattern string, user *sdk.HTTPUser, query map[string][]string) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Path: pattern, Pattern: pattern, User: user, Query: query})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func parseCSV(t *testing.T, body string) [][]string {
	t.Helper()
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(body, csvBOM))).ReadAll()
	if err != nil {
		t.Fatalf("csv: %v\n%s", err, body)
	}
	return recs
}

func TestCSVExportsRefuseEditorWithNoData(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `[{"id":1,"name":"Ana","email":"ana@example.test","phone":"1","created":"2027-01-01T00:00:00Z"}]`, nil
	}
	for _, p := range []string{"/admin/exports/clients.csv", "/admin/exports/bookings.csv"} {
		for _, u := range []*sdk.HTTPUser{asEditor, {ID: "v", Role: "viewer"}, nil} {
			res := csvGet(t, p, u, nil)
			if res.Status != http.StatusForbidden || strings.Contains(res.Body, "Ana") || strings.Contains(res.Body, "example.test") {
				t.Errorf("%s as %v = %d %q, want 403 with no data", p, u, res.Status, res.Body)
			}
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a refused export reached the database (not even the audit row is written)")
	}
}

func TestCSVCell(t *testing.T) {
	for in, want := range map[string]string{
		"=SUM(A1)": "'=SUM(A1)", "+34 600": "'+34 600", "-1": "'-1", "@cmd": "'@cmd", "\tx": "'\tx", "\rx": "'\rx",
		"plain": "plain", "": "", "a=b": "a=b",
	} {
		if got := csvCell(in); got != want {
			t.Errorf("csvCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClientsCSVFormulaGuardAndColumns(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome"}`
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "sbk_clients c") {
			return `[{"id":4,"name":"=HYPERLINK(\"x\")","email":"a@example.test","phone":"+39 055","marketing_opt_in":true,"visits":3,"no_shows":1,
              "last_visit":"2027-01-10T23:30:00+00:00","created":"2026-05-01T10:00:00+00:00"}]`, nil
		}
		return "null", nil
	}
	res := csvGet(t, "/admin/exports/clients.csv", asOwner, nil)
	if res.Status != http.StatusOK || !strings.HasPrefix(res.Body, csvBOM) || !strings.Contains(res.Headers["Content-Type"], "text/csv") ||
		res.Headers["Cache-Control"] != "no-store" || !strings.Contains(res.Headers["Content-Disposition"], `filename="clients-2027-01-01.csv"`) {
		t.Fatalf("reply = %d %v", res.Status, res.Headers)
	}
	recs := parseCSV(t, res.Body)
	want := []string{"4", `'=HYPERLINK("x")`, "a@example.test", "'+39 055", "yes", "3", "1", "2027-01-11", "2026-05-01"}
	if fmt.Sprint(recs[1]) != fmt.Sprint(want) {
		t.Errorf("row = %q, want %q", recs[1], want)
	}
	if strings.Join(recs[0], ",") != "id,name,email,phone,marketing_opt_in,visits,no_shows,last_visit,created" {
		t.Errorf("header = %v", recs[0])
	}
	if h.seal.openCalls() != 0 {
		t.Error("an export opened a sealed value")
	}
}

func TestExportWritesAuditFirstAndFailsClosed(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "INSERT INTO sbk_audit") {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return `[]`, nil
	}
	for _, p := range []string{"/admin/exports/clients.csv", "/admin/exports/bookings.csv"} {
		if res := csvGet(t, p, asOwner, nil); res.Status != http.StatusServiceUnavailable {
			t.Errorf("%s with a failing audit = %d, want 503", p, res.Status)
		}
	}
	for _, c := range h.dbCalls() {
		if !strings.Contains(c.sql, "INSERT INTO sbk_audit") {
			t.Errorf("data was read after a failed audit: %.60s", c.sql)
		}
	}

	h2 := newFakeHost(t)
	h2.answer = func(call) (string, error) { return `[]`, nil }
	csvGet(t, "/admin/exports/bookings.csv", asOwner, nil)
	c := h2.dbCalls()
	if len(c) != 2 || !strings.Contains(c[0].sql, "INSERT INTO sbk_audit") || c[0].args[1] != actExportBookings || c[0].args[0] != "owner" {
		t.Errorf("calls = %+v", c)
	}
	assertGuardWords(t, c[0].sql)
	assertGuardWords(t, c[1].sql)
}

func TestCSVRowCapAnswers413(t *testing.T) {
	h := newFakeHost(t)
	row := `{"id":%d,"name":"x","email":"","phone":"","marketing_opt_in":false,"visits":0,"no_shows":0,"last_visit":null,"created":"2027-01-01T00:00:00Z"}`
	next := 0
	h.answer = func(c call) (string, error) {
		if !strings.Contains(c.sql, "sbk_clients c") {
			return "null", nil
		}
		parts := make([]string, csvBatch)
		for i := range parts {
			next++
			parts[i] = fmt.Sprintf(row, next)
		}
		return "[" + strings.Join(parts, ",") + "]", nil
	}
	if res := csvGet(t, "/admin/exports/clients.csv", asOwner, nil); res.Status != http.StatusRequestEntityTooLarge || strings.Contains(res.Body, ",x,") {
		t.Errorf("over %d rows = %d, want 413 with no data", maxCSVRows, res.Status)
	}
}

func TestCSVByteCapAnswers413(t *testing.T) {
	h := newFakeHost(t)
	big := strings.Repeat("n", 8000)
	parts := make([]string, 100)
	for i := range parts {
		parts[i] = fmt.Sprintf(`{"id":%d,"name":"%s","email":"","phone":"","marketing_opt_in":false,"visits":0,"no_shows":0,"last_visit":null,"created":"2027-01-01T00:00:00Z"}`, i+1, big)
	}
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "sbk_clients c") {
			return "[" + strings.Join(parts, ",") + "]", nil
		}
		return "null", nil
	}
	if res := csvGet(t, "/admin/exports/clients.csv", asOwner, nil); res.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("over %d bytes = %d, want 413", maxCSVBytes, res.Status)
	}
}

func TestBookingsCSVMoneyExponentAndTimes(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Asia/Tokyo"}`
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM sbk_bookings") {
			return `[{"id":1,"ref":"AAAA1111","starts_at":"2027-01-15T10:00:00+00:00","ends_at":"2027-01-15T11:30:00+00:00","status":"done","source":"phone",
 "client":"-Ana","services":"Cut + Colour","person":"Priya","total_cents":6800,"paid_cents":5000,"currency":"JPY","payment_mode":"none"},
 {"id":2,"ref":"BBBB2222","starts_at":"2027-01-15T10:00:00+00:00","ends_at":"2027-01-15T11:00:00+00:00","status":"confirmed","source":"online","client":"Bo","services":"Cut","person":"","total_cents":12345,"paid_cents":0,"currency":"KWD","payment_mode":"card"}]`, nil
		}
		return "null", nil
	}
	res := csvGet(t, "/admin/exports/bookings.csv", asOwner, nil)
	recs := parseCSV(t, res.Body)
	if fmt.Sprint(recs[1]) != fmt.Sprint([]string{"AAAA1111", "2027-01-15", "19:00", "20:30", "done", "phone", "'-Ana", "Cut + Colour", "Priya", "6800", "5000", "JPY", "none"}) {
		t.Errorf("JPY row = %q", recs[1])
	}
	if recs[2][9] != "12.345" || recs[2][10] != "0.000" {
		t.Errorf("KWD amounts = %q, %q, want 12.345 and 0.000", recs[2][9], recs[2][10])
	}
}

func TestBookingsCSVRangeValidation(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `[]`, nil }
	for name, q := range map[string]map[string][]string{
		"bad from":  {"from": {"yesterday"}},
		"bad to":    {"to": {"2027-02-30"}},
		"from > to": {"from": {"2027-02-01"}, "to": {"2027-01-01"}},
		"year 1999": {"from": {"1999-01-01"}},
	} {
		if res := csvGet(t, "/admin/exports/bookings.csv", asOwner, q); res.Status != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", name, res.Status)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a bad range wrote an audit row or read data")
	}
	csvGet(t, "/admin/exports/bookings.csv", asOwner, map[string][]string{"from": {"2027-01-10"}, "to": {"2027-01-10"}})
	c := h.dbCalls()
	if c[1].args[0] != "2027-01-10T00:00:00Z" || c[1].args[1] != "2027-01-11T00:00:00Z" {
		t.Errorf("range args = %v", c[1].args)
	}
}
