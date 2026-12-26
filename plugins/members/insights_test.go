package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// insFake answers the dashboard statements with canned cells and records the
// arguments of each.
type insFake struct {
	now, mrr, snaps, paths, opens, issues, sources string
	args                                           map[string][]any
}

func (h *fakeHost) useInsights() *insFake {
	f := &insFake{
		now: `{"members":0,"members_30d":0,"paid":0,"ftp_base":0,"ftp_paid":0}`, mrr: `[]`, snaps: `[]`,
		paths: `[]`, opens: `{}`, issues: `[]`, sources: `{"labels":{},"stored":{}}`,
		args: map[string][]any{},
	}
	reg := func(name, sql string, cell *string) {
		h.db[sql] = func(a []any) (string, int64, error) { f.args[name] = a; return *cell, 0, nil }
	}
	reg("now", sqlInsightsNow, &f.now)
	reg("mrr", sqlMRR, &f.mrr)
	reg("snaps", sqlSnapshotsWindow, &f.snaps)
	reg("paths", sqlTopPaths, &f.paths)
	reg("opens", sqlOpensByEntity, &f.opens)
	reg("issues", sqlIssues, &f.issues)
	reg("sources", sqlSources, &f.sources)
	return f
}

// snapsJSON is one snapshot per day from..to (inclusive), built by fn.
func snapsJSON(from, to time.Time, fn func(d time.Time) snapRow) string {
	var rows []snapRow
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		r := fn(d)
		r.Day = d.Format(snapshotDayLayout)
		rows = append(rows, r)
	}
	b, _ := json.Marshal(rows)
	return string(b)
}

func insightsGet(t *testing.T, pattern string, user *sdk.HTTPUser) (int, map[string]any) {
	t.Helper()
	path, view, _ := strings.Cut(pattern, "?view=")
	var q map[string][]string
	if view != "" {
		q = map[string][]string{"view": {view}}
	}
	return adminGet(t, path, user, q)
}

func TestInsightsNoEntityWrite(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"FnEntitiesUpdate", "entities.update", "changeset."} {
			if strings.Contains(string(src), bad) {
				t.Errorf("%s contains %q: the members plugin writes no entity", f, bad)
			}
		}
	}
}

func TestInsights(t *testing.T) {
	h, _ := site(t)
	f := h.useInsights()
	// t0 = 2027-01-01; the base snapshot is the one of 2026-12-02 (30 days back).
	base := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	today := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	f.snaps = snapsJSON(base, today, func(d time.Time) snapRow {
		r := snapRow{Members: 500, Paid: 100, MRR: 2000, Currency: "EUR"}
		// 2 members left on each of three days: 6 of the 100 paid at the base.
		if d.Day() == 12 || d.Day() == 22 || d.Day() == 31 {
			r.Churned = 2
		}
		return r
	})
	f.now = `{"members":520,"members_30d":40,"paid":110,"ftp_base":10,"ftp_paid":2}`
	f.mrr = `[{"currency":"EUR","minor":2600,"estimated":true,"n":9},{"currency":"USD","minor":500,"estimated":false,"n":1}]`
	code, got := insightsGet(t, "/admin/insights", asOwner)
	if code != 200 || got["ok"] != true {
		t.Fatalf("%d %v", code, got)
	}
	want := map[string]any{
		"members": 520.0, "members_30d": 40.0, "paid": 110.0,
		"paid_delta":       10.0, // 110 now - 100 at the base
		"mrr_change_pct":   30.0, // (2600-2000)/2000
		"churn_pct":        6.0,  // (2+2+2)/100
		"churn_note":       "",
		"free_to_paid_pct": 20.0, // 2 of 10 signups
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s = %v, want %v", k, got[k], w)
		}
	}
	mrr, _ := got["mrr"].([]any)
	if len(mrr) != 2 {
		t.Fatalf("mrr %v", got["mrr"])
	}
	if e := mrr[0].(map[string]any); e["currency"] != "EUR" || e["minor"] != 2600.0 || e["estimated"] != true {
		t.Errorf("headline %v", e)
	}
	if e := mrr[1].(map[string]any); e["currency"] != "USD" || e["minor"] != 500.0 || e["estimated"] != false {
		t.Errorf("second %v", e)
	}
	weeks, _ := got["weeks"].([]any)
	if len(weeks) < 4 || weeks[len(weeks)-1].(map[string]any)["week"] != "2026-W53" {
		t.Errorf("weeks %v", got["weeks"])
	}
	if a := f.args["now"]; a[0] != "2026-12-02T12:00:00Z" || a[1] != "2026-10-03T12:00:00Z" {
		t.Errorf("count windows %v", a)
	}
	if a := f.args["snaps"]; a[0] != "2026-09-09" { // 114 days back
		t.Errorf("snapshot window %v", a)
	}
	for _, u := range []*sdk.HTTPUser{asEditor, asViewer, nil} {
		if code, _ := insightsGet(t, "/admin/insights", u); code != 403 {
			t.Errorf("%v: %d", u, code)
		}
	}
}

