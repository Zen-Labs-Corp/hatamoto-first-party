package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var editor = &sdk.HTTPUser{ID: "u2", Role: "editor"}
var owner = &sdk.HTTPUser{ID: "u1", Role: "owner"}

func req(user *sdk.HTTPUser, id, body string) sdk.HTTPRequest {
	r := sdk.HTTPRequest{User: user, Body: body, PathValues: map[string]string{}, Query: map[string][]string{}}
	if id != "" {
		r.PathValues["id"] = id
	}
	return r
}

func replyMap(t *testing.T, resp sdk.HTTPResponse) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(resp.Body), &m); err != nil {
		t.Fatalf("body %q: %v", resp.Body, err)
	}
	return m
}

func TestRequestHandlersRefuseGuests(t *testing.T) {
	newFakeHost(t)
	for name, f := range map[string]func(sdk.HTTPRequest) sdk.HTTPResponse{
		"inbox": serveInbox, "request": serveRequest, "update": serveRequestUpdate, "notes": serveRequestNotes,
	} {
		if resp := f(req(nil, "1", `{}`)); resp.Status != http.StatusForbidden {
			t.Errorf("%s: status %d for a guest", name, resp.Status)
		}
	}
}

func inboxAnswer(c call) (string, error) {
	if strings.Contains(c.sql, "jsonb_object_agg") {
		return `{"counts":{"new":3,"lost":1},"month":{"requests":4,"quoted":2,"won":1}}`, nil
	}
	return `[{"id":9,"name":"Ana","service":"Survey","postcode":"AB1","urgency":"","photo_count":2,"created_at":"2027-01-01T00:00:00Z","review_sent_at":"2027-01-09T10:00:00Z"}]`, nil
}

func TestInboxShapeAndZone(t *testing.T) {
	h := newFakeHost(t)
	h.answer = inboxAnswer
	resp := serveInbox(req(editor, "", ""))
	if resp.Status != 200 {
		t.Fatalf("status %d: %s", resp.Status, resp.Body)
	}
	m := replyMap(t, resp)
	counts := m["counts"].(map[string]any)
	for _, s := range statuses {
		if _, ok := counts[s]; !ok {
			t.Errorf("counts lacks %q", s)
		}
	}
	if counts["new"] != 3.0 || counts["done"] != 0.0 {
		t.Errorf("counts = %v", counts)
	}
	if m["month"].(map[string]any)["won"] != 1.0 || len(m["items"].([]any)) != 1 || m["next"] != nil {
		t.Errorf("reply = %v", m)
	}
	if got := m["items"].([]any)[0].(map[string]any)["review_sent_at"]; got != "2027-01-09T10:00:00Z" {
		t.Errorf("review_sent_at = %v", got)
	}
	for _, q := range []string{inboxListSQL, requestSQL} {
		if !strings.Contains(q, "'review_sent_at'") || strings.Contains(q, "optout_hash") {
			t.Errorf("SQL lacks review_sent_at or reads the opt-out hash: %.60s", q)
		}
	}
	c := h.dbCalls()
	if len(c) != 2 || c[0].args[0] != "UTC" || c[1].args[0] != "new" {
		t.Fatalf("calls = %+v", c)
	}
	for _, x := range c {
		assertGuardWords(t, x.sql)
	}

	h = newFakeHost(t)
	h.answer = inboxAnswer
	h.siteInfo = `{"time_zone":"Europe/London"}`
	serveInbox(req(owner, "", ""))
	if got := h.dbCalls()[0].args[0]; got != "Europe/London" {
		t.Errorf("zone = %v", got)
	}
	h = newFakeHost(t)
	h.answer = inboxAnswer
	h.siteInfo = `{"time_zone":"x'; drop"}`
	serveInbox(req(owner, "", ""))
	if got := h.dbCalls()[0].args[0]; got != "UTC" {
		t.Errorf("odd zone = %v, want UTC", got)
	}
}

func TestInboxZoneRetryAndErrors(t *testing.T) {
	h := newFakeHost(t)
	h.siteInfo = `{"time_zone":"Mars/Base"}`
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "jsonb_object_agg") && c.args[0] == "Mars/Base" {
			return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: time zone not recognized"}
		}
		return inboxAnswer(c)
	}
	if resp := serveInbox(req(owner, "", "")); resp.Status != 200 {
		t.Fatalf("retry with UTC failed: %d %s", resp.Status, resp.Body)
	}
	if c := h.dbCalls(); len(c) != 3 || c[1].args[0] != "UTC" {
		t.Fatalf("calls = %+v", c)
	}

	r := req(owner, "", "")
	r.Query["status"] = []string{"sent"}
	if resp := serveInbox(r); resp.Status != 400 {
		t.Errorf("unknown status -> %d", resp.Status)
	}

	h = newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "database: secret table detail"}
	}
	resp := serveInbox(req(owner, "", ""))
	if resp.Status != 503 || strings.Contains(resp.Body, "database") || strings.Contains(resp.Body, "secret") {
		t.Errorf("db error -> %d %q", resp.Status, resp.Body)
	}
}

