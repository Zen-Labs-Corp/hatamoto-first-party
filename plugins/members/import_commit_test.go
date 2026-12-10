package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

var commitClock = time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC)

const commitRunID = "0123456789abcdef0123456789abcdef"

func commitHash(email string) string { return suppressHash([]byte("test-key"), email) }

func commitCall(t *testing.T, run string) (int, map[string]any) {
	t.Helper()
	res := serveCommit(sdk.HTTPRequest{Method: "POST", Pattern: "/admin/import/commit", Body: `{"run":"` + run + `"}`,
		Headers: map[string]string{"content-type": "application/json"}})
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Body), &out); err != nil {
		t.Fatalf("body %q: %v", res.Body, err)
	}
	return res.Status, out
}

// commitStub answers every commit statement on a fake host and records the
// order they ran in.
func commitStub(t *testing.T, state string, windows int) (*fakeHost, *[]string) {
	t.Helper()
	h := newFakeHost(t)
	useClock(t, commitClock)
	var ran []string
	left := windows
	h.db[sqlCommitRun] = func([]any) (string, int64, error) {
		return `[{"state":"` + state + `","chunk":-1,"line":-1,"counts":{}}]`, 0, nil
	}
	h.db[sqlCommitWindow] = func([]any) (string, int64, error) {
		if left == 0 {
			return `[]`, 0, nil
		}
		left--
		return `[{"chunk":0,"line":5}]`, 0, nil
	}
	h.db[sqlCommitStale] = func([]any) (string, int64, error) { return `{"n":0}`, 0, nil }
	for _, st := range commitSteps {
		h.db[st.sql] = func([]any) (string, int64, error) { ran = append(ran, st.name); return "", 1, nil }
	}
	h.db[sqlCommitCursor] = func([]any) (string, int64, error) { ran = append(ran, "cursor"); return "", 1, nil }
	h.db[sqlCommitResult] = func([]any) (string, int64, error) { ran = append(ran, "result"); return "", 1, nil }
	h.db[sqlCommitDelete] = func([]any) (string, int64, error) { ran = append(ran, "delete"); return "", 0, nil }
	h.db[sqlCommitDone] = func([]any) (string, int64, error) { ran = append(ran, "done"); return "", 1, nil }
	return h, &ran
}

func TestCommitBeforeDryRun(t *testing.T) {
	for _, state := range []string{"staging", "checking"} {
		h, ran := commitStub(t, state, 1)
		if code, _ := commitCall(t, commitRunID); code != http.StatusConflict || len(*ran) != 0 {
			t.Fatalf("%s: %d, ran %v", state, code, *ran)
		}
		_ = h
	}
	if code, _ := commitCall(t, "x"); code != http.StatusBadRequest {
		t.Fatalf("bad run: %d", code)
	}
}

// TestCommitImportNoWelcome: an import writes no welcome row, and the welcome
// rule still leaves imported members out.
func TestCommitImportNoWelcome(t *testing.T) {
	h, ran := commitStub(t, "checked", 2)
	code, out := commitCall(t, commitRunID)
	if code != 200 || out["done"] != true {
		t.Fatalf("%d %v", code, out)
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "welcomes") {
			t.Errorf("statement touches welcomes: %.80q", c.sql)
		}
		for _, a := range c.args {
			if s, ok := a.(string); ok && strings.Contains(s, "@") {
				t.Errorf("an address is sent to the database: %q", s)
			}
		}
	}
	if !strings.Contains(sqlWelcomeCandidates, `m.added_by = 'form'`) {
		t.Fatal("the welcome rule no longer limits itself to members from the form")
	}
	if !strings.Contains(sqlCommitMembers, `'import'`) || strings.Contains(sqlCommitMembers, `'form'`) {
		t.Fatal("imported members must carry added_by 'import'")
	}
	_ = ran
}

