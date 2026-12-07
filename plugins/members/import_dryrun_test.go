package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// dryRow is a staged row with the columns the dry run fills.
type dryRow struct {
	stagedRecord
	Chunk                                                     int
	Outcome, Reason, TierSlug, PriceID, SubID, CustomerID, St string
	Interval                                                  string
	Cancel                                                    bool
	PeriodEnd, CheckedAt                                      any
}

// dryModel is the in-memory database behind the dry-run statements: the staged
// rows of stageModel plus members, suppressions and tiers.
type dryModel struct {
	*stageModel
	h         *fakeHost
	tiers     *tierModel
	rows      map[string]*dryRow
	members   map[string][2]string // email -> {stripe customer, stripe subscription}
	suppress  map[string]string    // hash -> reason
	failStore bool
}

func (m *dryModel) sync() []*dryRow {
	var out []*dryRow
	for k, r := range m.stageModel.rows {
		if _, ok := m.rows[k]; !ok {
			var run string
			var chunk, line int
			parts := strings.Split(k, "/")
			run = parts[0]
			fmt.Sscan(parts[1], &chunk)
			fmt.Sscan(parts[2], &line)
			_ = run
			d := &dryRow{stagedRecord: r, Chunk: chunk, Reason: r.Reason}
			if !r.Valid {
				d.Outcome = "invalid"
			}
			m.rows[k] = d
		}
	}
	for _, r := range m.rows {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Chunk != out[j].Chunk {
			return out[i].Chunk < out[j].Chunk
		}
		return out[i].Line < out[j].Line
	})
	return out
}

func (m *dryModel) find(chunk, line int) *dryRow {
	for _, r := range m.sync() {
		if r.Chunk == chunk && r.Line == line {
			return r
		}
	}
	return nil
}

func (m *dryModel) findLine(line int) *dryRow {
	for _, r := range m.sync() {
		if r.Line == line {
			return r
		}
	}
	return nil
}

func (m *dryModel) outcomes() map[int]string {
	out := map[int]string{}
	for _, r := range m.sync() {
		out[r.Line] = r.Outcome
	}
	return out
}