func TestInboxPaging(t *testing.T) {
	h := newFakeHost(t)
	var rows []string
	for i := 60; i > 9; i-- { // 51 rows
		rows = append(rows, `{"id":`+itoa(i)+`,"name":"n"}`)
	}
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "jsonb_object_agg") {
			return `{"counts":{},"month":{}}`, nil
		}
		return "[" + strings.Join(rows, ",") + "]", nil
	}
	m := replyMap(t, serveInbox(req(owner, "", "")))
	if len(m["items"].([]any)) != 50 || m["next"] != 11.0 {
		t.Errorf("items %d next %v", len(m["items"].([]any)), m["next"])
	}
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func TestRequestDetail(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `{"id":5,"status":"new","source_path":"/get-a-quote","customer":{"name":"Ana"},"events":[]}`, nil
	}
	h.entity = func(args map[string]any) (string, error) {
		if args["path"] != "/get-a-quote" {
			t.Errorf("entities.get args = %v", args)
		}
		return `{"name":"Get a quote"}`, nil
	}
	m := replyMap(t, serveRequest(req(editor, "5", "")))
	if m["source_title"] != "Get a quote" || m["id"] != 5.0 {
		t.Errorf("detail = %v", m)
	}
	assertGuardWords(t, h.dbCalls()[0].sql)

	h = newFakeHost(t) // entities.get fails: fail open
	h.answer = func(call) (string, error) { return `{"id":5,"source_path":"/x"}`, nil }
	if m := replyMap(t, serveRequest(req(editor, "5", ""))); m["source_title"] != "" {
		t.Errorf("source_title = %v", m["source_title"])
	}

	h = newFakeHost(t) // null row
	if resp := serveRequest(req(editor, "5", "")); resp.Status != 404 {
		t.Errorf("missing request -> %d", resp.Status)
	}
	if resp := serveRequest(req(editor, "0", "")); resp.Status != 404 || len(h.dbCalls()) != 1 {
		t.Errorf("id 0 -> %d, db calls %d", resp.Status, len(h.dbCalls()))
	}
}

func TestRequestUpdateAndNotes(t *testing.T) {
	h := newFakeHost(t)
	if resp := serveRequestUpdate(req(editor, "5", `{"address":" 1 High St ","email":"a@b.example"}`)); resp.Status != 200 {
		t.Fatalf("update -> %d %s", resp.Status, resp.Body)
	}
	c := h.dbCalls()
	if len(c) != 1 || c[0].args[1] != "1 High St" || c[0].args[2] != "a@b.example" {
		t.Fatalf("calls = %+v", c)
	}
	assertGuardWords(t, c[0].sql)
	for name, body := range map[string]string{
		"unknown key": `{"address":"x","email":"","status":"lost"}`,
		"bad email":   `{"address":"x","email":"a b@c"}`,
		"two ats":     `{"address":"x","email":"a@b@c"}`,
		"long":        `{"address":"` + strings.Repeat("x", 301) + `","email":""}`,
	} {
		if resp := serveRequestUpdate(req(editor, "5", body)); resp.Status != 400 {
			t.Errorf("%s -> %d", name, resp.Status)
		}
	}
	h.affected = func(call) int64 { return 0 }
	if resp := serveRequestUpdate(req(editor, "5", `{"address":"","email":""}`)); resp.Status != 404 {
		t.Errorf("no row -> %d", resp.Status)
	}

	h = newFakeHost(t)
	if resp := serveRequestNotes(req(editor, "5", `{"notes":"call back"}`)); resp.Status != 200 {
		t.Fatalf("notes -> %d", resp.Status)
	}
	assertGuardWords(t, h.dbCalls()[0].sql)
	if resp := serveRequestNotes(req(editor, "5", `{"notes":"`+strings.Repeat("é", 4001)+`"}`)); resp.Status != 400 {
		t.Errorf("long notes -> %d", resp.Status)
	}
	if resp := serveRequestNotes(req(editor, "x", `{"notes":""}`)); resp.Status != 404 {
		t.Errorf("bad id -> %d", resp.Status)
	}
}

