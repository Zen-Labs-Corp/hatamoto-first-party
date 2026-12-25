package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func at(d time.Time) *time.Time { return &d }

func TestAccessCheckPaid(t *testing.T) {
	clock := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	paid := sdk.AccessPaid
	tiers := func(slugs ...string) []string { return slugs }

	cases := []struct {
		name  string
		plan  planState
		level string
		want  []string
		grace int
		ok    bool
	}{
		{name: "free", level: paid},
		{name: "trialing", plan: planState{Tier: "pro", Status: "trialing"}, level: paid, grace: 7, ok: true},
		{name: "active", plan: planState{Tier: "pro", Status: "active"}, level: paid, grace: 7, ok: true},
		{name: "past due 3 days ago, grace 7", plan: planState{Tier: "pro", Status: "past_due", PastDueSince: at(clock.Add(-3 * day))}, level: paid, grace: 7, ok: true},
		{name: "past due 8 days ago, grace 7", plan: planState{Tier: "pro", Status: "past_due", PastDueSince: at(clock.Add(-8 * day))}, level: paid, grace: 7},
		{name: "past due an hour ago, grace 0", plan: planState{Tier: "pro", Status: "past_due", PastDueSince: at(clock.Add(-time.Hour))}, level: paid},
		{name: "past due, period end a year ahead, grace lapsed", plan: planState{Tier: "pro", Status: "past_due", PeriodEnd: at(clock.Add(365 * day)), PastDueSince: at(clock.Add(-8 * day))}, level: paid, grace: 7},
		{name: "past due, period end a year ahead, inside grace", plan: planState{Tier: "pro", Status: "past_due", PeriodEnd: at(clock.Add(365 * day)), PastDueSince: at(clock.Add(-day))}, level: paid, grace: 7, ok: true},
		{name: "past due without a start", plan: planState{Tier: "pro", Status: "past_due", PeriodEnd: at(clock.Add(day))}, level: paid, grace: 7},
		{name: "canceled before the period end", plan: planState{Tier: "pro", Status: "canceled", PeriodEnd: at(clock.Add(day))}, level: paid, ok: true},
		{name: "canceled after the period end", plan: planState{Tier: "pro", Status: "canceled", PeriodEnd: at(clock.Add(-time.Second))}, level: paid},
		{name: "unpaid", plan: planState{Tier: "pro", Status: "unpaid", PeriodEnd: at(clock.Add(day))}, level: paid, grace: 7},
		{name: "incomplete", plan: planState{Tier: "pro", Status: "incomplete"}, level: paid, grace: 7},
		{name: "comp active", plan: planState{CompTier: "pro", CompUntil: at(clock.Add(day))}, level: paid, ok: true},
		{name: "comp ended", plan: planState{CompTier: "pro", CompUntil: at(clock.Add(-time.Second))}, level: paid},
		{name: "comp with no end", plan: planState{CompTier: "pro"}, level: paid, ok: true},
		{name: "comp with no tier grants paid", plan: planState{CompUntil: at(clock.Add(day))}, level: paid, ok: true},
		{name: "comp with no tier never grants a tier", plan: planState{CompUntil: at(clock.Add(day))}, level: sdk.AccessTiers, want: tiers("pro")},
		{name: "tiers: other tier", plan: planState{Tier: "pro", Status: "active"}, level: sdk.AccessTiers, want: tiers("founding")},
		{name: "tiers: listed among several", plan: planState{Tier: "pro", Status: "active"}, level: sdk.AccessTiers, want: tiers("pro", "founding"), ok: true},
		{name: "tiers: comp tier counts", plan: planState{CompTier: "founding"}, level: sdk.AccessTiers, want: tiers("founding"), ok: true},
		{name: "tiers: none listed", plan: planState{Tier: "pro", Status: "active"}, level: sdk.AccessTiers},
		{name: "members level is not decided here", plan: planState{Tier: "pro", Status: "active"}, level: sdk.AccessMembers, grace: 7},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := paidGrant(c.plan, c.level, c.want, clock, c.grace); got != c.ok {
				t.Fatalf("granted %v, want %v", got, c.ok)
			}
		})
	}
	if got := grantedTiers(planState{Tier: "pro", Status: "active", CompTier: "pro"}, clock, 7); len(got) != 1 || got[0] != "pro" {
		t.Fatalf("tiers %v", got)
	}

	// Through the filter entry point.
	check := func(t *testing.T, h *fakeHost, m *model, plan planState, req sdk.AccessRequirement) (sdk.AccessCheckValue, string) {
		t.Helper()
		useClock(t, clock)
		m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active"})
		m.plans[1] = plan
		raw, _, err := createSession(1)
		if err != nil {
			t.Fatal(err)
		}
		in, _ := json.Marshal(sdk.AccessCheckValue{Cookies: map[string]string{"s": raw}, Entity: sdk.EntityRef{ID: "e1"}, Required: req})
		before := len(h.callsOf(sdk.FnDBExec))
		out, err := guest.Handle(sdk.AccessCheck.Export(), in)
		if err != nil {
			t.Fatal(err)
		}
		if len(h.callsOf(sdk.FnDBExec)) != before || len(h.callsOf(sdk.FnHTTPFetch)) != 0 {
			t.Fatal("access.check wrote or called out")
		}
		var got sdk.AccessCheckValue
		if err := json.Unmarshal(out, &got); err != nil {
			t.Fatal(err)
		}
		assertNoSecrets(t, h.logs, raw)
		return got, string(out)
	}

	t.Run("an active paid member passes a paid gate", func(t *testing.T) {
		h := newFakeHost(t)
		m := h.useModel()
		got, _ := check(t, h, m, planState{Tier: "pro", Status: "active"}, sdk.AccessRequirement{Level: paid})
		if !got.Granted || got.Level != sdk.AccessPaid {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("a paid member passes only a tier gate that lists the tier", func(t *testing.T) {
		h := newFakeHost(t)
		m := h.useModel()
		got, _ := check(t, h, m, planState{Tier: "pro", Status: "active"}, sdk.AccessRequirement{Level: sdk.AccessTiers, Tiers: []string{"founding"}})
		if got.Granted || got.Level != sdk.AccessPaid {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("a free member does not pass a paid gate", func(t *testing.T) {
		h := newFakeHost(t)
		m := h.useModel()
		got, out := check(t, h, m, planState{}, sdk.AccessRequirement{Level: paid})
		if got.Granted || got.Level != sdk.AccessMembers || strings.Contains(out, `"granted":true`) {
			t.Fatalf("%s", out)
		}
	})
	t.Run("a paid member still passes a members gate, with no plan read", func(t *testing.T) {
		h := newFakeHost(t)
		m := h.useModel()
		got, _ := check(t, h, m, planState{Tier: "pro", Status: "active"}, sdk.AccessRequirement{Level: sdk.AccessMembers})
		if !got.Granted || got.Level != sdk.AccessMembers {
			t.Fatalf("%+v", got)
		}
		for _, c := range h.callsOf(sdk.FnDBQuery) {
			if c.sql == sqlPlanOf {
				t.Fatal("a members-level request read the plan")
			}
		}
	})
	t.Run("grace days come from the settings", func(t *testing.T) {
		h := newFakeHost(t)
		m := h.useModel()
		h.settings = `{"past_due_grace_days":2}`
		plan := planState{Tier: "pro", Status: "past_due", PeriodEnd: at(clock.Add(-3 * day))}
		if got, _ := check(t, h, m, plan, sdk.AccessRequirement{Level: paid}); got.Granted {
			t.Fatalf("granted past a 2 day grace: %+v", got)
		}
	})
	t.Run("a plan read error fails closed", func(t *testing.T) {
		h := newFakeHost(t)
		m := h.useModel()
		h.db[sqlPlanOf] = func([]any) (string, int64, error) {
			return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
		}
		got, _ := check(t, h, m, planState{Tier: "pro", Status: "active"}, sdk.AccessRequirement{Level: paid})
		if got.Granted {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("a malformed payload is not granted", func(t *testing.T) {
		newFakeHost(t)
		for _, in := range []string{``, `not json`, `{"cookies":"x"}`, `{"required":{"level":5}}`} {
			out, err := guest.Handle(sdk.AccessCheck.Export(), []byte(in))
			if err == nil && strings.Contains(string(out), `"granted":true`) {
				t.Errorf("payload %q was granted", in)
			}
		}
	})
}

func TestPastDueSinceColumns(t *testing.T) {
	raw, err := os.ReadFile("migrations/002_paid.sql")
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), "past_due_since timestamptz"); n != 2 {
		t.Fatalf("past_due_since is in %d tables, want members and pending_claims", n)
	}
	// every statement that writes a status clears or keeps the start
	for name, q := range map[string]string{"subscription": sqlApplySubscription, "claim subscription": sqlApplyClaimSubscription,
		"invoice": sqlApplyInvoice, "claim invoice": sqlApplyClaimInvoice, "attach": sqlAttachClaim, "checkout": sqlSetCheckoutPlan} {
		if !strings.Contains(q, "past_due_since") {
			t.Errorf("%s statement ignores past_due_since", name)
		}
	}
}

func TestInvoiceAccessRule(t *testing.T) {
	clock := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	epoch := time.Unix(0, 0).UTC()
	active := func(due *time.Time) planState {
		return planState{Tier: "pro", Status: "active", Collection: "invoice", InvoiceDueAt: due}
	}
	for _, c := range []struct {
		name  string
		plan  planState
		grace int
		paid  bool
		live  bool
	}{
		{"nothing owed", active(nil), 7, true, true},
		{"due tomorrow", active(at(clock.Add(day))), 7, true, true},
		{"overdue inside the grace", active(at(clock.Add(-3 * day))), 7, true, true},
		{"overdue past the grace", active(at(clock.Add(-8 * day))), 7, false, true},
		{"grace ends exactly now", active(at(clock.Add(-7 * day))), 7, false, true},
		{"first invoice under none (epoch)", active(&epoch), 7, false, true},
		{"epoch, comp still grants", planState{Tier: "pro", Status: "active", InvoiceDueAt: &epoch, CompTier: "pro"}, 7, true, true},
		{"canceled before the end, invoice overdue", planState{Tier: "pro", Status: "canceled", PeriodEnd: at(clock.Add(day)), InvoiceDueAt: at(clock.Add(-30 * day))}, 7, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got, _ := holdsPaid(c.plan, clock, c.grace); got != c.paid {
				t.Errorf("holdsPaid %v, want %v", got, c.paid)
			}
			if got := liveSubscription(c.plan, clock, c.grace); got != c.live {
				t.Errorf("liveSubscription %v, want %v", got, c.live)
			}
		})
	}
}