func (h *fakeHost) useDry() *dryModel {
	m := &dryModel{stageModel: h.useStage(), h: h, tiers: h.useTiers(), rows: map[string]*dryRow{},
		members: map[string][2]string{}, suppress: map[string]string{}}
	each := func(f func(r *dryRow) bool) int64 {
		var n int64
		for _, r := range m.sync() {
			if f(r) {
				n++
			}
		}
		return n
	}
	h.db[sqlDryRun] = func(a []any) (string, int64, error) {
		run := m.runs[a[0].(string)]
		if run == nil {
			return `[]`, 0, nil
		}
		chunks := map[int]bool{}
		for _, r := range m.sync() {
			chunks[r.Chunk] = true
		}
		counts := json.RawMessage(`{}`)
		if run.Counts != nil {
			counts = run.Counts
		}
		return mustJSON([]any{map[string]any{"state": run.State, "chunks": run.Chunks, "have": len(chunks), "counts": counts}}), 0, nil
	}
	h.db[sqlMarkDuplicates] = func([]any) (string, int64, error) {
		rank := func(r *dryRow) int {
			switch r.Kind {
			case "paid":
				return 0
			case "comp":
				return 1
			}
			return 2
		}
		best := map[string]*dryRow{}
		for _, r := range m.sync() { // in file order
			if r.Outcome != "invalid" && (best[r.AddrHash] == nil || rank(r) < rank(best[r.AddrHash])) {
				best[r.AddrHash] = r
			}
		}
		return "", each(func(r *dryRow) bool {
			if r.Outcome == "invalid" || best[r.AddrHash] == r {
				return false
			}
			r.Outcome = "duplicate"
			return true
		}), nil
	}
	h.db[sqlMarkExisting] = func([]any) (string, int64, error) {
		return "", each(func(r *dryRow) bool {
			if held, ok := m.members[r.Email]; ok && r.Outcome == "" {
				r.Outcome = "existing"
				if r.Kind == "paid" && held[1] == "" {
					r.Outcome = "existing_paid"
				}
				return true
			}
			return false
		}), nil
	}
	h.db[sqlMarkSuppressed] = func([]any) (string, int64, error) {
		return "", each(func(r *dryRow) bool {
			reason, ok := m.suppress[r.AddrHash]
			if !ok || r.Outcome != "" {
				return false
			}
			if r.Suppress == "" {
				r.Reason = "already on the suppression list"
				r.Suppress = "unsubscribe"
				if reason == "bounce" {
					r.Suppress = "bounce"
				}
			}
			return true
		}), nil
	}
	h.db[sqlCompTier] = func(a []any) (string, int64, error) {
		def, _ := a[1].(string)
		return "", each(func(r *dryRow) bool {
			if r.Outcome != "" || r.Kind != "comp" {
				return false
			}
			r.TierSlug = ""
			for _, t := range m.tiers.rows {
				if t.Archived {
					continue
				}
				if r.TierHint != "" && (strings.EqualFold(t.Slug, r.TierHint) || strings.EqualFold(t.Name, r.TierHint)) {
					r.TierSlug = t.Slug
					break
				}
			}
			if r.TierSlug == "" {
				for _, t := range m.tiers.rows {
					if !t.Archived && t.Slug == def {
						r.TierSlug = t.Slug
					}
				}
			}
			return true
		}), nil
	}
	h.db[sqlCompFree] = func([]any) (string, int64, error) {
		return "", each(func(r *dryRow) bool {
			if r.Outcome == "" && r.Kind == "comp" && r.TierSlug == "" && r.CompUntil == nil {
				r.Kind, r.Reason = "free", "comp without tier or end date"
				return true
			}
			return false
		}), nil
	}
	h.db[sqlMarkSimple] = func([]any) (string, int64, error) {
		return "", each(func(r *dryRow) bool {
			if r.Outcome != "" || r.Kind == "paid" {
				return false
			}
			switch {
			case r.Kind == "comp":
				r.Outcome = "comp"
			case r.Suppress != "":
				r.Outcome = "unsubscribed"
			default:
				r.Outcome = "free"
			}
			return true
		}), nil
	}
	h.db[sqlUnchecked] = func([]any) (string, int64, error) {
		return "", each(func(r *dryRow) bool {
			if r.Outcome == "existing_paid" {
				r.Outcome, r.Reason = "existing", "Stripe not checked: plan not imported"
				return true
			}
			if r.Outcome == "" && r.Kind == "paid" {
				r.Outcome, r.Reason = "paid_unchecked", "Stripe not checked"
				return true
			}
			return false
		}), nil
	}
	h.db[sqlNextPaid] = func(a []any) (string, int64, error) {
		limit := int(a[1].(float64))
		out := []stagedRow{}
		for _, r := range m.sync() {
			if (r.Outcome == "" || r.Outcome == "existing_paid") && r.Kind == "paid" && len(out) < limit {
				out = append(out, stagedRow{Chunk: r.Chunk, Line: r.Line, Email: r.Email, StripeCustomer: r.StripeCustomer, Outcome: r.Outcome})
			}
		}
		return mustJSON(out), 0, nil
	}
	h.db[sqlPaidLeft] = func([]any) (string, int64, error) {
		n := each(func(r *dryRow) bool { return (r.Outcome == "" || r.Outcome == "existing_paid") && r.Kind == "paid" })
		return fmt.Sprintf(`{"n":%d}`, n), 0, nil
	}
	h.db[sqlSetStripe] = func(a []any) (string, int64, error) {
		if m.failStore {
			return "", 0, fmt.Errorf("boom")
		}
		r := m.find(int(a[1].(float64)), int(a[2].(float64)))
		str := func(i int) string { s, _ := a[i].(string); return s }
		r.Outcome, r.Reason, r.TierSlug, r.PriceID, r.SubID, r.CustomerID, r.St = str(3), str(4), str(5), str(6), str(7), str(8), str(9)
		r.PeriodEnd, r.Interval, r.Cancel, r.CheckedAt = a[10], str(11), a[12] == true, a[13]
		return "", 1, nil
	}
	h.db[sqlMarkLinked] = func([]any) (string, int64, error) {
		rows := m.sync()
		return "", each(func(r *dryRow) bool {
			if r.Outcome != "paid_found" && r.Outcome != "existing_paid_found" {
				return false
			}
			wasExisting := r.Outcome == "existing_paid_found"
			linked := false
			for email, held := range m.members {
				linked = linked || email != r.Email && (held[0] == r.CustomerID || held[1] == r.SubID)
			}
			for _, o := range rows {
				earlier := o.Chunk < r.Chunk || o.Chunk == r.Chunk && o.Line < r.Line
				linked = linked || (o.Outcome == "paid_found" || o.Outcome == "existing_paid_found") && earlier && (o.CustomerID == r.CustomerID || o.SubID == r.SubID)
			}
			if linked {
				r.Reason = "Stripe customer already linked to another member"
				r.Outcome = "paid_missing"
				if wasExisting {
					r.Outcome = "existing"
				}
			}
			return linked
		}), nil
	}
	h.db[sqlDryCounts] = func([]any) (string, int64, error) {
		by, tiers, checks := map[string]int{}, map[string]int{}, 0
		for _, r := range m.sync() {
			by[r.Outcome]++
			if r.Outcome == "paid_found" {
				tiers[r.TierSlug]++
			}
			if r.Reason != "" || r.Outcome == "paid_missing" || r.Outcome == "paid_unchecked" || r.Outcome == "invalid" {
				checks++
			}
		}
		return mustJSON(map[string]any{"by_outcome": by, "paid_by_tier": tiers, "checks": checks}), 0, nil
	}
	h.db[sqlRunState] = func(a []any) (string, int64, error) {
		if run := m.runs[a[0].(string)]; run != nil && run.State == a[1] {
			run.State = a[2].(string)
			return "", 1, nil
		}
		return "", 0, nil
	}
	h.db[sqlRunChecked] = func(a []any) (string, int64, error) {
		if run := m.runs[a[0].(string)]; run != nil && run.State == "checking" {
			run.State, run.Counts = "checked", json.RawMessage(a[1].(string))
			return "", 1, nil
		}
		return "", 0, nil
	}
	return m
}

