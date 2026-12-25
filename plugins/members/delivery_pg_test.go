package main

import (
	"fmt"
	"testing"
	"time"
)

// Real-Postgres checks of the delivery run snapshot. They skip when
// MEMBERS_TEST_DATABASE_URL is unset (newsletter_pg_test.go).

type pgItem struct{ State, Reason, Method string }

func pgRunItemStates(t *testing.T, run int64) map[string]pgItem {
	t.Helper()
	var out []struct {
		Email  string `json:"email"`
		State  string `json:"state"`
		Reason string `json:"reason"`
		Method string `json:"method"`
	}
	err := dbJSON(`SELECT coalesce(jsonb_agg(jsonb_build_object('email', m.email, 'state', i.state, 'reason', i.reason, 'method', i.method)), '[]'::jsonb) `+
		`FROM delivery_items i JOIN members m ON m.id = i.member WHERE i.run = $1::bigint`, &out, run)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]pgItem{}
	for _, r := range out {
		got[r.Email] = pgItem{r.State, r.Reason, r.Method}
	}
	return got
}

func TestDeliveryRunSnapshotPG(t *testing.T) {
	e := openPG(t)
	useClock(t, time.Date(2027, 4, 1, 12, 0, 0, 0, time.UTC))
	seed(t, e, `INSERT INTO tiers (slug, name, currency, quarterly_amount, includes_delivery, pickup_allowed, delivery_countries) `+
		`VALUES ('box', 'Box', 'EUR', 9900, true, true, string_to_array('GB', ',')), ('other', 'Other', 'EUR', 900, true, false, string_to_array('GB', ','))`)
	addr := func(line1, country string) string {
		return `{"name":"A B","line1":"` + line1 + `","city":"Town","postcode":"X1","country":"` + country + `"}`
	}
	member := func(email, tier, status, fulfilment, address string) {
		seed(t, e, `INSERT INTO members (email, status, source, added_by, tier_slug, plan_status, plan_interval, fulfilment, delivery_address) `+
			`VALUES ($1, 'active', '/a', 'form', $2, $3, 'quarter', nullif($4, ''), nullif($5, '')::jsonb)`, email, tier, status, fulfilment, address)
	}
	member("send@example.com", "box", "active", "delivery", addr("1 High St", "GB"))
	member("pick@example.com", "box", "active", "pickup", "")
	member("late@example.com", "box", "past_due", "delivery", addr("2 High St", "GB"))
	member("far@example.com", "box", "active", "delivery", addr("3 Rue", "FR"))
	member("none@example.com", "box", "active", "delivery", "")
	member("else@example.com", "other", "active", "delivery", addr("4 High St", "GB"))
	member("gone@example.com", "box", "canceled", "delivery", addr("5 High St", "GB"))
	seed(t, e, `INSERT INTO members (email, status, source, added_by, comp_tier) VALUES ('comp@example.com', 'active', '/a', 'form', 'box')`)

	var tierID int64
	var tids []struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(`SELECT jsonb_agg(jsonb_build_object('id', id)) FROM tiers WHERE slug = 'box'`, &tids); err != nil {
		t.Fatal(err)
	}
	tierID = tids[0].ID

	run, err := createRun(tierID, "Spring", "2027-04-10")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]pgItem{
		"send@example.com": {itemToSend, "", "delivery"},
		"pick@example.com": {itemToCollect, "", "pickup"},
		"late@example.com": {itemHold, "", "delivery"},
		"far@example.com":  {itemProblem, reasonOutside, "delivery"},
		"none@example.com": {itemProblem, reasonNoAddress, "delivery"},
		"comp@example.com": {itemProblem, reasonNoAddress, "delivery"},
	}
	got := pgRunItemStates(t, run)
	if len(got) != len(want) {
		t.Fatalf("items %v, want %v", got, want)
	}
	for k, w := range want {
		if got[k] != w {
			t.Fatalf("%s: %v, want %v", k, got[k], w)
		}
	}

	if c, err := runCountsOf(run); err != nil || c != (runCounts{ToSend: 1, ToCollect: 1, Hold: 1, Problem: 3, Total: 6}) {
		t.Fatalf("counts %+v: %v", c, err)
	}

	// A sent item keeps its snapshot after the member's address changes.
	seed(t, e, `UPDATE delivery_items SET state = 'sent', done_at = now() WHERE member = (SELECT id FROM members WHERE email = 'send@example.com')`)
	seed(t, e, `UPDATE members SET delivery_address = '{"line1":"9 New Rd","country":"GB"}'::jsonb WHERE email = 'send@example.com'`)
	seed(t, e, `UPDATE members SET delivery_address = '{"line1":"6 Low St","country":"GB"}'::jsonb WHERE email = 'none@example.com'`)
	seed(t, e, `UPDATE members SET plan_status = 'canceled' WHERE email IN ('send@example.com', 'pick@example.com')`)
	if err := refreshRun(run); err != nil {
		t.Fatal(err)
	}
	got = pgRunItemStates(t, run)
	if got["send@example.com"].State != itemSent {
		t.Fatalf("sent item changed: %v", got["send@example.com"])
	}
	if _, ok := got["pick@example.com"]; ok {
		t.Fatal("a canceled member stays in an open run")
	}
	if got["none@example.com"].State != itemToSend {
		t.Fatalf("fixed address not picked up: %v", got["none@example.com"])
	}
	items, err := runItems(run)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range items {
		if it.Name == "send@example.com" || it.Email != "" {
			t.Fatalf("email leaked: %+v", it)
		}
		if it.State == itemSent && it.Line1 != "1 High St" {
			t.Fatalf("snapshot address %q", it.Line1)
		}
	}

	// A closed run is read-only; reopening allows refresh again.
	if err := closeRun(run); err != nil {
		t.Fatal(err)
	}
	if err := closeRun(run); err != nil {
		t.Fatalf("close twice: %v", err)
	}
	seed(t, e, `UPDATE members SET plan_status = 'past_due' WHERE email = 'none@example.com'`)
	if err := refreshRun(run); err != errRunClosed {
		t.Fatalf("refresh of a closed run: %v", err)
	}
	if got = pgRunItemStates(t, run); got["none@example.com"].State != itemToSend {
		t.Fatalf("closed run changed: %v", got["none@example.com"])
	}
	if err := reopenRun(run); err != nil {
		t.Fatal(err)
	}
	if err := refreshRun(run); err != nil {
		t.Fatal(err)
	}
	if got = pgRunItemStates(t, run); got["none@example.com"].State != itemHold {
		t.Fatalf("reopened run not refreshed: %v", got["none@example.com"])
	}

	runs, err := listRuns()
	if err != nil || len(runs) != 1 || runs[0].Sent != 1 || runs[0].Problems != 4 || runs[0].TierName != "Box" || runs[0].Date != "2027-04-10" {
		t.Fatalf("runs %+v %v", runs, err)
	}
	dt, err := deliveryTiers()
	if err != nil || len(dt) != 2 {
		t.Fatalf("delivery tiers %+v %v", dt, err)
	}

	// Cascades: a deleted member leaves the run; a deleted tier takes its runs.
	seed(t, e, `DELETE FROM members WHERE email = 'far@example.com'`)
	if _, ok := pgRunItemStates(t, run)["far@example.com"]; ok {
		t.Fatal("item survived its member")
	}
	seed(t, e, `DELETE FROM tiers WHERE slug = 'box'`)
	if runs, _ := listRuns(); len(runs) != 0 {
		t.Fatalf("run survived its tier: %+v", runs)
	}
	if err := refreshRun(run); err != errRunMissing {
		t.Fatalf("refresh of a missing run: %v", err)
	}
}

