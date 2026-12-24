package main

import (
	"encoding/csv"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// csvHost serves sqlMembersCSV from rows, like the keyset query: ids above
// the cursor, ascending, at most csvPage.
func csvHost(h *fakeHost, rows []csvMember) {
	h.db[sqlMembersCSV] = func(a []any) (string, int64, error) {
		var out []csvMember
		for _, r := range rows {
			if r.ID > argInt(a, 0) && len(out) < csvPage {
				out = append(out, r)
			}
		}
		return mustJSON(out), 0, nil
	}
}

func getCSV(user *sdk.HTTPUser) sdk.HTTPResponse {
	return do(sdk.HTTPRequest{Method: "GET", Path: "/admin/members.csv", Pattern: "/admin/members.csv", User: user})
}

func TestMembersCSV(t *testing.T) {
	h, _ := site(t)
	future := t0.Add(48 * time.Hour)
	var rows []csvMember
	for i := int64(1); i <= 501; i++ {
		rows = append(rows, csvMember{ID: i, Email: "m" + strconv.FormatInt(i, 10) + "@example.com", Status: "active", Created: t0, ListsOn: 1})
	}
	rows[0].Name, rows[0].Labels = "=HYPERLINK(1)", []string{"VIP", "Press, Kit"}
	rows[1].ListsOn, rows[1].CompUntil = 0, &future
	rows[3].CustomerID, rows[3].TierSlug, rows[3].PlanStatus, rows[3].PeriodEnd = "cus_test1", "pro", "active", &future
	rows[4].CompTier = "team"
	rows[2].Status, rows[2].Note = "unsubscribed", "line\nbreak, \"quoted\""
	rows[0].Courses, rows[0].Finished = []string{"go-basics", "sql"}, []string{"sql"}
	rows[1].Courses = []string{"=cmd"}
	csvHost(h, rows)
	serve := h.db[sqlMembersCSV]
	var cut []any
	h.db[sqlMembersCSV] = func(a []any) (string, int64, error) { cut = a; return serve(a) }

	res := getCSV(asEditor)
	if len(cut) != 2 || argTime(cut, 1) != t0 {
		t.Errorf("query args %v, want the request time %v", cut, t0)
	}
	if res.Status != 200 || res.Headers["Content-Type"] != "text/csv; charset=utf-8" || res.Headers["Cache-Control"] != "no-store" ||
		res.Headers["Content-Disposition"] != `attachment; filename="members.csv"` {
		t.Fatalf("%d %v", res.Status, res.Headers)
	}
	recs, err := csv.NewReader(strings.NewReader(res.Body)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(recs[0], membersCSVHead) {
		t.Fatalf("header %v", recs[0])
	}
	if len(recs) != 502 {
		t.Fatalf("%d records", len(recs))
	}
	for i, rec := range recs[1:] {
		if rec[0] != strconv.Itoa(i+1) {
			t.Fatalf("row %d has id %s: pages are not in id order", i, rec[0])
		}
	}
	first, second, third := recs[1], recs[2], recs[3]
	if first[2] != "'=HYPERLINK(1)" || first[9] != "VIP,Press, Kit" || first[4] != "true" || first[5] != "false" || first[7] != "2027-01-01T12:00:00Z" {
		t.Errorf("first row %q", first)
	}
	if second[4] != "false" || second[5] != "true" {
		t.Errorf("comp row %q", second)
	}
	if third[4] != "false" || third[3] != "line\nbreak, \"quoted\"" {
		t.Errorf("unsubscribed row %q", third)
	}
	if first[11] != "go-basics,sql" || first[12] != "sql" || second[11] != "'=cmd" || second[12] != "" || third[11] != "" {
		t.Errorf("course columns %q %q %q", first[11:], second[11:], third[11:])
	}
	for _, i := range []int{6, 8, 10} {
		if first[i] != "" {
			t.Errorf("column %s is not empty for a free member", membersCSVHead[i])
		}
	}
	paid, comped := recs[4], recs[5]
	if paid[6] != "cus_test1" || paid[10] != "pro" || paid[5] != "false" {
		t.Errorf("subscriber row %q", paid)
	}
	if comped[5] != "true" || comped[10] != "team" || comped[6] != "" {
		t.Errorf("comp row %q", comped)
	}
	if n := len(h.callsOf(sdk.FnDBQuery)); n != 2 {
		t.Errorf("%d queries for 501 rows", n)
	}
	if res := getCSV(nil); res.Status != 403 {
		t.Errorf("nil user: %d", res.Status)
	}
	if res := getCSV(asViewer); res.Status != 403 {
		t.Errorf("viewer: %d", res.Status)
	}
	if res := getCSV(asOwner); res.Status != 200 {
		t.Errorf("owner: %d", res.Status)
	}
}

func TestMembersCSVTooLarge(t *testing.T) {
	h, _ := site(t)
	note := strings.Repeat("x", 1900)
	var rows []csvMember
	for i := int64(1); i <= 500; i++ {
		rows = append(rows, csvMember{ID: i, Email: "m" + strconv.FormatInt(i, 10) + "@example.com", Note: note, Status: "active", Created: t0})
	}
	csvHost(h, rows)
	res := getCSV(asEditor)
	if res.Status != 413 || strings.Contains(res.Body, "xxx") || !strings.Contains(res.Body, "export too large") {
		t.Fatalf("%d %.80s", res.Status, res.Body)
	}
}