// TestPGAdminReads runs the inbox, detail, update and notes SQL on a real
// database (skipped without QUOTES_PG_URL).
func TestPGAdminReads(t *testing.T) {
	e := openPG(t)
	if err := onFormSubmitted(quoteEvent()); err != nil {
		t.Fatal(err)
	}
	m := replyMap(t, serveInbox(req(editor, "", "")))
	if m["counts"].(map[string]any)["new"] != 1.0 || m["month"].(map[string]any)["requests"] != 1.0 || len(m["items"].([]any)) != 1 {
		t.Fatalf("inbox = %v", m)
	}
	id := int64(m["items"].([]any)[0].(map[string]any)["id"].(float64))
	if got := m["items"].([]any)[0].(map[string]any)["review_sent_at"]; got != nil {
		t.Fatalf("review_sent_at before a review mail = %v", got)
	}
	seed(t, e, `INSERT INTO review_requests (request_id, optout_hash, sent_at) VALUES ($1::bigint, $2::text, '2027-01-09T10:00:00Z')`, id, hashToken("x"))
	if got := replyMap(t, serveInbox(req(editor, "", "")))["items"].([]any)[0].(map[string]any)["review_sent_at"]; got == nil {
		t.Error("inbox lacks review_sent_at after a review mail")
	}
	d := replyMap(t, serveRequest(req(editor, itoa(int(id)), "")))
	if d["review_sent_at"] == nil || strings.Contains(fmt.Sprint(d), hashToken("x")) {
		t.Errorf("detail review_sent_at = %v", d["review_sent_at"])
	}
	cust := d["customer"].(map[string]any)
	if cust["email"] != "Priya@Example.com" || len(d["events"].([]any)) != 1 || d["extras"] != "best_extra: evenings" {
		t.Fatalf("detail = %v", d)
	}
	if resp := serveRequestUpdate(req(editor, itoa(int(id)), `{"address":"1 High St","email":"New@Example.com"}`)); resp.Status != 200 {
		t.Fatalf("update -> %d %s", resp.Status, resp.Body)
	}
	if resp := serveRequestNotes(req(editor, itoa(int(id)), `{"notes":"hello"}`)); resp.Status != 200 {
		t.Fatalf("notes -> %d %s", resp.Status, resp.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM requests r JOIN customers c ON c.id = r.customer_id WHERE r.address = '1 High St' AND r.notes = 'hello' AND c.email_key = 'new@example.com'`); n != 1 {
		t.Fatal("update and notes did not land")
	}
	if resp := serveRequest(req(editor, "999999", "")); resp.Status != 404 {
		t.Fatalf("missing -> %d", resp.Status)
	}
}

func TestInboxCarriesEnquiryValues(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "jsonb_object_agg") {
			return inboxAnswer(c)
		}
		return `[{"id":9,"name":"Ana","service":"","postcode":"","urgency":"","photo_count":0,"created_at":"2027-01-01T00:00:00Z",
			"asked_date":"2027-06-12","units":110,"resource":"North Hall","budget":"20k","clash":2}]`, nil
	}
	for _, q := range []string{inboxListSQL, requestSQL} {
		for _, key := range []string{"'asked_date'", "'units'", "'resource'", "'budget'", "'clash'"} {
			if !strings.Contains(q, key) {
				t.Errorf("SQL lacks %s: %.60s", key, q)
			}
		}
	}
	resp := serveInbox(req(editor, "", ""))
	if resp.Status != 200 {
		t.Fatalf("status %d: %s", resp.Status, resp.Body)
	}
	it := replyMap(t, resp)["items"].([]any)[0].(map[string]any)
	if it["asked_date"] != "2027-06-12" || it["units"] != 110.0 || it["resource"] != "North Hall" || it["budget"] != "20k" || it["clash"] != 2.0 {
		t.Errorf("item = %v", it)
	}
	if _, ok := it["resource_name"]; ok {
		t.Error("dates are off: the space must show as typed")
	}
}

func TestInboxFailsOpenWhenResourcesFail(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"resource_type":"room"}` // dates on; entities.list fails
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "jsonb_object_agg") {
			return inboxAnswer(c)
		}
		return `[{"id":9,"name":"Ana","resource":"North Hall","clash":0}]`, nil
	}
	resp := serveInbox(req(editor, "", ""))
	if resp.Status != 200 {
		t.Fatalf("status %d: %s", resp.Status, resp.Body)
	}
	if it := replyMap(t, resp)["items"].([]any)[0].(map[string]any); it["resource"] != "North Hall" || it["resource_name"] != nil {
		t.Errorf("item = %v", it)
	}
}

func TestMatchResource(t *testing.T) {
	rs := []resource{{Slug: "north-hall", Name: "North Hall"}, {Slug: "lawn", Name: "The Lawn"}}
	for text, want := range map[string]string{"north hall": "north-hall", " NORTH-HALL ": "north-hall", "the lawn": "lawn", "Barn": "", "": ""} {
		got, ok := matchResource(rs, text)
		if got.Slug != want || ok != (want != "") {
			t.Errorf("matchResource(%q) = %q, %v; want %q", text, got.Slug, ok, want)
		}
	}
}
