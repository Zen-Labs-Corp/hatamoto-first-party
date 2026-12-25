package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var (
	owner  = &sdk.HTTPUser{Role: "owner"}
	editor = &sdk.HTTPUser{Role: "editor"}
)

func enqGet(t *testing.T, pattern string, user *sdk.HTTPUser, q map[string][]string) (int, map[string]any) {
	t.Helper()
	return enqRun(t, sdk.HTTPRequest{Method: http.MethodGet, Path: pattern, Pattern: pattern, User: user, Query: q})
}

func enqPost(t *testing.T, pattern string, pv map[string]string, user *sdk.HTTPUser, body string) (int, map[string]any) {
	t.Helper()
	return enqRun(t, sdk.HTTPRequest{Method: http.MethodPost, Path: pattern, Pattern: pattern, PathValues: pv, User: user, Body: body})
}

func enqRun(t *testing.T, r sdk.HTTPRequest) (int, map[string]any) {
	t.Helper()
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if strings.HasPrefix(res.Headers["Content-Type"], "application/json") {
		if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
			t.Fatalf("%s %s: body %q: %v", r.Method, r.Pattern, res.Body, err)
		}
	}
	return res.Status, body
}

// withFormData answers forms.submissions from submissions keyed by id, newest
// first in id order given by order. fail, when set, is called on every read.
func withFormData(t *testing.T, order []string, data map[string]map[string]any, fail func() error) {
	t.Helper()
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnFormsSubmissions {
			return inner(fn, args, out)
		}
		if fail != nil {
			if err := fail(); err != nil {
				return err
			}
		}
		a := args.(map[string]any)
		offset, limit := a["offset"].(int), a["limit"].(int)
		var items []string
		for i := offset; i < len(order) && i < offset+limit; i++ {
			d, _ := json.Marshal(data[order[i]])
			items = append(items, fmt.Sprintf(`{"id":%q,"status":"new","data":%s,"created_at":"2027-01-01T00:00:00Z"}`, order[i], d))
		}
		return json.Unmarshal([]byte(fmt.Sprintf(`{"items":[%s],"total":%d}`, strings.Join(items, ","), len(order))), out)
	}
}

const listAnswer = `{"items":[
 {"id":9,"submission_id":"s9","form_slug":"listing-enquiry","entity_id":"e1","entry_name":"4 Orchard Row","kind":"viewing","status":"new","confirmed_at":null,"routed":"contact","staff_mail":"sent","reply_mail":"sent","confirm_mail":"","created_at":"2027-01-01T10:00:00Z"},
 {"id":8,"submission_id":"s8","form_slug":"listing-enquiry","entity_id":null,"entry_name":null,"kind":"info","status":"closed","confirmed_at":null,"routed":"none","staff_mail":"none","reply_mail":"none","confirm_mail":"","created_at":"2027-01-01T09:00:00Z"}],
 "total":2,"counts":{"new":1,"closed":1},"entries":[{"id":"e1","name":"4 Orchard Row"}],"mail_unavailable":true}`

func listHostWith(t *testing.T) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return listAnswer, nil }
	h.siteInfo = `{"time_zone":"Australia/Sydney"}`
	withFormData(t, []string{"s9"}, map[string]map[string]any{
		"s9": {"name": "Ada Example", "email": "ada@example.com"},
	}, nil)
	return h
}

func TestEnquiriesListShape(t *testing.T) {
	h := listHostWith(t)
	h.settings = `{"owner_email":"owner@example.com"}`
	for _, u := range []*sdk.HTTPUser{owner, editor} {
		code, body := enqGet(t, "/admin/enquiries", u, nil)
		if code != http.StatusOK {
			t.Fatalf("%s: %d", u.Role, code)
		}
		items := body["items"].([]any)
		first, second := items[0].(map[string]any), items[1].(map[string]any)
		if first["name"] != "Ada Example" || first["email"] != "ada@example.com" || first["found"] != true {
			t.Errorf("first = %v", first)
		}
		if second["name"] != "" || second["email"] != "" || second["found"] != false {
			t.Errorf("second = %v", second)
		}
		if body["role"] != u.Role || body["owner_email_set"] != true || body["mail_unavailable"] != true ||
			body["time_zone"] != "Australia/Sydney" || body["per_page"] != float64(50) || body["page"] != float64(1) || body["visit_label"] != "Viewing" {
			t.Errorf("body = %v", body)
		}
	}
	for _, c := range h.dbCalls() {
		assertGuardWords(t, c.sql)
		for _, a := range c.args {
			if s, ok := a.(string); ok && (strings.Contains(s, "Ada") || strings.Contains(s, "@")) {
				t.Errorf("db arg carries a field value: %q", s)
			}
		}
	}
	for _, l := range h.logs {
		if strings.Contains(l, "Ada") || strings.Contains(l, "@") {
			t.Errorf("log carries a field value: %q", l)
		}
	}
}

func TestEnquiriesListOwnerEmailBlank(t *testing.T) {
	listHostWith(t)
	_, body := enqGet(t, "/admin/enquiries", owner, nil)
	if body["owner_email_set"] != false {
		t.Errorf("owner_email_set = %v", body["owner_email_set"])
	}
}

func TestEnquiriesListNoUser(t *testing.T) {
	h := listHostWith(t)
	if code, _ := enqGet(t, "/admin/enquiries", nil, nil); code != http.StatusForbidden {
		t.Errorf("code = %d", code)
	}
	if len(h.dbCalls()) != 0 {
		t.Error("db called")
	}
}