func TestInsightsYoungHistory(t *testing.T) {
	h, _ := site(t)
	f := h.useInsights()
	f.snaps = snapsJSON(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		func(time.Time) snapRow { return snapRow{Paid: 5, Churned: 1} })
	f.now = `{"members":9,"members_30d":9,"paid":5,"ftp_base":0,"ftp_paid":0}`
	_, got := insightsGet(t, "/admin/insights", asOwner)
	if got["churn_pct"] != nil || !strings.Contains(got["churn_note"].(string), "History begins at install") {
		t.Errorf("churn %v note %v", got["churn_pct"], got["churn_note"])
	}
	for _, k := range []string{"paid_delta", "mrr_change_pct", "free_to_paid_pct"} {
		if v, ok := got[k]; !ok || v != nil {
			t.Errorf("%s = %v (present %v), want null", k, v, ok)
		}
	}
	if m, _ := got["mrr"].([]any); m == nil || len(m) != 0 {
		t.Errorf("mrr %v", got["mrr"])
	}
}

func TestInsightsPosts(t *testing.T) {
	h, _ := site(t)
	f := h.useInsights()
	f.paths = `[{"path":"/a","signups":3,"paid":1},{"path":"/gone","signups":2,"paid":0},{"path":"/b","signups":1,"paid":0}]`
	h.entities = []map[string]any{
		{"id": "e1", "path": "/a", "name": "Post A"},
		{"id": "e2", "path": "/b", "name": "Post B"},
	}
	f.opens = `{"e1":{"sent":10,"opened":6}}`
	f.issues = `[{"title":"Issue 2","sent":20,"opened":5,"clicked":2},{"title":"Issue 1","sent":10,"opened":6,"clicked":0}]`
	code, got := insightsGet(t, "/admin/insights?view=posts", asOwner)
	if code != 200 {
		t.Fatalf("%d %v", code, got)
	}
	posts := got["posts"].([]any)
	if len(posts) != 3 {
		t.Fatalf("posts %v", posts)
	}
	a, gone, b := posts[0].(map[string]any), posts[1].(map[string]any), posts[2].(map[string]any)
	if a["title"] != "Post A" || a["signups"] != 3.0 || a["paid"] != 1.0 || a["opens_pct"] != 60.0 {
		t.Errorf("a %v", a)
	}
	if gone["title"] != "/gone" || gone["opens_pct"] != nil {
		t.Errorf("not found keeps the path: %v", gone)
	}
	if b["title"] != "Post B" || b["opens_pct"] != nil { // never emailed
		t.Errorf("b %v", b)
	}
	if ids := f.args["opens"][0]; ids != `["e1","e2"]` {
		t.Errorf("ids %v", ids)
	}
	issues := got["issues"].([]any)
	if len(issues) != 2 || issues[0].(map[string]any)["clicked"] != 2.0 || issues[0].(map[string]any)["title"] != "Issue 2" {
		t.Errorf("issues %v", issues)
	}
	if n := len(h.callsOf(sdk.FnEntitiesGet)); n != 3 {
		t.Errorf("%d entities.get calls", n)
	}
	for _, u := range []*sdk.HTTPUser{asEditor, nil} {
		if code, _ := insightsGet(t, "/admin/insights?view=posts", u); code != 403 {
			t.Errorf("%v: %d", u, code)
		}
	}
}

func TestInsightsPostsCapsEntityCalls(t *testing.T) {
	h, _ := site(t)
	f := h.useInsights()
	var rows []string
	for i := 0; i < 25; i++ {
		rows = append(rows, fmt.Sprintf(`{"path":"/p%d","signups":1,"paid":0}`, i))
	}
	f.paths = "[" + strings.Join(rows, ",") + "]"
	_, got := insightsGet(t, "/admin/insights?view=posts", asOwner)
	if n := len(got["posts"].([]any)); n != topPostsMax {
		t.Errorf("%d posts", n)
	}
	if n := len(h.callsOf(sdk.FnEntitiesGet)); n != topPostsMax {
		t.Errorf("%d entities.get calls", n)
	}
}

func TestInsightsSources(t *testing.T) {
	type src struct {
		Key string
		N   float64
		Pct float64
	}
	run := func(cell string) (map[string]any, []src) {
		h, _ := site(t)
		f := h.useInsights()
		f.sources = cell
		code, got := insightsGet(t, "/admin/insights?view=sources", asOwner)
		if code != 200 {
			t.Fatalf("%d %v", code, got)
		}
		var out []src
		for _, r := range got["sources"].([]any) {
			m := r.(map[string]any)
			s := src{Key: m["key"].(string), N: m["n"].(float64)}
			s.Pct, _ = m["pct"].(float64)
			out = append(out, s)
		}
		return got, out
	}
	got, rows := run(`{"labels":{"other":5,"import":2},"stored":{"on-site":5,"import":2}}`)
	if got["mode"] != "stored" || got["total"] != 7.0 || got["window_days"] != 90.0 || got["note"] != "Page traffic lives in Analytics." {
		t.Errorf("stored: %v", got)
	}
	if len(rows) != 2 || rows[0] != (src{"on-site", 5, 71.4}) || rows[1] != (src{"import", 2, 28.6}) { // 5/7, 2/7
		t.Errorf("stored rows %v", rows)
	}
	got, rows = run(`{"labels":{"search":3,"other":4,"added":1,"https://x":1},"stored":{"on-site":8,"added":1}}`)
	if got["mode"] != "labels" || got["total"] != 9.0 {
		t.Errorf("labels: %v", got)
	}
	want := []src{{"search", 3, 33.3}, {"added", 1, 11.1}, {"other", 5, 55.6}} // 3/9, 1/9, 5/9
	if fmt.Sprint(rows) != fmt.Sprint(want) {
		t.Errorf("label rows %v, want %v", rows, want)
	}
	got, rows = run(`{"labels":{},"stored":{}}`)
	if got["total"] != 0.0 || len(rows) != 0 || got["sources"] == nil {
		t.Errorf("empty: %v", got)
	}
	if _, has := got["pct"]; has {
		t.Errorf("empty: %v", got)
	}
}