// dryRig is a fake site with staged rows, tiers "supporter" and "press", and a Stripe fake.
type dryRig struct {
	h     *fakeHost
	m     *dryModel
	st    *stripeFake
	clock *time.Time
	// byEmail answers the customer search and list: address -> customer id.
	byEmail map[string]string
}

func newDryRig(t *testing.T, settingsJSON string) *dryRig {
	t.Helper()
	h := newFakeHost(t)
	m := h.useDry()
	h.settings = settingsJSON
	st := useStripe(t)
	clock := useClock(t, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	m.tiers.rows = []*tier{
		{ID: 1, Slug: "supporter", Name: "Supporter", MonthlyPriceID: "price_sup_m", AnnualPriceID: "price_sup_y"},
		{ID: 2, Slug: "press", Name: "Press"},
	}
	return &dryRig{h: h, m: m, st: st, clock: clock, byEmail: map[string]string{}}
}

const stripeOn = `{"stripe_secret_key":"` + testStripeKey + `"}`

// stripeAccount answers like a small account: customers by id with one active
// subscription on the supporter monthly price.
func (r *dryRig) stripeAccount(known ...string) {
	have := map[string]bool{}
	for _, id := range known {
		have[id] = true
	}
	owner := func(id string) string { // the address of the first staged row that names the customer
		for _, row := range r.m.sync() {
			if row.StripeCustomer == id {
				return row.Email
			}
		}
		return ""
	}
	r.st.answer = func(c fetched) ([2]string, bool) {
		u, _ := url.Parse(c.url)
		switch {
		case strings.HasPrefix(u.Path, "/v1/customers/") && u.Path != "/v1/customers/search":
			id := strings.TrimPrefix(u.Path, "/v1/customers/")
			if have[id] {
				return [2]string{"200", `{"id":"` + id + `","email":"` + owner(id) + `"}`}, true
			}
		case u.Path == "/v1/subscriptions":
			id := u.Query().Get("customer")
			return [2]string{"200", `{"data":[` + sub("sub_"+id, "active", "price_sup_m", "month", 1) + `]}`}, true
		case u.Path == "/v1/customers/search" || u.Path == "/v1/customers":
			for email, id := range r.byEmail {
				if strings.Contains(u.Query().Get("query")+u.Query().Get("email"), email) {
					return [2]string{"200", `{"data":[{"id":"` + id + `"}]}`}, true
				}
			}
			return [2]string{"200", `{"data":[]}`}, true
		}
		return [2]string{"404", `{}`}, true
	}
}

func (r *dryRig) stage(t *testing.T, file, preset string, m mapping, chunks int) {
	t.Helper()
	for _, c := range fixtureChunks(t, file, preset, m, chunks) {
		if code, out := send(t, c); code != 200 {
			t.Fatalf("stage: %d %v", code, out)
		}
	}
}

// sqlCalls are the db calls so far, in the order they were made.
func sqlCalls(h *fakeHost) []call {
	var out []call
	for _, c := range h.calls {
		if c.sql != "" {
			out = append(out, c)
		}
	}
	return out
}

func dryCall(t *testing.T) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/import/dry-run", nil, asOwner, `{"run":"`+testRun+`"}`)
}