// TestCommitCursorLast: every batch runs its statements, then moves the
// cursor; when the cursor fails nothing follows it.
func TestCommitCursorLast(t *testing.T) {
	_, ran := commitStub(t, "checked", 2)
	if code, out := commitCall(t, commitRunID); code != 200 || out["done"] != true {
		t.Fatalf("%d %v", code, out)
	}
	var want []string
	for i := 0; i < 2; i++ {
		for _, st := range commitSteps {
			want = append(want, st.name)
		}
		want = append(want, "cursor")
	}
	want = append(want, "result", "delete", "done")
	if strings.Join(*ran, ",") != strings.Join(want, ",") {
		t.Fatalf("order\n got %v\nwant %v", *ran, want)
	}

	h, ran := commitStub(t, "checked", 2)
	h.db[sqlCommitCursor] = func([]any) (string, int64, error) { return "", 0, fmt.Errorf("boom") }
	if code, _ := commitCall(t, commitRunID); code != http.StatusServiceUnavailable {
		t.Fatalf("failing cursor: %d", code)
	}
	if n := len(*ran); n != len(commitSteps) || (*ran)[n-1] != "suppressions" {
		t.Fatalf("ran %v", *ran)
	}
	assertNoSecrets(t, h.logs)
}

// New members that are not suppressed join the default lists, in their own step.
func TestCommitDefaultListsStep(t *testing.T) {
	for _, want := range []string{"default_on", "r.is_new", "r.suppress = ''", "$6::timestamptz"} {
		if !strings.Contains(sqlCommitDefaultLists, want) {
			t.Errorf("default lists step lacks %q", want)
		}
	}
	found := false
	for _, st := range commitSteps {
		if st.sql == sqlCommitDefaultLists {
			found = st.stamp
		}
	}
	if !found {
		t.Error("default lists step missing or without the time argument")
	}
}

func TestCommitStatementsGuarded(t *testing.T) {
	for _, st := range commitSteps {
		assertGuardWords(t, st.sql)
	}
	for _, s := range []string{sqlCommitRun, sqlCommitWindow, sqlCommitCursor, sqlCommitStale, sqlCommitResult, sqlCommitDelete, sqlCommitDone} {
		assertGuardWords(t, s)
	}
}

// ---- real Postgres: what the statements do ----

type commitRow struct {
	line                   int
	email, kind, suppress  string
	outcome                string
	labels                 string // json
	compUntil, tier        string
	sub, customer, pstatus string
}

func seedRun(t *testing.T, e *pgEnv, run, file string, rows []commitRow) {
	t.Helper()
	seed(t, e, `INSERT INTO import_runs (id, file_name, preset, header_hash, chunks, state, created_at, updated_at) VALUES ($1, $2, 'generic', $3, 1, 'checked', now(), now())`,
		run, file, strings.Repeat("a", 64))
	for _, r := range rows {
		labels := r.labels
		if labels == "" {
			labels = "[]"
		}
		var until, tier, sub, cust, st any
		if r.compUntil != "" {
			until = r.compUntil
		}
		if r.tier != "" {
			tier = r.tier
		}
		if r.sub != "" {
			sub, cust, st = r.sub, r.customer, r.pstatus
		}
		seed(t, e, `INSERT INTO import_rows (run_id, chunk, line, addr_hash, email, name, kind, suppress, comp_until, labels, outcome, tier_slug, sub_id, customer_id, plan_status, `+
			`plan_interval, period_end, checked_at, created_at) VALUES ($1, 0, $2, $3, $4, 'N', $5, $6, $7::timestamptz, $8::jsonb, $9, $10, $11, $12, $13, `+
			`CASE WHEN $11::text IS NULL THEN NULL ELSE 'month' END, CASE WHEN $11::text IS NULL THEN NULL ELSE '2027-03-01'::timestamptz END, `+
			`CASE WHEN $11::text IS NULL THEN NULL ELSE '2027-02-01T10:00:00Z'::timestamptz END, now())`,
			run, r.line, commitHash(r.email), r.email, r.kind, r.suppress, until, labels, r.outcome, tier, sub, cust, st)
	}
}

func runCommit(t *testing.T, run string) map[string]any {
	t.Helper()
	for i := 0; i < 5; i++ {
		code, out := commitCall(t, run)
		if code != 200 {
			t.Fatalf("commit: %d %v", code, out)
		}
		if out["done"] == true {
			return out
		}
	}
	t.Fatal("commit did not finish")
	return nil
}

func commitTotals(t *testing.T, e *pgEnv) string {
	t.Helper()
	var parts []string
	for _, q := range []string{"members", "consents", "events", "suppressions", "member_segments", "segments", "welcomes"} {
		parts = append(parts, fmt.Sprintf("%s=%d", q, count(t, e, "SELECT count(*) FROM "+q)))
	}
	return strings.Join(parts, " ")
}

