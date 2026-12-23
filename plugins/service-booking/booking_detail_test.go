package main

import (
	"net/http"
	"testing"
)

func TestBookingDetail(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome"}`
	get := func(u string, id string) (int, map[string]any) {
		return adminRequestID(t, u, id)
	}
	if code, _ := get("", "1"); code != http.StatusForbidden {
		t.Errorf("no user = %d", code)
	}
	if code, _ := get("editor", "x"); code != http.StatusBadRequest {
		t.Errorf("bad id = %d", code)
	}
	if code, _ := get("editor", "0"); code != http.StatusBadRequest {
		t.Errorf("zero id = %d", code)
	}
	if code, _ := get("editor", "5"); code != http.StatusNotFound {
		t.Errorf("unknown = %d, want 404", code)
	}
	h.answer = func(call) (string, error) {
		return `{"id":5,"ref":"SB-ABCDEF","status":"confirmed","source":"phone","starts_at":"2027-01-15T09:00:00+00:00",
 "ends_at":"2027-01-15T10:00:00+00:00","payment_mode":"none","deposit_cents":0,"paid_cents":0,"total_cents":6400,"currency":"EUR",
 "staff":{"id":1,"name":"Priya"},"client":{"id":2,"name":"Ana","email":"ana@example.test","phone":"123","no_show_count":0},
 "items":[{"position":1,"kind":"service","service_id":"cut","service_name":"Cut","staff_id":1,"staff_name":"Priya",
 "resource_id":null,"resource_name":null,"starts_at":"2027-01-15T09:00:00+00:00","ends_at":"2027-01-15T10:00:00+00:00","price_cents":6400}]}`, nil
	}
	code, body := get("editor", "5")
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	b := body["booking"].(map[string]any)
	if b["ref"] != "SB-ABCDEF" || b["date"] != "2027-01-15" || b["start"] != "10:00" || b["end"] != "11:00" {
		t.Errorf("booking = %v", b)
	}
	if c := b["client"].(map[string]any); c["email"] != "ana@example.test" || c["phone"] != "123" {
		t.Errorf("client = %v", c)
	}
	it := b["items"].([]any)[0].(map[string]any)
	if it["kind"] != "service" || it["start"] != "10:00" {
		t.Errorf("item = %v", it)
	}
	assertGuardWords(t, h.dbCalls()[len(h.dbCalls())-1].sql)
}

func TestBookingDetailShowsVisit(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Rome"}`
	h.answer = func(call) (string, error) {
		return `{"id":5,"ref":"SB-ABCDEF","status":"confirmed","source":"online","starts_at":"2027-01-15T07:30:00Z","ends_at":"2027-01-15T08:30:00Z",
 "location":"at_customer","address":"4 Mill Lane, Kelford","postcode":"KF1 4RD","access_notes":"Side gate",
 "window_starts_at":"2027-01-15T07:00:00Z","window_ends_at":"2027-01-15T11:00:00Z","items":[]}`, nil
	}
	code, body := adminRequestID(t, "editor", "5")
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	b := body["booking"].(map[string]any)
	if b["location"] != "at_customer" || b["address"] != "4 Mill Lane, Kelford" || b["postcode"] != "KF1 4RD" ||
		b["access_notes"] != "Side gate" || b["window"] != "8am to 12pm" {
		t.Errorf("booking = %v", b)
	}
}