func (r *dryRig) runToDone(t *testing.T) map[string]any {
	t.Helper()
	for i := 0; i < 10; i++ {
		code, out := dryCall(t)
		if code != 200 {
			t.Fatalf("dry run: %d %v", code, out)
		}
		if out["done"] == true {
			return out["counts"].(map[string]any)
		}
	}
	t.Fatal("dry run did not finish")
	return nil
}

func wantCounts(t *testing.T, counts map[string]any, by map[string]float64, tiers map[string]float64, checks float64) {
	t.Helper()
	got := counts["by_outcome"].(map[string]any)
	if len(got) != len(by) {
		t.Errorf("by_outcome = %v, want %v", got, by)
	}
	for k, v := range by {
		if got[k] != v {
			t.Errorf("outcome %s = %v, want %v (all: %v)", k, got[k], v, got)
		}
	}
	pt := counts["paid_by_tier"].(map[string]any)
	if len(pt) != len(tiers) {
		t.Errorf("paid_by_tier = %v, want %v", pt, tiers)
	}
	for k, v := range tiers {
		if pt[k] != v {
			t.Errorf("tier %s = %v, want %v", k, pt[k], v)
		}
	}
	if counts["checks"] != checks {
		t.Errorf("checks = %v, want %v", counts["checks"], checks)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	r := newDryRig(t, stripeOn)
	r.m.members["off1@example.com"] = [2]string{}
	r.stripeAccount("cus_ExampleOne1")
	r.stage(t, "platform_g.csv", presetG, nil, 3)
	staged := len(sqlCalls(r.h))

	counts := r.runToDone(t)
	wantCounts(t, counts, map[string]float64{"free": 5, "paid_found": 1, "comp": 1, "existing": 1, "paid_missing": 1, "invalid": 2, "duplicate": 1},
		map[string]float64{"supporter": 1}, 5)

	want := map[int]string{2: "free", 3: "paid_found", 4: "free", 5: "comp", 6: "free", 7: "existing", 8: "paid_missing", 9: "invalid",
		10: "duplicate", 11: "invalid", 12: "free", 13: "free"}
	for line, outcome := range r.m.outcomes() {
		if want[line] != outcome {
			t.Errorf("line %d: %q, want %q", line, outcome, want[line])
		}
	}
	if row := r.m.findLine(5); row == nil || row.TierSlug != "press" {
		t.Errorf("comp tier from the hint: %+v", row)
	}
	if row := r.m.findLine(6); row == nil || row.Reason != "comp without tier or end date" {
		t.Errorf("comp without tier: %+v", row)
	}
	if row := r.m.findLine(3); row == nil || row.SubID != "sub_cus_ExampleOne1" || row.Interval != "month" || row.CheckedAt != timeArg(now()) {
		t.Errorf("paid row: %+v", row)
	}

	// Only the run's own rows are written: no member, consent, suppression, label or welcome statement.
	table := regexp.MustCompile(`(?i)^(UPDATE|INSERT INTO|DELETE FROM)\s+(\w+)`)
	for _, c := range sqlCalls(r.h)[staged:] {
		if m := table.FindStringSubmatch(c.sql); m != nil && m[2] != "import_rows" && m[2] != "import_runs" {
			t.Errorf("dry run writes %s: %.100q", m[2], c.sql)
		}
		if strings.HasPrefix(strings.ToUpper(c.sql), "INSERT") || strings.HasPrefix(strings.ToUpper(c.sql), "DELETE") {
			t.Errorf("dry run runs %.60q", c.sql)
		}
	}
	for _, f := range r.st.calls {
		if f.method != "GET" {
			t.Errorf("Stripe call %s", f.method)
		}
	}

	// A finished run answers from its stored counts and changes nothing.
	n := len(sqlCalls(r.h))
	code, out := dryCall(t)
	if code != 200 || out["done"] != true {
		t.Fatalf("repeat: %d %v", code, out)
	}
	for _, c := range sqlCalls(r.h)[n:] {
		if !strings.HasPrefix(c.sql, "SELECT") {
			t.Errorf("repeat writes: %.80q", c.sql)
		}
	}
	assertNoSecrets(t, r.h.logs, testStripeKey)
}

func TestDryRunAgain(t *testing.T) {
	r := newDryRig(t, stripeOn)
	r.st.answer = nil
	var ids []string
	rows := [][]string{}
	for i := 1; i <= 4; i++ {
		id := fmt.Sprintf("cus_A%d", i)
		ids = append(ids, id)
		rows = append(rows, []string{fmt.Sprintf("p%d@example.com", i), "paid", id})
	}
	r.stripeAccount(ids...)
	inner := r.st.answer
	r.st.answer = func(c fetched) ([2]string, bool) {
		*r.clock = r.clock.Add(2 * time.Second) // every call takes 2 s: a row (two calls) takes 4 s
		return inner(c)
	}
	body := chunkBody{Run: testRun, Chunk: 0, Chunks: 1, File: "p.csv", Preset: presetGeneric, Mapping: mapping{"email": "e", "status": "s", "stripe_customer_id": "c"},
		Header: []string{"e", "s", "c"}, Rows: rows, FirstLine: 2}
	if code, out := send(t, body); code != 200 {
		t.Fatalf("%d %v", code, out)
	}

	code, out := dryCall(t)
	if code != 200 || out["again"] != true || out["left"] != float64(2) || out["done"] != nil {
		t.Fatalf("first call: %d %v", code, out)
	}
	if r.m.findLine(2).Outcome != "paid_found" || r.m.findLine(3).Outcome != "paid_found" || r.m.findLine(4).Outcome != "" {
		t.Errorf("outcomes after the first call: %v", r.m.outcomes())
	}
	calls := len(r.st.calls)
	counts := r.runToDone(t)
	wantCounts(t, counts, map[string]float64{"paid_found": 4}, map[string]float64{"supporter": 4}, 0)
	if len(r.st.calls)-calls != 4 {
		t.Errorf("the continuation made %d calls, want 4 (rows 3 and 4 only)", len(r.st.calls)-calls)
	}
}

func TestDryRunNoKey(t *testing.T) {
	cases := []struct {
		name, settings     string
		free, comp, checks float64
	}{
		{"no key", `{}`, 5, 1, 6},
		{"mode off", `{"stripe_secret_key":"` + testStripeKey + `","reconcile_mode":"off"}`, 5, 1, 6},
		{"malformed key", `{"stripe_secret_key":"nope"}`, 5, 1, 6},
		{"default tier makes the bare comp a comp", `{"import_default_tier":"supporter"}`, 4, 2, 5},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newDryRig(t, c.settings)
			r.m.members["off1@example.com"] = [2]string{}
			r.stage(t, "platform_g.csv", presetG, nil, 2)
			counts := r.runToDone(t)
			wantCounts(t, counts, map[string]float64{"free": c.free, "comp": c.comp, "paid_unchecked": 2, "existing": 1, "invalid": 2, "duplicate": 1},
				map[string]float64{}, c.checks)
			if len(r.st.calls) != 0 {
				t.Errorf("%d Stripe calls without a usable key", len(r.st.calls))
			}
			if row := r.m.findLine(3); row == nil || row.Outcome != "paid_unchecked" || row.Reason != "Stripe not checked" {
				t.Errorf("paid row: %+v", row)
			}
		})
	}
}