// The mark ops run their real SQL: one mail per item however often it is asked.
func TestDeliveryMarkOpsPG(t *testing.T) {
	e := openPG(t)
	useClock(t, time.Date(2027, 4, 1, 12, 0, 0, 0, time.UTC))
	seed(t, e, `INSERT INTO tiers (slug, name, currency, quarterly_amount, includes_delivery, pickup_allowed, pickup_text, delivery_countries) `+
		`VALUES ('box', 'Box', 'EUR', 9900, true, true, 'Open Saturdays.', string_to_array('GB', ','))`)
	seed(t, e, `INSERT INTO members (email, status, source, added_by, tier_slug, plan_status, plan_interval, fulfilment, delivery_address) VALUES `+
		`('a@example.com', 'active', '/a', 'form', 'box', 'active', 'quarter', 'delivery', '{"line1":"1 High St","city":"Town","country":"GB"}'::jsonb), `+
		`('b@example.com', 'active', '/a', 'form', 'box', 'active', 'quarter', 'pickup', NULL)`)
	var tids []struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(`SELECT jsonb_agg(jsonb_build_object('id', id)) FROM tiers`, &tids); err != nil {
		t.Fatal(err)
	}
	run, err := createRun(tids[0].ID, "Spring", "2027-04-10")
	if err != nil {
		t.Fatal(err)
	}
	post := func(op string) map[string]any {
		_, body := deliveryPost(t, asOwner, fmt.Sprintf(`{"op":%q,"run":%d}`, op, run))
		return body
	}
	for i := 0; i < 2; i++ {
		post("sent_all")
		post("ready_all")
	}
	if e.mails != 2 {
		t.Fatalf("%d mails, want 2", e.mails)
	}
	var b struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(`SELECT jsonb_build_object('id', id) FROM members WHERE email = 'b@example.com'`, &b); err != nil {
		t.Fatal(err)
	}
	_, body := deliveryPost(t, asOwner, fmt.Sprintf(`{"op":"collected","run":%d,"member":%d}`, run, b.ID))
	if body["done"] != float64(1) || e.mails != 2 {
		t.Fatalf("collected: %v mails %d", body, e.mails)
	}
	got := pgRunItemStates(t, run)
	if got["a@example.com"].State != itemSent || got["b@example.com"].State != itemCollected {
		t.Fatalf("%v", got)
	}
}