func TestInsightsDatabaseError(t *testing.T) {
	h, _ := site(t)
	h.useInsights()
	h.hostErr[sdk.FnDBQuery] = &sdk.HostError{Code: sdk.ErrInternal, Message: "row ada@example.com"}
	for _, p := range []string{"/admin/insights", "/admin/insights?view=posts", "/admin/insights?view=sources"} {
		if code, _ := insightsGet(t, p, asOwner); code != 503 {
			t.Errorf("%s: %d", p, code)
		}
	}
	assertNoSecrets(t, h.logs)
}

func TestInsightsPure(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse(snapshotDayLayout, s); return d }
	rows := func(spec ...[3]int64) []snapRow { // day-of-january-2027 offset from 1 Dec 2026, paid, churned
		var out []snapRow
		for _, s := range spec {
			out = append(out, snapRow{Day: day("2026-12-01").AddDate(0, 0, int(s[0])).Format(snapshotDayLayout), Paid: s[1], Churned: s[2]})
		}
		return out
	}
	today := day("2026-12-31").Add(15 * time.Hour)

	// percent1 rounds to one decimal, nil without a base.
	if p := percent1(1, 3); p == nil || *p != 33.3 {
		t.Errorf("1/3 = %v", p)
	}
	if p := percent1(2, 3); p == nil || *p != 66.7 {
		t.Errorf("2/3 = %v", p)
	}
	if p := percent1(1, 8); p == nil || *p != 12.5 {
		t.Errorf("1/8 = %v", p)
	}
	if percent1(5, 0) != nil {
		t.Error("x/0 is nil")
	}

	// The base is the newest snapshot at least 30 days old: 1 Dec is exactly 30
	// days before 31 Dec.
	s := rows([3]int64{0, 50, 9}, [3]int64{10, 60, 1}, [3]int64{20, 70, 2}, [3]int64{30, 80, 4})
	if d, ok := deltaFrom(s, today, 30, 80); !ok || d != 30 {
		t.Errorf("delta %d %v", d, ok)
	}
	// Churn counts the days after the base only: 1+2+4 of the 50 paid.
	if p, note := churnPct(s, today); p == nil || *p != 14 || note != "" {
		t.Errorf("churn %v %q", p, note)
	}
	if p, note := churnPct(rows([3]int64{10, 60, 1}), today); p != nil || note == "" {
		t.Errorf("young history: %v %q", p, note)
	}
	if p, note := churnPct(rows([3]int64{0, 0, 0}, [3]int64{5, 3, 1}), today); p != nil || note == "" {
		t.Errorf("no paying base: %v %q", p, note)
	}
	if _, ok := deltaFrom(nil, today, 30, 3); ok {
		t.Error("delta without history")
	}

	// ISO weeks across a year end: 31 Dec 2026 and 1 Jan 2027 are week 53 of 2026.
	w := weekly([]snapRow{
		{Day: "2026-12-30", Members: 1, Paid: 1}, {Day: "2026-12-31", Members: 2, Paid: 1},
		{Day: "2027-01-01", Members: 3, Paid: 2}, {Day: "2027-01-04", Members: 4, Paid: 2}, {Day: "2027-01-05", Members: 5, Paid: 3},
	}, day("2027-01-05"), 12)
	wantW := []weekRow{{"2026-W53", 3, 2}, {"2027-W01", 5, 3}}
	if fmt.Sprint(w) != fmt.Sprint(wantW) {
		t.Errorf("weeks %v, want %v", w, wantW)
	}
	// Older than 12 weeks drops out.
	if w := weekly([]snapRow{{Day: "2026-09-01", Members: 1}, {Day: "2026-12-30", Members: 2}}, day("2027-01-05"), 12); len(w) != 1 {
		t.Errorf("old week kept: %v", w)
	}
}

func TestInsightsSQLWords(t *testing.T) {
	for _, q := range []string{sqlInsightsNow, sqlSnapshotsWindow, sqlTopPaths, sqlOpensByEntity, sqlIssues, sqlSources, sqlMRR, sqlSnapshotUpsert, sqlFinaliseYesterday} {
		assertGuardWords(t, q)
	}
}