func TestDryRunSuppressed(t *testing.T) {
	r := newDryRig(t, stripeOn)
	r.stripeAccount()
	r.m.members["off1@example.com"] = [2]string{}
	r.m.suppress[suppressHash(testKey, "off1@example.com")] = "unsubscribe"  // an existing member: left alone
	r.m.suppress[suppressHash(testKey, "paid2@example.com")] = "bounce"      // new, free
	r.m.suppress[suppressHash(testKey, "labels1@example.com")] = "complaint" // new, free
	r.m.suppress[suppressHash(testKey, "comp1@example.com")] = "unsubscribe" // new comp: keeps its outcome
	r.stage(t, "platform_g.csv", presetG, nil, 1)
	counts := r.runToDone(t)
	wantCounts(t, counts, map[string]float64{"free": 3, "unsubscribed": 2, "comp": 1, "paid_missing": 2, "existing": 1, "invalid": 2, "duplicate": 1},
		map[string]float64{}, 8)
	if o := r.m.outcomes(); o[7] != "existing" || o[4] != "unsubscribed" || o[12] != "unsubscribed" || o[5] != "comp" {
		t.Errorf("outcomes: %v", o)
	}
	if row := r.m.findLine(4); row.Suppress != "bounce" || row.Reason != "already on the suppression list" {
		t.Errorf("bounce: %+v", row)
	}
	if row := r.m.findLine(12); row.Suppress != "unsubscribe" {
		t.Errorf("complaint is staged as unsubscribe: %+v", row)
	}
	if row := r.m.findLine(5); row.Suppress != "unsubscribe" {
		t.Errorf("comp row keeps the suppression: %+v", row)
	}
	if row := r.m.findLine(7); row.Reason != "" {
		t.Errorf("an existing member's row is left alone: %+v", row)
	}
}