// Runs go 24 months after their date, with their items; a younger run stays.
func TestDeliveryPruneCascadesPG(t *testing.T) {
	e := openPG(t)
	at := time.Date(2029, 5, 10, 3, 0, 0, 0, time.UTC)
	useClock(t, at)
	seed(t, e, `INSERT INTO tiers (slug, name, currency, quarterly_amount, includes_delivery, pickup_allowed) VALUES ('box', 'Box', 'EUR', 9900, true, true)`)
	seed(t, e, `INSERT INTO members (email, status, source, added_by) VALUES ('a@example.com', 'active', '/a', 'form')`)
	seed(t, e, `INSERT INTO delivery_runs (tier, name, date, created_at) SELECT id, 'Old', '2027-05-09', now() FROM tiers`)
	seed(t, e, `INSERT INTO delivery_runs (tier, name, date, created_at) SELECT id, 'Edge', '2027-05-10', now() FROM tiers`)
	seed(t, e, `INSERT INTO delivery_items (run, member, method, state) SELECT r.id, m.id, 'pickup', 'to_collect' FROM delivery_runs r, members m`)
	n, err := dbExecN(sqlPruneDeliveryRuns, timeArg(at.AddDate(0, -deliveryRunMonths, 0)), pruneBatch)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d: %v", n, err)
	}
	var left struct{ Runs, Items int }
	if err := dbJSON(`SELECT jsonb_build_object('Runs', (SELECT count(*) FROM delivery_runs), 'Items', (SELECT count(*) FROM delivery_items))`, &left); err != nil {
		t.Fatal(err)
	}
	if left.Runs != 1 || left.Items != 1 {
		t.Fatalf("left %+v", left)
	}
}

