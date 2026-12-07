package main

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// useDryCSV registers the statements of the dry-run CSV and the run list over
// the dry-run model.
func (m *dryModel) useDryCSV() {
	after := func(r *dryRow, c, l int) bool { return r.Chunk > c || r.Chunk == c && r.Line > l }
	m.h.db[sqlRunStateOnly] = func(a []any) (string, int64, error) {
		if run := m.runs[a[0].(string)]; run != nil {
			return fmt.Sprintf(`[{"state":%q}]`, run.State), 0, nil
		}
		return `[]`, 0, nil
	}
	m.h.db[sqlDryRunSkip] = func(a []any) (string, int64, error) {
		rows := m.sync()
		if off := int(argInt(a, 1)); off < len(rows) {
			return fmt.Sprintf(`[{"c":%d,"l":%d}]`, rows[off].Chunk, rows[off].Line), 0, nil
		}
		return `[]`, 0, nil
	}
	m.h.db[sqlDryRunPage] = func(a []any) (string, int64, error) {
		out := []map[string]any{}
		for _, r := range m.sync() {
			if after(r, int(argInt(a, 1)), int(argInt(a, 2))) && len(out) < int(argInt(a, 3)) {
				out = append(out, map[string]any{"c": r.Chunk, "l": r.Line, "e": r.Email, "o": r.Outcome, "t": r.TierSlug, "s": r.St, "k": r.Reason})
			}
		}
		return mustJSON(out), 0, nil
	}
	m.h.db[sqlRuns] = func([]any) (string, int64, error) {
		out := []map[string]any{}
		for id, run := range m.runs {
			out = append(out, map[string]any{"id": id, "file": "members.csv", "preset": run.Preset, "state": run.State, "rows": len(m.rows), "counts": run.Counts})
		}
		return mustJSON(out), 0, nil
	}
}

func getRunCSV(user *sdk.HTTPUser, query map[string][]string) sdk.HTTPResponse {
	return do(sdk.HTTPRequest{Method: "GET", Path: "/admin/import/dry-run.csv", Pattern: "/admin/import/dry-run.csv", User: user, Query: query})
}

func csvQuery(part string) map[string][]string {
	q := map[string][]string{"run": {testRun}}
	if part != "" {
		q["part"] = []string{part}
	}
	return q
}

