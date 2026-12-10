package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestCSVCell(t *testing.T) {
	for in, want := range map[string]string{
		"=1+1": "'=1+1", "+34 600": "'+34 600", "-2": "'-2", "@sum": "'@sum", "\tx": "'\tx", "\rx": "'\rx", "\nx": "'\nx",
		"Lea": "Lea", "": "", "a=b": "a=b", "é": "é", "'=1": "'=1",
	} {
		if got := csvCell(in); got != want {
			t.Errorf("csvCell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCustomersCSVEditorForbidden(t *testing.T) {
	h := newFakeHost(t)
	if code, _ := adminGet(t, "/admin/exports/customers.csv", nil, asEditor, nil); code != http.StatusForbidden {
		t.Errorf("editor: %d, want 403", code)
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls before the refusal", len(h.calls))
	}
}

func csvRequest(t *testing.T) (int, map[string]string, string) {
	t.Helper()
	const path = "/admin/exports/customers.csv"
	res, err := serve(sdk.HTTPRequest{Method: http.MethodGet, Path: path, Pattern: path, User: asOwner})
	if err != nil {
		t.Fatal(err)
	}
	return res.Status, res.Headers, res.Body
}

func TestCustomersCSVHeaders(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Pacific/Auckland"}`
	h.answer = func(call) (string, error) {
		return `[{"id":1,"name":"=cmd|calc","email":"lea@example.test","phone":"+49 30 1234","created_at":"2030-06-14T23:30:00Z","last_visit":null,"credits":3,"membership":{"product":"Monthly, unlimited","status":"past_due"}},
		 {"id":2,"name":"Ben","email":"ben@example.test","phone":null,"created_at":"2030-06-14T10:00:00Z","last_visit":"2030-06-15T09:00:00Z","credits":0,"membership":null}]`, nil
	}
	code, headers, body := csvRequest(t)
	if code != http.StatusOK || headers["Content-Type"] != "text/csv; charset=utf-8" || headers["Content-Disposition"] != `attachment; filename="customers.csv"` {
		t.Fatalf("%d %v", code, headers)
	}
	want := "\ufeffName,Email,Phone,Created,Last visit,Credits,Membership\n" +
		"'=cmd|calc,lea@example.test,'+49 30 1234,2030-06-15,,3,\"Monthly, unlimited (past due)\"\n" +
		"Ben,ben@example.test,,2030-06-14,2030-06-15,0,\n"
	if body != want {
		t.Errorf("body\n%q\nwant\n%q", body, want)
	}
}

func TestCustomersCSVTooLarge(t *testing.T) {
	h := newFakeHost(t)
	row := `{"id":%d,"name":"x","email":"x@example.test","phone":null,"created_at":"2030-06-14T23:30:00Z","last_visit":null,"credits":0,"membership":null}`
	h.answer = func(c call) (string, error) {
		after := int(c.args[0].(int64))
		var rows []string
		for i := 1; i <= csvBatch; i++ {
			rows = append(rows, strings.Replace(row, "%d", itoa(after+i), 1))
		}
		return "[" + strings.Join(rows, ",") + "]", nil
	}
	if code, _, _ := csvRequest(t); code != http.StatusRequestEntityTooLarge {
		t.Errorf("an endless list: %d, want 413", code)
	}
	// A short list that does not fit the byte cap.
	h.answer = func(c call) (string, error) {
		return `[{"id":1,"name":"` + strings.Repeat("n", maxCSVBytes) + `","email":"x@example.test","phone":null,"created_at":"2030-06-14T23:30:00Z","last_visit":null,"credits":0,"membership":null}]`, nil
	}
	if code, _, _ := csvRequest(t); code != http.StatusRequestEntityTooLarge {
		t.Errorf("a file over the byte cap: %d, want 413", code)
	}
}

func TestCustomersCSVSQLGuardWords(t *testing.T) { assertGuardWords(t, customersCSVSQL) }