func commitFixture() []commitRow {
	return []commitRow{
		{line: 1, email: "free@example.com", kind: "free", outcome: "free", labels: `[{"slug":"news","name":"News"}]`},
		{line: 2, email: "unsub@example.com", kind: "free", suppress: "unsubscribe", outcome: "unsubscribed"},
		{line: 3, email: "bounce@example.com", kind: "free", suppress: "bounce", outcome: "unsubscribed"},
		{line: 4, email: "paid@example.com", kind: "paid", outcome: "paid_found", tier: "supporter", sub: "sub_imp1", customer: "cus_imp1", pstatus: "active"},
		{line: 5, email: "comp@example.com", kind: "comp", outcome: "comp", compUntil: "2027-12-31T00:00:00Z", tier: "press"},
		{line: 6, email: "old@example.com", kind: "free", outcome: "existing", labels: `[{"slug":"vip","name":"VIP"}]`},
		{line: 7, email: "free@example.com", kind: "free", outcome: "duplicate", labels: `[{"slug":"vip","name":"VIP"}]`, suppress: "unsubscribe"},
		{line: 8, email: "gone@example.com", kind: "paid", outcome: "paid_missing"},
		{line: 9, email: "bad", kind: "free", outcome: "invalid"},
	}
}

func TestCommitImport(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	seed(t, e, `INSERT INTO members (email, status, added_by, source) VALUES ('old@example.com', 'active', 'form', '/signup')`)
	seedRun(t, e, commitRunID, "members.csv", commitFixture())
	out := runCommit(t, commitRunID)
	res, _ := out["counts"].(map[string]any)
	if res["imported"] != float64(7-1) || res["merged"] != float64(2) || res["suppressed"] != float64(3) || res["invalid"] != float64(1) {
		t.Fatalf("counts %v", out["counts"])
	}

	// free@ came twice and its copy asked to unsubscribe: the strongest reason wins
	rows := count(t, e, `SELECT count(*) FROM members WHERE added_by = 'import' AND source = '' AND confirmed_at IS NOT NULL`)
	if rows != 6 {
		t.Fatalf("%d imported members", rows)
	}
	for email, want := range map[string]string{"free@example.com": "unsubscribed", "unsub@example.com": "unsubscribed", "bounce@example.com": "unsubscribed",
		"paid@example.com": "active", "comp@example.com": "active", "gone@example.com": "active", "old@example.com": "active"} {
		if count(t, e, `SELECT count(*) FROM members WHERE email = $1 AND status = $2`, email, want) != 1 {
			t.Errorf("%s is not %s", email, want)
		}
	}
	// plan columns, from the Stripe read
	if n := count(t, e, `SELECT count(*) FROM members WHERE email = 'paid@example.com' AND tier_slug = 'supporter' AND plan_status = 'active' AND plan_interval = 'month' `+
		`AND stripe_customer_id = 'cus_imp1' AND stripe_subscription_id = 'sub_imp1' AND plan_event_at = '2027-02-01T10:00:00Z' AND current_period_end = '2027-03-01'`); n != 1 {
		t.Error("plan columns not written")
	}
	if n := count(t, e, `SELECT count(*) FROM members WHERE plan_status IS NOT NULL`); n != 1 {
		t.Errorf("%d members with a plan, want 1 (a paid row not found is imported free)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM members WHERE email = 'comp@example.com' AND comp_until = '2027-12-31T00:00:00Z'::timestamptz AND comp_tier = 'press'`); n != 1 {
		t.Error("comp not written")
	}
	// one consent and one signup event per new member, none for the existing one
	if n := count(t, e, `SELECT count(*) FROM consents WHERE how = 'import' AND kind = 'signup' AND text_version = 'import' AND page = 'members.csv'`); n != 6 {
		t.Errorf("%d consents", n)
	}
	if n := count(t, e, `SELECT count(*) FROM consents c JOIN members m ON m.id = c.member_id WHERE m.email = 'old@example.com'`); n != 0 {
		t.Error("an existing member got a consent")
	}
	if n := count(t, e, `SELECT count(*) FROM consents c JOIN members m ON m.id = c.member_id WHERE c.confirmed AND m.status = 'unsubscribed'`); n != 0 {
		t.Error("a suppressed address has a confirmed consent")
	}
	if n := count(t, e, `SELECT count(*) FROM consents WHERE NOT confirmed AND confirmed_at IS NULL`); n != 3 {
		t.Errorf("%d unconfirmed consents, want 3", n)
	}
	if n := count(t, e, `SELECT count(*) FROM events WHERE kind = 'signup' AND ref = 'import'`); n != 6 {
		t.Errorf("%d signup events", n)
	}
	// suppressions by the staged hash, never the address
	for email, reason := range map[string]string{"free@example.com": "unsubscribe", "unsub@example.com": "unsubscribe", "bounce@example.com": "bounce"} {
		if n := count(t, e, `SELECT count(*) FROM suppressions WHERE hash = $1 AND reason = $2`, commitHash(email), reason); n != 1 {
			t.Errorf("suppression of %s: %d", email, n)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM suppressions`); n != 3 {
		t.Errorf("%d suppressions", n)
	}
	// labels: the union of a row and its copy, and an existing member gets labels only
	if n := count(t, e, `SELECT count(*) FROM member_segments ms JOIN members m ON m.id = ms.member_id JOIN segments s ON s.id = ms.segment_id `+
		`WHERE m.email = 'free@example.com' AND s.slug IN ('news', 'vip')`); n != 2 {
		t.Errorf("free@ has %d of its labels", n)
	}
	if n := count(t, e, `SELECT count(*) FROM member_segments ms JOIN members m ON m.id = ms.member_id JOIN segments s ON s.id = ms.segment_id `+
		`WHERE m.email = 'old@example.com' AND s.slug = 'vip' AND s.kind = 'label'`); n != 1 {
		t.Error("the existing member got no label")
	}
	if n := count(t, e, `SELECT count(*) FROM members WHERE email = 'old@example.com' AND source = '/signup' AND added_by = 'form'`); n != 1 {
		t.Error("the existing member changed")
	}
	// the run ended and its rows are gone
	if n := count(t, e, `SELECT count(*) FROM import_rows`); n != 0 {
		t.Errorf("%d staged rows left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM import_runs WHERE state = 'done'`); n != 1 {
		t.Error("run not done")
	}
	if n := count(t, e, `SELECT count(*) FROM welcomes`); n != 0 {
		t.Error("welcome rows written")
	}
}

func TestCommitImportRerun(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	seedRun(t, e, commitRunID, "members.csv", commitFixture()[:6])
	seed(t, e, `INSERT INTO members (email, status, added_by) VALUES ('old@example.com', 'active', 'form')`)
	runCommit(t, commitRunID)
	before := commitTotals(t, e)

	// the same file again: the dry run finds every address a member now
	second := commitFixture()[:6]
	for i := range second {
		second[i].outcome, second[i].sub = "existing", ""
	}
	seedRun(t, e, "fedcba9876543210fedcba9876543210", "members.csv", second)
	runCommit(t, "fedcba9876543210fedcba9876543210")
	if after := commitTotals(t, e); after != before {
		t.Fatalf("a second run changed the books\nbefore %s\n after %s", before, after)
	}
}

// TestCommitBatchRepeat: a batch whose cursor did not move runs again and
// changes nothing; so does a retry after the cursor update failed once.
func TestCommitBatchRepeat(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	seed(t, e, `INSERT INTO members (email, status, added_by) VALUES ('old@example.com', 'active', 'form')`)
	seedRun(t, e, commitRunID, "members.csv", commitFixture())

	inner := callHost
	failed := false
	callHost = func(fn string, args, out any) error {
		if m, ok := args.(map[string]any); ok && m["sql"] == sqlCommitCursor && !failed {
			failed = true
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom"}
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })

	if code, _ := commitCall(t, commitRunID); code != http.StatusServiceUnavailable {
		t.Fatalf("failing cursor: %d", code)
	}
	mid := commitTotals(t, e)
	if n := count(t, e, `SELECT count(*) FROM import_runs WHERE state = 'checked' AND commit_chunk = -1`); n != 1 {
		t.Fatal("the cursor moved although its update failed")
	}
	runCommit(t, commitRunID)
	if after := commitTotals(t, e); after != mid {
		t.Fatalf("the retry added rows\n first %s\n after %s", mid, after)
	}
	// the whole batch once more, as if the cursor had never moved
	for i := range commitSteps {
		if err := runCommitStep(i, commitRunID, commitPos{-1, -1}, commitPos{0, 9}, timeArg(commitClock)); err != nil {
			t.Fatal(err)
		}
	}
	if after := commitTotals(t, e); after != mid {
		t.Fatalf("a repeated batch changed the books\n first %s\n after %s", mid, after)
	}
}

func TestCommitSuppressionKeepsStronger(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	old := "2020-01-01T00:00:00Z"
	for email, reason := range map[string]string{"complaint@example.com": "complaint", "bounce@example.com": "bounce", "unsub@example.com": "unsubscribe", "unsub2@example.com": "unsubscribe"} {
		seed(t, e, `INSERT INTO suppressions (hash, reason, created_at) VALUES ($1, $2, $3::timestamptz)`, commitHash(email), reason, old)
	}
	seedRun(t, e, commitRunID, "members.csv", []commitRow{
		{line: 1, email: "complaint@example.com", kind: "free", suppress: "unsubscribe", outcome: "unsubscribed"},
		{line: 2, email: "bounce@example.com", kind: "free", suppress: "unsubscribe", outcome: "unsubscribed"},
		{line: 3, email: "unsub@example.com", kind: "free", suppress: "bounce", outcome: "unsubscribed"},
		{line: 4, email: "unsub2@example.com", kind: "free", suppress: "unsubscribe", outcome: "unsubscribed"},
	})
	runCommit(t, commitRunID)
	for email, reason := range map[string]string{"complaint@example.com": "complaint", "bounce@example.com": "bounce", "unsub@example.com": "bounce", "unsub2@example.com": "unsubscribe"} {
		if n := count(t, e, `SELECT count(*) FROM suppressions WHERE hash = $1 AND reason = $2 AND created_at = $3::timestamptz`, commitHash(email), reason, old); n != 1 {
			t.Errorf("%s: want %s kept at its old time", email, reason)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM suppressions`); n != 4 {
		t.Errorf("%d suppressions", n)
	}
}

// A paid row of an address that was a member without a plan gives it the plan; a member
// that got a plan first (a webhook) keeps it; labels are added either way.
func TestCommitExistingPlanPG(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	seed(t, e, `INSERT INTO members (email, status, added_by, source) VALUES ('bare@example.com', 'active', 'form', '/signup')`)
	seed(t, e, `INSERT INTO members (email, status, added_by, source, tier_slug, plan_status, stripe_subscription_id, stripe_customer_id) `+
		`VALUES ('first@example.com', 'active', 'form', '/signup', 'press', 'active', 'sub_hook', 'cus_hook')`)
	seedRun(t, e, commitRunID, "members.csv", []commitRow{
		{line: 1, email: "bare@example.com", kind: "paid", outcome: "existing_paid_found", tier: "supporter", sub: "sub_a", customer: "cus_a", pstatus: "active",
			labels: `[{"slug":"vip","name":"VIP"}]`},
		{line: 2, email: "first@example.com", kind: "paid", outcome: "existing_paid_found", tier: "supporter", sub: "sub_b", customer: "cus_b", pstatus: "active"},
	})
	out := runCommit(t, commitRunID)
	res, _ := out["counts"].(map[string]any)
	if res["imported"] != float64(0) || res["plans_added"] != float64(1) {
		t.Fatalf("counts %v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM members WHERE email = 'bare@example.com' AND plan_status = 'active' AND tier_slug = 'supporter' `+
		`AND stripe_subscription_id = 'sub_a' AND stripe_customer_id = 'cus_a' AND plan_interval = 'month' AND added_by = 'form'`); n != 1 {
		t.Error("the member without a plan did not get it")
	}
	if n := count(t, e, `SELECT count(*) FROM members WHERE email = 'first@example.com' AND stripe_subscription_id = 'sub_hook' AND tier_slug = 'press'`); n != 1 {
		t.Error("a plan that was there first was overwritten")
	}
	if n := count(t, e, `SELECT count(*) FROM member_segments ms JOIN members m ON m.id = ms.member_id WHERE m.email = 'bare@example.com'`); n != 1 {
		t.Error("label not added")
	}
	if n := count(t, e, `SELECT count(*) FROM consents`); n != 0 {
		t.Errorf("%d consents: an existing member is not a new signup", n)
	}
}

// A plan read from Stripe more than a day before the commit is refused: an event of the
// meantime was ignored, so the plan may no longer be true. Nothing is written.
func TestCommitStalePlan(t *testing.T) {
	h, ran := commitStub(t, "checked", 2)
	h.db[sqlCommitStale] = func(a []any) (string, int64, error) {
		if a[1] != timeArg(commitClock.Add(-24*time.Hour)) {
			t.Errorf("bound %v", a[1])
		}
		return `{"n":3}`, 0, nil
	}
	code, out := commitCall(t, commitRunID)
	if code != http.StatusConflict || !strings.Contains(fmt.Sprint(out["error"]), "check the file again") || len(*ran) != 0 {
		t.Fatalf("%d %v ran %v", code, out, *ran)
	}
	// a resumed commit checks the rows after its cursor
	h, ran = commitStub(t, "importing", 1)
	h.db[sqlCommitStale] = func(a []any) (string, int64, error) {
		if len(a) != 4 || fmt.Sprint(a[2]) != "-1" {
			t.Errorf("cursor args %v", a[2:])
		}
		return `{"n":3}`, 0, nil
	}
	if code, _ := commitCall(t, commitRunID); code != http.StatusConflict {
		t.Fatalf("%d", code)
	}
}

func TestCommitStalePlanPG(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	rows := []commitRow{{line: 1, email: "paid@example.com", kind: "paid", outcome: "paid_found", tier: "supporter", sub: "sub_imp1", customer: "cus_imp1", pstatus: "active"}}
	seedRun(t, e, commitRunID, "members.csv", rows)
	seed(t, e, `UPDATE import_rows SET checked_at = '2027-01-31T11:59:00Z'`) // 24 h and 1 min before the commit
	if code, out := commitCall(t, commitRunID); code != http.StatusConflict {
		t.Fatalf("%d %v", code, out)
	}
	if n := count(t, e, `SELECT count(*) FROM members`); n != 0 {
		t.Fatalf("%d members written", n)
	}
	seed(t, e, `UPDATE import_rows SET checked_at = '2027-01-31T12:01:00Z'`)
	runCommit(t, commitRunID)
	if n := count(t, e, `SELECT count(*) FROM members WHERE plan_status = 'active'`); n != 1 {
		t.Fatal("a fresh plan was not written")
	}
}

// A resumed commit refuses a stale read only in the rows it has not written yet.
func TestCommitResumeStalePlanPG(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	seedRun(t, e, commitRunID, "members.csv", []commitRow{
		{line: 1, email: "done@example.com", kind: "paid", outcome: "paid_found", tier: "supporter", sub: "sub_1", customer: "cus_1", pstatus: "active"},
		{line: 2, email: "left@example.com", kind: "paid", outcome: "paid_found", tier: "supporter", sub: "sub_2", customer: "cus_2", pstatus: "active"},
	})
	seed(t, e, `UPDATE import_runs SET state = 'importing', commit_chunk = 0, commit_line = 1`)
	seed(t, e, `UPDATE import_rows SET checked_at = '2027-01-30T00:00:00Z' WHERE line = 1`) // written before: not checked again
	seed(t, e, `UPDATE import_rows SET checked_at = '2027-01-31T11:59:00Z' WHERE line = 2`)
	if code, out := commitCall(t, commitRunID); code != http.StatusConflict {
		t.Fatalf("%d %v", code, out)
	}
	seed(t, e, `UPDATE import_rows SET checked_at = '2027-01-31T12:01:00Z' WHERE line = 2`)
	runCommit(t, commitRunID)
	if n := count(t, e, `SELECT count(*) FROM members WHERE email = 'left@example.com' AND plan_status = 'active'`); n != 1 {
		t.Fatal("the fresh row was not written")
	}
}

// An existing member is not given a plan that had ended: it would only be stamped with the read time.
func TestCommitExistingEndedPlanPG(t *testing.T) {
	e := openPG(t)
	useClock(t, commitClock)
	seed(t, e, `INSERT INTO members (email, status, added_by, source) VALUES ('bare@example.com', 'active', 'form', '/signup')`)
	seedRun(t, e, commitRunID, "members.csv", []commitRow{
		{line: 1, email: "bare@example.com", kind: "paid", outcome: "existing_paid_found", tier: "supporter", sub: "sub_a", customer: "cus_a", pstatus: "canceled"},
	})
	runCommit(t, commitRunID)
	if n := count(t, e, `SELECT count(*) FROM members WHERE plan_status IS NOT NULL`); n != 0 {
		t.Fatal("an ended plan was written to an existing member")
	}
}
