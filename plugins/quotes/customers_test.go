package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestCustomersRefuseGuests(t *testing.T) {
	h := newFakeHost(t)
	if resp := serveCustomers(req(nil, "", "")); resp.Status != http.StatusForbidden {
		t.Errorf("list: %d", resp.Status)
	}
	if resp := serveCustomersCSV(req(nil, "", "")); resp.Status != http.StatusForbidden {
		t.Errorf("csv: %d", resp.Status)
	}
	if len(h.dbCalls()) != 0 {
		t.Error("a guest reached the database")
	}
}

func TestCustomersCSVOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	if resp := serveCustomersCSV(req(editor, "", "")); resp.Status != http.StatusForbidden {
		t.Fatalf("editor csv: %d", resp.Status)
	}
	if len(h.dbCalls()) != 0 {
		t.Fatal("an editor reached the database through the export")
	}
	h.answer = func(call) (string, error) {
		return `[{"id":1,"name":"Ana","email":"=cmd|calc","phone":"+44 20","postcode":"AB1","requests":2,"last":"2027-01-02T23:30:00Z"}]`, nil
	}
	resp := serveCustomersCSV(req(owner, "", ""))
	if resp.Status != 200 || !strings.HasPrefix(resp.Body, csvBOM+"Name,Email,Phone,Postcode,Requests,Last request\n") {
		t.Fatalf("owner csv: %d %q", resp.Status, resp.Body)
	}
	if !strings.Contains(resp.Body, "Ana,'=cmd|calc,'+44 20,AB1,2,2027-01-02\n") {
		t.Errorf("row not neutralised: %q", resp.Body)
	}
	if !strings.HasPrefix(resp.Headers["Content-Type"], "text/csv") || !strings.Contains(resp.Headers["Content-Disposition"], `attachment; filename="customers-`) {
		t.Errorf("headers = %v", resp.Headers)
	}
	assertGuardWords(t, h.dbCalls()[0].sql)
	for _, bad := range []string{"notes", "message", "extras"} {
		if strings.Contains(customersCSVSQL, bad) {
			t.Errorf("export SQL reads %q", bad)
		}
	}
}

func TestCustomersCSVTooLargeAndDBError(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		var b strings.Builder
		b.WriteString("[")
		for i := 0; i < csvBatch; i++ {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(`{"id":` + itoa(i+1) + `}`)
		}
		b.WriteString("]")
		return b.String(), nil
	}
	if resp := serveCustomersCSV(req(owner, "", "")); resp.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("endless list -> %d", resp.Status)
	}
	h = newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: secret detail"}
	}
	resp := serveCustomersCSV(req(owner, "", ""))
	if resp.Status != 503 || strings.Contains(resp.Body, "database") {
		t.Errorf("db error -> %d %q", resp.Status, resp.Body)
	}
}

func TestCustomersListEditor(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `[{"id":3,"name":"Ana","email":"a@b.example","phone":"1","postcode":"AB1","requests":1,"last":"2027-01-01T00:00:00Z"}]`, nil
	}
	m := replyMap(t, serveCustomers(req(editor, "", "")))
	if m["can_export"] != false || len(m["items"].([]any)) != 1 || m["next"] != nil {
		t.Errorf("editor list = %v", m)
	}
	if m := replyMap(t, serveCustomers(req(owner, "", ""))); m["can_export"] != true {
		t.Errorf("owner can_export = %v", m["can_export"])
	}
	assertGuardWords(t, h.dbCalls()[0].sql)
	r := req(owner, "", "")
	r.Query["after"] = []string{"-4"}
	if resp := serveCustomers(r); resp.Status != 400 {
		t.Errorf("bad cursor -> %d", resp.Status)
	}
}

func TestPGCustomers(t *testing.T) {
	e := openPG(t)
	if err := onFormSubmitted(quoteEvent()); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM customers`); n != 1 {
		t.Fatal("setup")
	}
	// An orphan customer (no request) stays hidden.
	if err := dbExec(`INSERT INTO customers (name) VALUES ('Orphan')`); err != nil {
		t.Fatal(err)
	}
	m := replyMap(t, serveCustomers(req(owner, "", "")))
	items := m["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["requests"] != 1.0 {
		t.Fatalf("customers = %v", m)
	}
	resp := serveCustomersCSV(req(owner, "", ""))
	if resp.Status != 200 || strings.Contains(resp.Body, "Orphan") || !strings.Contains(resp.Body, "Priya Shah") {
		t.Fatalf("csv = %d %q", resp.Status, resp.Body)
	}
}