func TestDryRunLinked(t *testing.T) {
	r := newDryRig(t, stripeOn)
	r.stripeAccount("cus_Same1", "cus_Held1", "cus_Solo1")
	r.byEmail["two@example.com"] = "cus_Same1" // found by address: the same customer as one@
	r.m.members["held@example.com"] = [2]string{"cus_Held1", "sub_cus_Held1"}
	rows := [][]string{
		{"one@example.com", "cus_Same1"}, {"two@example.com", "cus_Same1"}, {"three@example.com", "cus_Held1"}, {"four@example.com", "cus_Solo1"},
	}
	body := chunkBody{Run: testRun, Chunk: 0, Chunks: 1, File: "l.csv", Preset: presetGeneric, Mapping: mapping{"email": "e", "stripe_customer_id": "c"},
		Header: []string{"e", "c"}, Rows: rows, FirstLine: 2}
	if code, out := send(t, body); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	counts := r.runToDone(t)
	wantCounts(t, counts, map[string]float64{"paid_found": 2, "paid_missing": 2}, map[string]float64{"supporter": 2}, 2)
	o := r.m.outcomes()
	if o[2] != "paid_found" || o[3] != "paid_missing" || o[4] != "paid_missing" || o[5] != "paid_found" {
		t.Errorf("outcomes: %v", o)
	}
	if row := r.m.findLine(3); row.Reason != "Stripe customer already linked to another member" {
		t.Errorf("reason: %q", row.Reason)
	}
}

