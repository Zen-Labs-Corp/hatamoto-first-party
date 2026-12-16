package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestDeskCSVCellGuardsFormulas(t *testing.T) {
	for _, s := range []string{"=1+1", "+1", "-1", "@x", "\tx", "\rx", "\nx"} {
		if got := deskCSVCell(s); got != "'"+s {
			t.Errorf("%q -> %q", s, got)
		}
	}
	if deskCSVCell("Anna") != "Anna" || deskCSVCell("") != "" {
		t.Error("plain text changed")
	}
}

func TestDeskCSVHeaderAndOptIn(t *testing.T) {
	rows := []deskCSVRow{
		{ID: 1, Ref: "TB-1", Date: "2027-01-15", Time: "19:00", Service: "Dinner", Area: "Inside", Tables: "T1+T2", Covers: 4, Status: "left",
			Source: "phone", Name: "Anna", Email: "anna@example.com", OptIn: true, OptInDate: "2026-12-01", OptInWording: "Send me news", Created: "2027-01-01T10:00:00Z"},
		{ID: 2, Ref: "TB-2", Date: "2027-01-15", Time: "20:00", Service: "Dinner", Covers: 2, Status: "confirmed", Source: "online", Name: "=cmd"},
	}
	body, fits, err := deskCSV(rows, deskCSVMaxBytes)
	if err != nil || !fits {
		t.Fatal(err, fits)
	}
	if !strings.HasPrefix(body, deskCSVBOM) {
		t.Error("no BOM")
	}
	lines := strings.Split(strings.TrimPrefix(body, deskCSVBOM), "\n")
	want := "reference,date,time,service,area,tables,covers,status,source,name,email,phone,occasion,marketing_opt_in,opt_in_date,opt_in_wording,created"
	if lines[0] != want || strings.Join(deskCSVHead, ",") != want {
		t.Errorf("header %q", lines[0])
	}
	if !strings.Contains(lines[1], ",yes,2026-12-01,Send me news,") {
		t.Errorf("opt-in row %q", lines[1])
	}
	if !strings.Contains(lines[2], ",'=cmd,,,,no,,,") {
		t.Errorf("no opt-in row %q", lines[2])
	}
	if _, fits, _ := deskCSV(rows, 100); fits {
		t.Error("tiny limit fits")
	}
}

func TestDeskCSVSQLHasNoSealedFields(t *testing.T) {
	assertGuardWords(t, deskCSVSQL)
	for _, w := range []string{"diet_sealed", "staff_note", "token_sealed", "manage_hash", "ics_hash", "stripe_", "note_sealed", "gift_"} {
		if strings.Contains(deskCSVSQL, w) {
			t.Errorf("CSV SQL names %s", w)
		}
	}
	for _, sql := range []string{guestSearchSQL, guestDetailSQL} {
		if strings.Contains(sql, "diet_sealed") || strings.Contains(sql, "stripe_") {
			t.Error("guest SQL reads a sealed booking field")
		}
	}
}

func TestDeskCSVOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	for name, user := range map[string]*sdk.HTTPUser{"editor": asEditor, "anon": nil} {
		if code, _ := adminGet(t, "/admin/exports/bookings.csv", user, nil); code != http.StatusForbidden {
			t.Errorf("%s got %d", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for refused requests", len(h.calls))
	}
}

func TestDeskCSVServesAndValidates(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Lisbon"}`
	h.answer = func(c call) (string, error) {
		return `[{"id":7,"ref":"TB-7","date":"2027-01-15","time":"19:00","service":"Dinner","covers":2,"status":"confirmed","source":"online"}]`, nil
	}
	q := map[string][]string{"from": {"2027-01-01"}, "to": {"2027-01-31"}}
	res, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Path: "/admin/exports/bookings.csv", Pattern: "/admin/exports/bookings.csv", User: asOwner, Query: q})
	if err != nil || res.Status != 200 || res.Headers["Content-Type"] != "text/csv; charset=utf-8" ||
		res.Headers["Cache-Control"] != "no-store" || res.Headers["Content-Disposition"] != `attachment; filename="bookings.csv"` {
		t.Fatalf("%v %d %v", err, res.Status, res.Headers)
	}
	if !strings.Contains(res.Body, "TB-7") {
		t.Errorf("body %q", res.Body)
	}
	for _, bad := range []map[string][]string{{"from": {"x"}}, {"to": {"2027-02-30"}},
		{"from": {"2027-02-01"}, "to": {"2027-01-01"}}, {"from": {"2025-01-01"}, "to": {"2027-01-31"}}} {
		if code, _ := adminGet(t, "/admin/exports/bookings.csv", asOwner, bad); code != http.StatusBadRequest {
			t.Errorf("%v got %d", bad, code)
		}
	}
}
