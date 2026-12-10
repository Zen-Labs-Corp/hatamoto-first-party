package main

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func enqCSVRequest(user *sdk.HTTPUser, kv ...string) sdk.HTTPRequest {
	r := query(kv...)
	r.Pattern = "/admin/enquiries.csv"
	r.User = user
	return r
}

func enqCSVBatch(n int, formSlug string) string {
	items := make([]csvEnquiry, n)
	for i := range items {
		items[i] = csvEnquiry{ID: int64(n - i), SubmissionID: "s1", FormSlug: formSlug, Status: "new", CreatedAt: "2027-01-01T10:00:00+01:00"}
	}
	b, _ := json.Marshal(items)
	return string(b)
}

const oneEnquiry = `[{"id":4,"submission_id":"s1","form_slug":"listing-enquiry","entity_id":"e1","entry":"4 Orchard Row","kind":"viewing",
 "status":"booked","confirmed_at":"2027-01-14T10:30:00Z","routed":"contact","staff_mail":"sent","reply_mail":"sent","confirm_mail":"sent","created_at":"2027-01-01T10:00:00+01:00"}]`

func csvHostWith(t *testing.T, data map[string]any) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return oneEnquiry, nil }
	withFormData(t, []string{"s1"}, map[string]map[string]any{"s1": data}, nil)
	return h
}

func TestEnquiriesCSVOwner(t *testing.T) {
	h := csvHostWith(t, map[string]any{"name": "=SUM(A1)", "email": "ada@example.com", "phone": "+44 1234",
		"message": "Hello,\nthere", "preferred_times": "Sat", "position": "ready"})
	res, _ := serve(enqCSVRequest(owner, "status", "booked", "entry", "e1"))
	if res.Status != http.StatusOK || !strings.HasPrefix(res.Body, csvBOM) {
		t.Fatalf("%d %q", res.Status, res.Body)
	}
	if res.Headers["Content-Type"] != "text/csv; charset=utf-8" || res.Headers["Cache-Control"] != "no-store" ||
		res.Headers["Content-Disposition"] != `attachment; filename="enquiries-2027-01-01.csv"` {
		t.Errorf("headers = %v", res.Headers)
	}
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(res.Body, csvBOM))).ReadAll()
	if err != nil || len(recs) != 2 {
		t.Fatalf("records %v err %v", recs, err)
	}
	if strings.Join(recs[0], ",") != strings.Join(enquiriesCSVHead, ",") {
		t.Errorf("head = %v", recs[0])
	}
	want := []string{"2027-01-01T09:00:00Z", "e1", "4 Orchard Row", "viewing", "booked", "2027-01-14T10:30:00Z", "contact", "sent", "sent", "sent",
		"s1", "'=SUM(A1)", "ada@example.com", "'+44 1234", "Sat", "ready", "Hello, there"}
	if strings.Join(recs[1], "|") != strings.Join(want, "|") {
		t.Errorf("row = %q\nwant  %q", recs[1], want)
	}
	c := h.dbCalls()[0]
	assertGuardWords(t, c.sql)
	if c.args[0] != "booked" || c.args[1] != "e1" || c.args[2] != int64(0) {
		t.Errorf("args = %v", c.args)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "@") {
			t.Errorf("log carries an address: %q", l)
		}
	}
}

func TestEnquiriesCSVRefusals(t *testing.T) {
	h := csvHostWith(t, map[string]any{})
	for _, u := range []*sdk.HTTPUser{editor, nil} {
		if res, _ := serve(enqCSVRequest(u)); res.Status != http.StatusForbidden {
			t.Errorf("%v: %d", u, res.Status)
		}
	}
	if res, _ := serve(enqCSVRequest(owner, "status", "nope")); res.Status != http.StatusBadRequest {
		t.Errorf("bad filter: %d", res.Status)
	}
	if len(h.dbCalls()) != 0 {
		t.Error("db called for a refused request")
	}
}

func TestEnquiriesCSVGoneSubmission(t *testing.T) {
	csvHostWith(t, map[string]any{"name": "x"})
	withFormData(t, nil, nil, nil)
	res, _ := serve(enqCSVRequest(owner))
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(res.Body, csvBOM))).ReadAll()
	if res.Status != http.StatusOK || err != nil || len(recs) != 2 || recs[1][10] != "s1" || recs[1][11] != "" || recs[1][12] != "" {
		t.Errorf("%d %v %v", res.Status, recs, err)
	}
}

func TestEnquiriesCSVTooManyRows(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return enqCSVBatch(csvBatch, "f"), nil }
	res, _ := serve(enqCSVRequest(owner))
	if res.Status != http.StatusRequestEntityTooLarge || !strings.Contains(res.Body, "too many enquiries") {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	if n := len(h.dbCalls()); n != maxCSVRows/csvBatch+1 {
		t.Errorf("%d batches", n)
	}
}

func TestEnquiriesCSVTooManyBytes(t *testing.T) {
	rows := make([]csvEnquiry, 400)
	for i := range rows {
		rows[i] = csvEnquiry{SubmissionID: "s1", FormSlug: "listing-enquiry"}
	}
	subs := map[string]map[string]submission{"listing-enquiry": {"s1": {Data: map[string]any{"message": strings.Repeat("m", 2000)}}}}
	if _, fits, err := enquiriesCSV(rows, subs, maxCSVBytes); fits || err != nil {
		t.Fatalf("fits %v err %v", fits, err)
	}
	if _, fits, err := enquiriesCSV(rows[:10], subs, maxCSVBytes); !fits || err != nil {
		t.Fatalf("small file: fits %v err %v", fits, err)
	}
}

func TestEnquiriesCSVDeadline(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return enqCSVBatch(300, "f"), nil }
	// The batch repeats one submission id that the form never holds: the read
	// pages through a form of 450 submissions and the clock moves on every read.
	ids := make([]string, 450)
	for i := range ids {
		ids[i] = "other" + string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	orig := now
	t.Cleanup(func() { now = orig })
	clock := orig()
	now = func() time.Time { return clock }
	withFormData(t, ids, map[string]map[string]any{}, func() error { clock = clock.Add(4 * time.Second); return nil })
	res, _ := serve(enqCSVRequest(owner))
	if res.Status != http.StatusServiceUnavailable || !strings.Contains(res.Body, "could not all be read in time: narrow the filter") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}

func TestEnquiriesCSVSubmissionError(t *testing.T) {
	csvHostWith(t, map[string]any{})
	withFormData(t, nil, nil, func() error { return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret"} })
	res, _ := serve(enqCSVRequest(owner))
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "secret") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}

func TestEnquiriesCSVDBError(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "database: lst_enquiries"}
	}
	res, _ := serve(enqCSVRequest(owner))
	if res.Status != http.StatusServiceUnavailable || strings.Contains(strings.ToLower(res.Body), "database") {
		t.Errorf("%d %s", res.Status, res.Body)
	}
}
