package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func compBody(t *testing.T, h *fakeHost, m *model, body string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/members/{id}/comp", map[string]string{"id": "1"}, asEditor, body)
}

func TestCompWithEndDate(t *testing.T) {
	h, m := site(t)
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active", Created: t0})
	h.useTiers()
	tiers := map[string]tier{"pro": {ID: 1, Slug: "pro", Name: "Pro"}, "old": {ID: 2, Slug: "old", Name: "Old", Archived: true}}
	h.db[sqlTierBySlug] = func(a []any) (string, int64, error) {
		if t, ok := tiers[argStr(a, 0)]; ok {
			return mustJSON([]tier{t}), 0, nil
		}
		return "[]", 0, nil
	}
	r := m.members[0]

	if code, _ := compBody(t, h, m, `{"tier":"pro","until":"2027-03-05"}`); code != 200 || r.CompTier != "pro" || r.CompUntil == nil || r.CompUntil.Format("2006-01-02") != "2027-03-05" {
		t.Fatalf("tier and date: %d %q %v", code, r.CompTier, r.CompUntil)
	}
	if code, _ := compBody(t, h, m, `{"tier":"pro","until":""}`); code != 200 || r.CompTier != "pro" || r.CompUntil != nil {
		t.Fatalf("no end: %d %q %v", code, r.CompTier, r.CompUntil)
	}
	for _, bad := range []string{
		`{"tier":"ghost","until":"2027-03-05"}`, `{"tier":"old","until":"2027-03-05"}`, `{"tier":"Bad Slug","until":""}`,
		`{"until":"2026-12-31"}`, `{"until":"2033-01-02"}`,
	} {
		before := len(h.callsOf(sdk.FnDBExec))
		if code, _ := compBody(t, h, m, bad); code != 400 || len(h.callsOf(sdk.FnDBExec)) != before {
			t.Errorf("%s: %d", bad, code)
		}
	}
	if code, _ := compBody(t, h, m, `{"until":"2027-01-02"}`); code != 200 || r.CompTier != "" || r.CompUntil == nil {
		t.Fatalf("scaffold body, tier-less comp: %d %q %v", code, r.CompTier, r.CompUntil)
	}
	compBody(t, h, m, `{"tier":"pro","until":"2027-03-05"}`)
	if code, _ := compBody(t, h, m, `{"tier":"","until":""}`); code != 200 || r.CompTier != "" || r.CompUntil != nil {
		t.Fatalf("clear: %d %q %v", code, r.CompTier, r.CompUntil)
	}
	if code, _ := adminPost(t, "/admin/members/{id}/comp", map[string]string{"id": "1"}, asViewer, `{"tier":"pro"}`); code != 403 {
		t.Fatalf("viewer: %d", code)
	}
}

func TestMembersListPlanLabel(t *testing.T) {
	_, m := site(t)
	end := t0.AddDate(0, 6, 0)
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active", Created: t0, CompTier: "team"})
	m.plans[1] = planState{Tier: "pro", Status: "active", Interval: "year", PeriodEnd: &end}
	m.tiers["pro"] = "Pro"
	code, body := adminGet(t, "/admin/members", asEditor, nil)
	if code != 200 {
		t.Fatalf("%d", code)
	}
	row := body["members"].([]any)[0].(map[string]any)
	if row["tier_slug"] != "pro" || row["tier_name"] != "Pro" || row["plan_interval"] != "year" || row["plan_status"] != "active" || row["comp_tier"] != "team" || row["current_period_end"] == nil {
		t.Fatalf("row %v", row)
	}
	for k := range row {
		if strings.Contains(k, "amount") || strings.Contains(k, "price") {
			t.Errorf("money field %s in the editor list", k)
		}
	}
}

func TestPrunePaid(t *testing.T) {
	h, m := site(t)
	old := monthsAgo(30)
	for id := int64(1); id <= 6; id++ {
		addMember(m, id, "lapsed", old, old)
	}
	m.plans[2] = planState{Status: "active"}
	m.plans[3] = planState{Status: "past_due"}
	ended := monthsAgo(30)
	m.plans[4] = planState{Status: "canceled", PeriodEnd: &ended} // long over: goes
	recent := monthsAgo(3)
	m.plans[5] = planState{Status: "canceled", PeriodEnd: &recent} // inside retention: stays
	m.members[5].CompTier = "pro"                                  // comp without end: stays
	m.members[0].CompUntil = &ended                                // comp long over: goes

	m.stripeSeen["evt_old"] = t0.Add(-91 * 24 * time.Hour)
	m.stripeSeen["evt_new"] = t0.Add(-89 * 24 * time.Hour)
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	got := memberIDs(m)
	for id, want := range map[int64]bool{1: false, 2: true, 3: true, 4: false, 5: true, 6: true} {
		if got[id] != want {
			t.Errorf("member %d kept=%v want %v", id, got[id], want)
		}
	}
	if _, ok := m.stripeSeen["evt_old"]; ok || len(m.stripeSeen) != 1 {
		t.Fatalf("stripe events %v", m.stripeSeen)
	}
	for _, c := range h.callsOf(sdk.FnDBExec) {
		if c.sql == sqlPruneStripeEvents && c.args[0] != t0.Add(-stripeEventTTL).Format(time.RFC3339Nano) && c.args[0] != t0.Add(-stripeEventTTL).Format(time.RFC3339) {
			t.Errorf("cutoff %v", c.args[0])
		}
	}

	// A failing events delete is logged and the run still returns nil.
	h.db[sqlPruneStripeEvents] = func([]any) (string, int64, error) { return "", 0, &sdk.HostError{Code: sdk.ErrInternal} }
	h.logs = nil
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(h.logs) != 1 || !strings.HasPrefix(h.logs[0], "prune: stripe_events") {
		t.Fatalf("logs %v", h.logs)
	}
}

// TestPruneKeepsMembersWithLiveClaims: a pending or lapsed member with a claim
// whose subscription is live, or with live paid state, is not deleted, and the
// claim stays; members without either, or with an ended claim, still go.
func TestPruneKeepsMembersWithLiveClaims(t *testing.T) {
	_, m := site(t)
	old := monthsAgo(30)
	for id := int64(1); id <= 6; id++ {
		addMember(m, id, "lapsed", old, old)
	}
	for id := int64(7); id <= 11; id++ {
		addMember(m, id, "pending", old, old)
	}
	claim := func(id int64, status string) {
		m.claims = append(m.claims, &claimRow{ID: id, MemberID: id, Status: status, Created: old})
	}
	claim(1, "active")
	claim(2, "past_due")
	claim(3, "canceled")
	claim(7, "trialing")
	claim(8, "incomplete")
	claim(9, "incomplete_expired")
	m.plans[10] = planState{Status: "active"}
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	got := memberIDs(m)
	for id, want := range map[int64]bool{1: true, 2: true, 3: false, 4: false, 5: false, 6: false, 7: true, 8: true, 9: false, 10: true, 11: false} {
		if got[id] != want {
			t.Errorf("member %d kept=%v want %v", id, got[id], want)
		}
	}
	for _, c := range m.claims {
		if c.Status != "canceled" && c.Status != "incomplete_expired" && !got[c.MemberID] {
			t.Errorf("a live claim of member %d was deleted", c.MemberID)
		}
	}
}
