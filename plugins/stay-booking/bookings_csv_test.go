package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestBookingsCSV(t *testing.T) {
	rows := []csvBooking{
		{ID: 1, Code: "ABCD1234", Status: "confirmed", Guest: "=SUM(A1)", Email: "+x@example.test", Phone: "@1", Room: "201 Balcony",
			CheckIn: "2027-03-14", CheckOut: "2027-03-16", Nights: 2, Adults: 2, Currency: "EUR", TotalCents: 20050, PaidCents: 5, BalanceCents: 0,
			Source: "direct", Created: "2027-01-01T13:00:00+01:00"},
		{ID: 2, Code: "WXYZ5678", Status: "confirmed", Guest: "Mara, \"M\"", Room: "202 Loft", CheckIn: "2027-03-14", CheckOut: "2027-03-15",
			Nights: 1, Adults: 1, Currency: "JPY", TotalCents: 12000, Source: "manual", Created: "2027-01-01T12:00:00Z"},
	}
	body, fits, err := bookingsCSV(rows, maxCSVBytes)
	if err != nil || !fits {
		t.Fatalf("%v %v", fits, err)
	}
	if !strings.HasPrefix(body, "\xEF\xBB\xBFcode,status,guest,email,phone,room,check_in,check_out,nights,adults,children,currency,total,paid,balance,source,created\n") {
		t.Errorf("BOM or header: %q", body[:80])
	}
	lines := strings.Split(strings.TrimSpace(body), "\n")
	if lines[1] != `ABCD1234,confirmed,'=SUM(A1),'+x@example.test,'@1,201 Balcony,2027-03-14,2027-03-16,2,2,0,EUR,200.50,0.05,0.00,direct,2027-01-01T12:00:00Z` {
		t.Errorf("row 1 = %s", lines[1])
	}
	if lines[2] != `WXYZ5678,confirmed,"Mara, ""M""",,,202 Loft,2027-03-14,2027-03-15,1,1,0,JPY,12000,0,0,manual,2027-01-01T12:00:00Z` {
		t.Errorf("row 2 = %s (money must not be prefixed, JPY has no decimals)", lines[2])
	}
	if _, fits, _ := bookingsCSV(rows, 250); fits {
		t.Error("a file over the cap must not be returned")
	}
}

func csvHost(t *testing.T, batch string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "b.id > $6") {
			return batch, nil
		}
		return "null", nil
	}
	return h
}

func TestBookingsCSVRoute(t *testing.T) {
	one := `[{"id":1,"code":"ABCD1234","status":"confirmed","guest":"Ito","email":"","phone":"","room":"201","check_in":"2027-03-14","check_out":"2027-03-16","nights":2,"adults":2,"children":0,"currency":"EUR","total_cents":20000,"paid_cents":0,"balance_cents":20000,"source":"direct","created":"2027-01-01T12:00:00Z"}]`
	h := csvHost(t, one)
	res, err := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/exports/bookings.csv", User: asOwner, Query: map[string][]string{"status": {"confirmed"}, "balance": {"due"}}})
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("%v %d %s", err, res.Status, res.Body)
	}
	if res.Headers["Content-Type"] != "text/csv; charset=utf-8" || res.Headers["Content-Disposition"] != `attachment; filename="bookings-2027-01-01.csv"` {
		t.Errorf("headers = %v", res.Headers)
	}
	if !strings.HasPrefix(res.Body, "\xEF\xBB\xBFcode,") || !strings.Contains(res.Body, "200.00") {
		t.Errorf("body = %q", res.Body)
	}
	if h.calls[0].args[1] != "confirmed" || h.calls[0].args[5] != int64(0) || h.calls[0].args[6] != "due" {
		t.Errorf("args = %v", h.calls[0].args)
	}
	if res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/exports/bookings.csv", User: asEditor}); res.Status != http.StatusForbidden || strings.Contains(res.Body, "ABCD1234") {
		t.Errorf("editor: %d", res.Status)
	}
	if res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/exports/bookings.csv", User: asOwner, Query: map[string][]string{"from": {"x"}}}); res.Status != http.StatusBadRequest {
		t.Errorf("bad date: %d", res.Status)
	}
}

func TestBookingsCSVTooLarge(t *testing.T) {
	// Endless full batches: more than the row cap.
	row := `{"id":1,"code":"A","status":"confirmed","guest":"x","room":"1","check_in":"2027-03-14","check_out":"2027-03-16","nights":2,"adults":2,"currency":"EUR","source":"direct","created":"2027-01-01T12:00:00Z"}`
	batch := "[" + strings.Repeat(row+",", csvBatch-1) + row + "]"
	csvHost(t, batch)
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/exports/bookings.csv", User: asOwner})
	if res.Status != http.StatusRequestEntityTooLarge || strings.Contains(res.Body, "code,") {
		t.Errorf("%d %.80s", res.Status, res.Body)
	}
}