func TestDryRunRefusals(t *testing.T) {
	t.Run("chunks missing", func(t *testing.T) {
		r := newDryRig(t, stripeOn)
		chunks := fixtureChunks(t, "platform_g.csv", presetG, nil, 3)
		send(t, chunks[0])
		send(t, chunks[2])
		if code, out := dryCall(t); code != 409 || out["error"] != "chunks missing: 1" {
			t.Fatalf("%d %v", code, out)
		}
		if r.m.runs[testRun].State != "staging" {
			t.Error("the run left staging")
		}
	})
	t.Run("unknown run, bad run, bad body", func(t *testing.T) {
		newDryRig(t, stripeOn)
		if code, _ := dryCall(t); code != 404 {
			t.Errorf("unknown run: %d", code)
		}
		if code, _ := adminPost(t, "/admin/import/dry-run", nil, asOwner, `{"run":"x"}`); code != 400 {
			t.Errorf("bad run: %d", code)
		}
		if code, _ := adminPost(t, "/admin/import/dry-run", nil, asOwner, `{"run":"`+testRun+`","x":1}`); code != 400 {
			t.Errorf("unknown field: %d", code)
		}
	})
	t.Run("importing run", func(t *testing.T) {
		r := newDryRig(t, stripeOn)
		r.stage(t, "generic.csv", presetGeneric, mapping{"email": "Mail", "status": "State"}, 1)
		r.m.runs[testRun].State = "importing"
		if code, out := dryCall(t); code != 409 {
			t.Errorf("%d %v", code, out)
		}
	})
	t.Run("editor", func(t *testing.T) {
		r := newDryRig(t, stripeOn)
		n := len(r.h.calls)
		if code, _ := adminPost(t, "/admin/import/dry-run", nil, asEditor, `{"run":"`+testRun+`"}`); code != 403 || len(r.h.calls) != n {
			t.Errorf("editor: %d", code)
		}
	})
	t.Run("Stripe refuses", func(t *testing.T) {
		r := newDryRig(t, stripeOn)
		r.st.answer = func(fetched) ([2]string, bool) { return [2]string{"401", `{"error":"` + testStripeKey + `"}`}, true }
		r.stage(t, "platform_g.csv", presetG, nil, 1)
		code, out := dryCall(t)
		if code != 502 || out["ok"] != false || strings.Contains(fmt.Sprint(out), testStripeKey) {
			t.Fatalf("%d %v", code, out)
		}
		if r.m.runs[testRun].State != "checking" {
			t.Errorf("state %s: a corrected key must be able to continue", r.m.runs[testRun].State)
		}
		r.stripeAccount("cus_ExampleOne1")
		r.runToDone(t)
	})
	t.Run("database error", func(t *testing.T) {
		r := newDryRig(t, stripeOn)
		r.stripeAccount("cus_ExampleOne1")
		r.stage(t, "platform_g.csv", presetG, nil, 1)
		r.m.failStore = true
		if code, _ := dryCall(t); code != 503 {
			t.Errorf("%d", code)
		}
		assertNoSecrets(t, r.h.logs, testStripeKey)
	})
}