func TestEnquiriesListFilters(t *testing.T) {
	h := listHostWith(t)
	enqGet(t, "/admin/enquiries", owner, map[string][]string{"status": {"booked"}, "entry": {"e1"}, "page": {"3"}, "other": {"x"}})
	c := h.dbCalls()[0]
	if len(c.args) != 3 || c.args[0] != "booked" || c.args[1] != "e1" || c.args[2] != 100 {
		t.Errorf("args = %v", c.args)
	}
	if strings.Contains(c.sql, "booked") || strings.Contains(c.sql, "e1") {
		t.Error("input in the SQL text")
	}
}

func TestEnquiriesListBadQuery(t *testing.T) {
	h := listHostWith(t)
	for _, q := range []map[string][]string{
		{"status": {"nope"}}, {"page": {"0"}}, {"page": {"1001"}}, {"page": {"x"}}, {"entry": {strings.Repeat("a", 65)}},
	} {
		code, body := enqGet(t, "/admin/enquiries", owner, q)
		if code != http.StatusBadRequest || body["error"] == "" {
			t.Errorf("%v: %d %v", q, code, body)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("db called for a bad query")
	}
}

func TestEnquiriesListSubmissionsFailure(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return listAnswer, nil }
	h.siteInfo = `{"time_zone":"UTC"}`
	withFormData(t, nil, nil, func() error { return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom"} })
	code, body := enqGet(t, "/admin/enquiries", owner, nil)
	if code != http.StatusOK {
		t.Fatalf("code = %d", code)
	}
	for _, it := range body["items"].([]any) {
		m := it.(map[string]any)
		if m["name"] != "" || m["email"] != "" || m["found"] != false || m["unknown"] != true {
			t.Errorf("item = %v", m)
		}
	}
}

func TestEnquiriesListDBError(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("database: relation lst_enquiries is missing") }
	res, _ := serve(adminRequest("/admin/enquiries", owner))
	low := strings.ToLower(res.Body)
	if res.Status != http.StatusServiceUnavailable || strings.Contains(low, "database") || strings.Contains(low, "relation") {
		t.Errorf("%d %q", res.Status, res.Body)
	}
}

func TestEnquiryStatusUpdates(t *testing.T) {
	for _, u := range []*sdk.HTTPUser{owner, editor} {
		h := newFakeHost(t)
		code, body := enqPost(t, "/admin/enquiries/{id}/status", map[string]string{"id": "42"}, u, `{"status":"contacted"}`)
		if code != http.StatusOK || body["ok"] != true {
			t.Fatalf("%s: %d %v", u.Role, code, body)
		}
		c := h.dbCalls()[0]
		if len(c.args) != 2 || c.args[0] != "42" || c.args[1] != "contacted" {
			t.Errorf("args = %v", c.args)
		}
		assertGuardWords(t, c.sql)
	}
}

func TestEnquiryStatusRefusals(t *testing.T) {
	h := newFakeHost(t)
	pv := map[string]string{"id": "42"}
	for _, body := range []string{`{"status":"booked"}`, `{"status":""}`, `{}`, `{"status":"new","x":1}`, `nope`, `{"status":"new"} {}`} {
		if code, _ := enqPost(t, "/admin/enquiries/{id}/status", pv, owner, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, code)
		}
	}
	for _, id := range []string{"x", "0", "01", "", "1234567890123456789012"} {
		if code, _ := enqPost(t, "/admin/enquiries/{id}/status", map[string]string{"id": id}, owner, `{"status":"new"}`); code != http.StatusNotFound {
			t.Errorf("id %q: %d", id, code)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Error("db called for a refused request")
	}
}

func TestEnquiryStatusNoRowsAndErrors(t *testing.T) {
	h := newFakeHost(t)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBExec {
			return jsonInto(`{"rows_affected":0}`, out)
		}
		return inner(fn, args, out)
	}
	if code, _ := enqPost(t, "/admin/enquiries/{id}/status", map[string]string{"id": "7"}, owner, `{"status":"new"}`); code != http.StatusNotFound {
		t.Errorf("0 rows: %d", code)
	}
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBExec {
			return errors.New("database: secret detail")
		}
		return inner(fn, args, out)
	}
	res, _ := serve(sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/admin/enquiries/{id}/status", PathValues: map[string]string{"id": "7"}, User: owner, Body: `{"status":"new"}`})
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "secret") {
		t.Errorf("db error: %d %q", res.Status, res.Body)
	}
	_ = h
}

// Rows older than the search cap are unknown, not gone; with a complete search
// a missing submission is gone.
func TestEnquiriesListUnknownWhenSearchIncomplete(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return listAnswer, nil }
	h.siteInfo = `{"time_zone":"UTC"}`
	order := ids("n", 0, 10*subPageSize+50)
	data := map[string]map[string]any{}
	for _, id := range order {
		data[id] = map[string]any{}
	}
	withFormData(t, order, data, nil)
	_, body := enqGet(t, "/admin/enquiries", owner, nil)
	for _, it := range body["items"].([]any) {
		if m := it.(map[string]any); m["found"] != false || m["unknown"] != true {
			t.Errorf("capped: %v", m)
		}
	}
	withFormData(t, nil, nil, nil)
	_, body = enqGet(t, "/admin/enquiries", owner, nil)
	for _, it := range body["items"].([]any) {
		if m := it.(map[string]any); m["found"] != false || m["unknown"] != false {
			t.Errorf("complete: %v", m)
		}
	}
}