// The delivery choice and address go once the plan ended a retention ago, even
// for a member who stays on a list; a live plan and a recent end keep them.
func TestPruneDeliveryDetailsPG(t *testing.T) {
	e := openPG(t)
	at := time.Date(2029, 5, 10, 3, 0, 0, 0, time.UTC)
	useClock(t, at)
	addr := `'delivery', '{"name":"A","line1":"1 High St","city":"T","postcode":"X1","country":"GB"}'::jsonb`
	for _, r := range []struct{ email, status, end string }{
		{"old", "canceled", "2026-01-01"}, {"recent", "canceled", "2029-03-01"}, {"live", "active", "2026-01-01"}} {
		seed(t, e, `INSERT INTO members (email, status, source, added_by, plan_status, current_period_end, fulfilment, delivery_address) `+
			`VALUES ($1 || '@example.com', 'active', '/a', 'form', $2, $3::timestamptz, `+addr+`)`, r.email, r.status, r.end)
	}
	if _, err := dbExecN(sqlPruneDelivery, timeArg(at.AddDate(0, -24, 0)), pruneBatch); err != nil {
		t.Fatal(err)
	}
	var kept []string
	if err := dbJSON(`SELECT coalesce(jsonb_agg(split_part(email, '@', 1) ORDER BY email), '[]'::jsonb) FROM members WHERE delivery_address IS NOT NULL`, &kept); err != nil {
		t.Fatal(err)
	}
	if len(kept) != 2 || kept[0] != "live" || kept[1] != "recent" {
		t.Fatalf("kept %v", kept)
	}
	var total int
	if err := dbJSON(`SELECT count(*) FROM members`, &total); err != nil || total != 3 {
		t.Fatalf("members %d: %v", total, err)
	}
}

// A repeated create (a double click) answers the existing run; a different
// name or date makes another.
func TestDeliveryCreateRunTwicePG(t *testing.T) {
	e := openPG(t)
	useClock(t, time.Date(2027, 4, 1, 12, 0, 0, 0, time.UTC))
	seed(t, e, `INSERT INTO tiers (slug, name, currency, quarterly_amount, includes_delivery, pickup_allowed) VALUES ('box', 'Box', 'EUR', 9900, true, true)`)
	var tid int64
	if err := dbJSON(`SELECT id FROM tiers WHERE slug = 'box'`, &tid); err != nil {
		t.Fatal(err)
	}
	a, err := createRun(tid, "Spring", "2027-04-10")
	if err != nil {
		t.Fatal(err)
	}
	b, err := createRun(tid, "Spring", "2027-04-10")
	if err != nil || b != a {
		t.Fatalf("second create: %d, %v, want %d", b, err, a)
	}
	if c, err := createRun(tid, "Summer", "2027-04-10"); err != nil || c == a {
		t.Fatalf("another name: %d, %v", c, err)
	}
	var n int
	if err := dbJSON(`SELECT count(*) FROM delivery_runs`, &n); err != nil || n != 2 {
		t.Fatalf("%d runs: %v", n, err)
	}
}

func TestAccountNextRunPG(t *testing.T) {
	e := openPG(t)
	useClock(t, time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC))
	seed(t, e, `INSERT INTO tiers (slug, name, currency, quarterly_amount, includes_delivery, pickup_allowed, delivery_countries) `+
		`VALUES ('box', 'Box', 'EUR', 9900, true, true, string_to_array('GB', ','))`)
	seed(t, e, `INSERT INTO members (email, status, source, added_by, tier_slug, plan_status, plan_interval, fulfilment, delivery_address) `+
		`VALUES ('a@example.com', 'active', '/a', 'form', 'box', 'active', 'quarter', 'delivery', '{"line1":"4 Mill Lane","city":"Ashby"}'::jsonb)`)
	var ids []struct {
		Tier   int64 `json:"tier"`
		Member int64 `json:"member"`
	}
	if err := dbJSON(`SELECT jsonb_build_array(jsonb_build_object('tier', (SELECT id FROM tiers WHERE slug = 'box'), 'member', (SELECT id FROM members WHERE email = 'a@example.com')))`, &ids); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 {
		t.Fatalf("ids %v", ids)
	}
	if _, err := createRun(ids[0].Tier, "Spring", "2027-03-09"); err != nil {
		t.Fatal(err)
	}
	c := map[string]any{}
	accountPerks(c, tier{ID: ids[0].Tier, Slug: "box", IncludesDelivery: true, PickupAllowed: true}, ids[0].Member)
	run, _ := c["next_run"].(map[string]any)
	if run == nil || run["name"] != "Spring" || run["to"] != "4 Mill Lane, Ashby" || run["date"] != "9 Mar 2027" {
		t.Fatalf("next_run %v", c["next_run"])
	}
}