func readCSV(t *testing.T, res sdk.HTTPResponse) [][]string {
	t.Helper()
	if res.Status != 200 {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	recs, err := csv.NewReader(strings.NewReader(res.Body)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestDryRunCSV(t *testing.T) {
	r := newDryRig(t, stripeOn)
	r.m.useDryCSV()
	r.m.members["off1@example.com"] = [2]string{}
	r.stripeAccount("cus_ExampleOne1")
	r.stage(t, "platform_g.csv", presetG, nil, 3)

	if res := getRunCSV(asOwner, csvQuery("")); res.Status != 409 {
		t.Fatalf("run not checked: %d %s", res.Status, res.Body)
	}
	r.runToDone(t)
	r.m.findLine(11).Email = "=HYPERLINK(\"http://example.com\")"

	res := getRunCSV(asOwner, csvQuery(""))
	if res.Headers["Content-Type"] != "text/csv; charset=utf-8" || res.Headers["Cache-Control"] != "no-store" ||
		res.Headers["Content-Disposition"] != `attachment; filename="dry-run-01234567-1.csv"` {
		t.Fatalf("headers %v", res.Headers)
	}
	recs := readCSV(t, res)
	if !slices.Equal(recs[0], dryRunCSVHead) {
		t.Fatalf("header %v", recs[0])
	}
	want := [][]string{
		{"2", "free1@example.com", "free", "", "", ""},
		{"3", "paid1@example.com", "paid (found)", "supporter", "active", ""},
		{"4", "paid2@example.com", "free", "", "", ""},
		{"5", "comp1@example.com", "comp", "press", "", ""},
		{"6", "comp2@example.com", "free", "", "", "comp without tier or end date"},
		{"7", "off1@example.com", "already a member (merged)", "", "", ""},
		{"8", "paidoff@example.com", "paid (not found: imported as free)", "", "", "not found in Stripe"},
		{"9", "gone1@example.com", "invalid address", "", "", "deleted member"},
		{"10", "free1@example.com", "duplicate (merged)", "", "", ""},
		{"11", "'=HYPERLINK(\"http://example.com\")", "invalid address", "", "", "invalid address"},
		{"12", "labels1@example.com", "free", "", "", "label skipped"},
		{"13", "quoted@example.com", "free", "", "", ""},
	}
	if len(recs)-1 != len(want) {
		t.Fatalf("%d rows, want %d: %v", len(recs)-1, len(want), recs)
	}
	for i, w := range want {
		if !slices.Equal(recs[i+1], w) {
			t.Errorf("row %d: %q, want %q", i+1, recs[i+1], w)
		}
	}
	if res := getRunCSV(asOwner, csvQuery("2")); res.Status != 404 {
		t.Errorf("part past the end: %d", res.Status)
	}
	for _, bad := range []string{"0", "21", "x", "-1"} {
		if res := getRunCSV(asOwner, csvQuery(bad)); res.Status != 400 {
			t.Errorf("part %q: %d", bad, res.Status)
		}
	}
	if res := getRunCSV(asOwner, map[string][]string{"run": {"nope"}}); res.Status != 400 {
		t.Errorf("bad run: %d", res.Status)
	}
	if res := getRunCSV(asOwner, map[string][]string{"run": {strings.Repeat("a", 32)}}); res.Status != 404 {
		t.Errorf("unknown run: %d", res.Status)
	}
	for _, u := range []*sdk.HTTPUser{asEditor, asViewer, nil} {
		n := len(r.h.calls)
		if res := getRunCSV(u, csvQuery("")); res.Status != 403 || len(r.h.calls) != n {
			t.Errorf("user %v: %d", u, res.Status)
		}
	}
	if head := do(sdk.HTTPRequest{Method: "HEAD", Path: "/admin/import/dry-run.csv", Pattern: "/admin/import/dry-run.csv", User: asEditor, Query: csvQuery("")}); head.Status != 403 {
		t.Errorf("HEAD as editor: %d", head.Status)
	}
}

// stageMany stages n generic rows in chunks of at most maxRowsPerChunk and marks
// the run checked with every row free.
func (r *dryRig) stageMany(t *testing.T, n int) {
	t.Helper()
	chunks := (n + maxRowsPerChunk - 1) / maxRowsPerChunk
	for c := 0; c < chunks; c++ {
		size := min(maxRowsPerChunk, n-c*maxRowsPerChunk)
		rows := make([][]string, size)
		for i := range rows {
			rows[i] = []string{fmt.Sprintf("m%d@example.com", c*maxRowsPerChunk+i)}
		}
		body := chunkBody{Run: testRun, Chunk: c, Chunks: chunks, File: "big.csv", Preset: presetGeneric, Mapping: mapping{"email": "e"},
			Header: []string{"e"}, Rows: rows, FirstLine: 2 + c*maxRowsPerChunk}
		if code, out := send(t, body); code != 200 {
			t.Fatalf("%d %v", code, out)
		}
	}
	for _, row := range r.m.sync() {
		row.Outcome = "free"
	}
	r.m.runs[testRun].State = "checked"
}

func TestDryRunCSVParts(t *testing.T) {
	r := newDryRig(t, stripeOn)
	r.m.useDryCSV()
	r.stageMany(t, dryRunPartRows+1)

	one := readCSV(t, getRunCSV(asOwner, csvQuery("1")))
	if len(one) != dryRunPartRows+1 || one[1][0] != "2" || one[dryRunPartRows][0] != fmt.Sprint(dryRunPartRows+1) {
		t.Fatalf("part 1: %d records, first %v last %v", len(one), one[1], one[len(one)-1])
	}
	two := readCSV(t, getRunCSV(asOwner, csvQuery("2")))
	if len(two) != 2 || !slices.Equal(two[0], dryRunCSVHead) || two[1][0] != fmt.Sprint(dryRunPartRows+2) || two[1][1] != fmt.Sprintf("m%d@example.com", dryRunPartRows) {
		t.Fatalf("part 2: %v", two)
	}
	if res := getRunCSV(asOwner, csvQuery("3")); res.Status != 404 {
		t.Errorf("part 3: %d", res.Status)
	}
	// every staged row once across the parts
	seen := map[string]bool{}
	for _, rec := range append(one[1:], two[1:]...) {
		if seen[rec[1]] {
			t.Errorf("%s listed twice", rec[1])
		}
		seen[rec[1]] = true
	}
	if len(seen) != dryRunPartRows+1 {
		t.Errorf("%d rows listed", len(seen))
	}
}

func TestDryRunCSVTooLarge(t *testing.T) {
	r := newDryRig(t, stripeOn)
	r.m.useDryCSV()
	r.stageMany(t, dryRunPartRows)
	for _, row := range r.m.sync() {
		row.Reason = strings.Repeat("x", 200)
	}
	res := getRunCSV(asOwner, csvQuery("1"))
	if res.Status != http.StatusRequestEntityTooLarge || !strings.Contains(res.Body, "part too large") || strings.Contains(res.Body, "m1@example.com") {
		t.Fatalf("%d %.200s", res.Status, res.Body)
	}
}

func TestImportRuns(t *testing.T) {
	r := newDryRig(t, `{}`)
	r.m.useDryCSV()
	r.stage(t, "platform_g.csv", presetG, nil, 2)
	code, out := adminGet(t, "/admin/import/runs", asOwner, nil)
	if code != 200 || out["ok"] != true || out["stripe_ready"] != false || out["reconcile_mode"] != "dry" || out["default_tier"] != "" {
		t.Fatalf("%d %v", code, out)
	}
	runs := out["runs"].([]any)
	if len(runs) != 1 {
		t.Fatalf("runs: %v", runs)
	}
	run := runs[0].(map[string]any)
	for _, k := range []string{"id", "file", "preset", "state", "rows", "counts"} {
		if _, ok := run[k]; !ok {
			t.Errorf("run lacks %s: %v", k, run)
		}
	}
	if run["id"] != testRun || run["state"] != "staging" || run["preset"] != presetG {
		t.Errorf("run: %v", run)
	}
	if strings.Contains(fmt.Sprint(out), "@") {
		t.Errorf("an address in the runs answer: %v", out)
	}

	r.h.settings = `{"stripe_secret_key":"` + testStripeKey + `","reconcile_mode":"off","import_default_tier":"supporter"}`
	_, out = adminGet(t, "/admin/import/runs", asOwner, nil)
	if out["stripe_ready"] != true || out["reconcile_mode"] != "off" || out["default_tier"] != "supporter" || strings.Contains(fmt.Sprint(out), testStripeKey) {
		t.Errorf("settings: %v", out)
	}
	for _, u := range []*sdk.HTTPUser{asEditor, asViewer, nil} {
		if code, _ := adminGet(t, "/admin/import/runs", u, nil); code != 403 {
			t.Errorf("user %v: %d", u, code)
		}
	}
}