// A paid row of an address that is a member without a plan is read in Stripe like a new row and
// gets its own outcome; a member that has a plan stays merged; a row Stripe cannot match is
// left merged with a check line.
func TestDryRunExistingPaid(t *testing.T) {
	r := newDryRig(t, stripeOn)
	r.stripeAccount("cus_Plain1", "cus_Had1")
	r.m.members["plain@example.com"] = [2]string{}
	r.m.members["had@example.com"] = [2]string{"cus_Had1", "sub_cus_Had1"}
	r.m.members["nostripe@example.com"] = [2]string{}
	rows := [][]string{
		{"plain@example.com", "cus_Plain1"}, {"had@example.com", "cus_Had1"}, {"nostripe@example.com", "cus_Nobody"},
	}
	body := chunkBody{Run: testRun, Chunk: 0, Chunks: 1, File: "l.csv", Preset: presetGeneric, Mapping: mapping{"email": "e", "stripe_customer_id": "c"},
		Header: []string{"e", "c"}, Rows: rows, FirstLine: 2}
	if code, out := send(t, body); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	counts := r.runToDone(t)
	wantCounts(t, counts, map[string]float64{"existing_paid_found": 1, "existing": 2}, map[string]float64{}, 1)
	o := r.m.outcomes()
	if o[2] != "existing_paid_found" || o[3] != "existing" || o[4] != "existing" {
		t.Errorf("outcomes: %v", o)
	}
	if row := r.m.findLine(2); row.SubID != "sub_cus_Plain1" || row.TierSlug != "supporter" {
		t.Errorf("plan not staged: %+v", row)
	}
	if row := r.m.findLine(4); !strings.HasPrefix(row.Reason, "plan not imported") {
		t.Errorf("reason %q", row.Reason)
	}
}

// A default tier that is not a tier is never written: the paid row whose price is not
// mapped goes to paid_missing with a check line. An archived tier is a tier (D21).
func TestDryRunDefaultTierMustExist(t *testing.T) {
	for _, c := range []struct {
		name, tier, outcome, reason string
		archive                     bool
	}{
		{"unknown", "ledger-pro", "paid_missing", "price not mapped, and the default tier does not exist", false},
		{"known", "press", "paid_found", "price not mapped: default tier", false},
		{"archived", "press", "paid_found", "price not mapped: default tier", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newDryRig(t, `{"stripe_secret_key":"`+testStripeKey+`","import_default_tier":"`+c.tier+`"}`)
			r.m.tiers.rows[1].Archived = c.archive
			r.stripeAccount("cus_Old1")
			r.st.answer = func(f fetched) ([2]string, bool) { // a price no tier has
				u, _ := url.Parse(f.url)
				if u.Path == "/v1/subscriptions" {
					return [2]string{"200", `{"data":[` + sub("sub_old", "active", "price_old", "month", 1) + `]}`}, true
				}
				return [2]string{"200", `{"id":"cus_Old1","email":"one@example.com"}`}, true
			}
			body := chunkBody{Run: testRun, Chunk: 0, Chunks: 1, File: "l.csv", Preset: presetGeneric, Mapping: mapping{"email": "e", "stripe_customer_id": "c"},
				Header: []string{"e", "c"}, Rows: [][]string{{"one@example.com", "cus_Old1"}}, FirstLine: 2}
			if code, out := send(t, body); code != 200 {
				t.Fatalf("%d %v", code, out)
			}
			r.runToDone(t)
			row := r.m.findLine(2)
			if row.Outcome != c.outcome || row.Reason != c.reason {
				t.Fatalf("%s %q, want %s %q", row.Outcome, row.Reason, c.outcome, c.reason)
			}
			if c.outcome == "paid_missing" && row.TierSlug != "" {
				t.Errorf("tier %q written", row.TierSlug)
			}
		})
	}
}

func TestForExistingEndedPlan(t *testing.T) {
	live := forExisting(stripeResult{Outcome: "paid_found", Status: "active"})
	ended := forExisting(stripeResult{Outcome: "paid_found", Status: "canceled"})
	if live.Outcome != "existing_paid_found" || ended.Outcome != "existing" || ended.Reason != "plan not imported: plan ended" {
		t.Fatalf("%+v %+v", live, ended)
	}
}
