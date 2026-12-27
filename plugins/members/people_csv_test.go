package main

import (
	"encoding/csv"
	"strings"
	"testing"
)

func csvRecords(t *testing.T, body string) [][]string {
	t.Helper()
	recs, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestPeopleCSV(t *testing.T) {
	h, m, _ := tripEnv(t)
	q := map[string][]string{"view": {"people"}}

	res := officeGet(t, "/admin/members.csv", asEditor, q)
	if res.Status != 200 || !strings.HasPrefix(res.Headers["Content-Type"], "text/csv") || res.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("editor: %d %v", res.Status, res.Headers)
	}
	recs := csvRecords(t, res.Body)
	head := strings.Join(recs[0], ",")
	if !strings.Contains(head, "school") || strings.Contains(head, "emergency") || strings.Contains(head, "medical") || strings.Contains(head, "allergy") {
		t.Errorf("editor header = %s", head)
	}
	for _, s := range []string{openSentinel, "Kai", "555", "S("} {
		if strings.Contains(res.Body, s) {
			t.Errorf("editor CSV holds %q", s)
		}
	}
	if len(m.sealOpens) != 0 {
		t.Errorf("an editor CSV wrote %d rows", len(m.sealOpens))
	}
	if len(recs) != 3 || recs[2][0] != "Sam" || recs[2][1] != "2018-02-03" || recs[2][4] != "Ada" || recs[2][5] != "ada@example.com" {
		t.Errorf("rows = %v", recs)
	}

	res = officeGet(t, "/admin/members.csv", asOwner, q)
	recs = csvRecords(t, res.Body)
	head = strings.Join(recs[0], ",")
	for _, want := range []string{"emergency_name", "emergency_phone", "medical_notes", "allergy"} {
		if !strings.Contains(head, want) {
			t.Errorf("owner header lacks %s: %s", want, head)
		}
	}
	for _, want := range []string{openSentinel, "Kai", "555", openSentinel + "-allergy"} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("owner CSV lacks %q", want)
		}
	}
	if len(m.sealOpens) != 2 || m.sealOpens[0].Action != "csv" || m.sealOpens[0].UserID != "u-owner" {
		t.Errorf("seal_opens = %+v", m.sealOpens)
	}
	// A cell a spreadsheet would run as a formula is quoted.
	if !strings.Contains(res.Body, "'=HYPERLINK(1)") || strings.Contains(res.Body, ",=HYPERLINK") {
		t.Errorf("formula cell: %s", res.Body)
	}
	for _, l := range h.logs {
		if strings.Contains(l, openSentinel) || strings.Contains(l, "Kai") {
			t.Errorf("log holds a value: %q", l)
		}
	}
	for _, u := range []string{"viewer", "nobody"} {
		user := asViewer
		if u == "nobody" {
			user = nil
		}
		if res := officeGet(t, "/admin/members.csv", user, q); res.Status != 403 {
			t.Errorf("%s: %d", u, res.Status)
		}
	}
}
