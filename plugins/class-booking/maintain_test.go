package main

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const oneRule = `[{"id":1,"weekday":1,"start_local":"07:00","duration_minutes":60,"valid_from":"2000-01-01","valid_until":""}]`

// TestMaintainSwallowsHostErrors: a failing database ends the run quietly and
// the log names the step and the code only (ISC-A-3).
func TestMaintainSwallowsHostErrors(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "boom ann@example.com"}
	}
	maintain(time.Second)
	// every step runs and logs its own failure: a broken step never starves the others
	want := []string{"class-booking generate failed: unavailable", "class-booking prune events failed: unavailable", "class-booking expire credits failed: unavailable", "class-booking orphan memberships failed: unavailable", "class-booking retention failed: unavailable", "class-booking purge room blocks failed: unavailable"}
	if strings.Join(h.logs, "|") != strings.Join(want, "|") {
		t.Errorf("logs = %v", h.logs)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "boom") || strings.Contains(l, "example.com") {
			t.Errorf("log %q holds host text", l)
		}
	}
}

// TestMaintainBudget: with the budget spent no batch is written.
func TestMaintainBudget(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == activeRulesSQL {
			return oneRule, nil
		}
		if c.sql == orphanMembershipsSQL {
			return `[]`, nil
		}
		return `{"inserted":1}`, nil
	}
	maintain(-time.Second)
	for _, c := range h.calls {
		if c.sql == insertOccurrencesSQL {
			t.Error("a batch was written after the budget was spent")
		}
	}
	h.calls = nil
	maintain(time.Minute)
	inserts := 0
	for _, c := range h.calls {
		if c.sql == insertOccurrencesSQL {
			inserts++
		}
	}
	if inserts != 1 {
		t.Errorf("%d batches with an open budget, want 1", inserts)
	}
	if len(h.logs) != 0 {
		t.Errorf("logs = %v", h.logs)
	}
}

// TestMaintainBatches: more than one batch of occurrences is split.
func TestMaintainBatches(t *testing.T) {
	h := newFakeHost(t)
	var rules strings.Builder
	rules.WriteString("[")
	for i := 1; i <= 250; i++ {
		if i > 1 {
			rules.WriteString(",")
		}
		rules.WriteString(`{"id":` + strconv.Itoa(i) + `,"weekday":1,"start_local":"07:00","duration_minutes":60,"valid_from":"2000-01-01","valid_until":""}`)
	}
	rules.WriteString("]")
	h.answer = func(c call) (string, error) {
		if c.sql == activeRulesSQL {
			return rules.String(), nil
		}
		return `{"inserted":0}`, nil
	}
	if _, err := generateSessions(0, nil); err != nil {
		t.Fatal(err)
	}
	inserts := 0
	for _, c := range h.calls {
		if c.sql == insertOccurrencesSQL {
			inserts++
		}
	}
	// 250 rules x 3 Mondays in a 21-day horizon = 750 occurrences, 200 a batch.
	if inserts != 4 {
		t.Errorf("%d batches, want 4", inserts)
	}
}

// TestMaintainBudgetLeavesRoomForLastStatement: the budget is checked between
// statements, so it must stay within half the hook limit or a slow last
// statement overruns the limit.
func TestMaintainBudgetLeavesRoomForLastStatement(t *testing.T) {
	limit := time.Duration(loadManifest(t).Limits.HookTimeouts["on_cron_maintain"]) * time.Millisecond
	if limit == 0 || maintainBudget > limit/2 {
		t.Errorf("budget %v against a hook limit of %v", maintainBudget, limit)
	}
}

// TestMaintainPayOrder: after the timetable come the old events, the expired
// credits and the product resync, in that order.
func TestMaintainPayOrder(t *testing.T) {
	h := newFakeHost(t)
	h.withStripeSettings()
	useStripe(t)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case activeRulesSQL:
			return "[]", nil
		case staleProductsSQL:
			return "[]", nil
		}
		return "null", nil
	}
	maintain(time.Minute)
	var got []string
	for _, c := range h.calls {
		switch c.sql {
		case activeRulesSQL:
			got = append(got, "rules")
		case pruneWebhookSQL:
			got = append(got, "prune")
		case expireCreditsSQL:
			got = append(got, "expire")
		case staleProductsSQL:
			got = append(got, "resync")
		}
	}
	if strings.Join(got, ",") != "rules,prune,expire,resync" {
		t.Errorf("order %v", got)
	}
	h.calls = nil
	maintain(-time.Second)
	for _, c := range h.calls {
		if c.sql == pruneWebhookSQL || c.sql == expireCreditsSQL || c.sql == staleProductsSQL {
			t.Error("a pay step ran after the budget was spent")
		}
	}
}

// TestMaintainPaySwallowsErrors: a failing step logs its code only and the
// run goes on.
func TestMaintainPaySwallowsErrors(t *testing.T) {
	h := newFakeHost(t)
	h.withStripeSettings()
	f := useStripe(t)
	f.answers["POST https://api.stripe.com/v1/products"] = [2]string{"500", `{"error":"` + testStripeKey + ` boom"}`}
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case activeRulesSQL:
			return "[]", nil
		case pruneWebhookSQL:
			return "", &sdk.HostError{Code: sdk.ErrInternal, Message: "boom ann@example.com"}
		case staleProductsSQL:
			return `[{"id":1,"name":"Sample Pack","kind":"pack","credits":3,"price_cents":10000,"currency":"EUR","applies_to":"all","stripe_price_key":"","active":true}]`, nil
		}
		return "null", nil
	}
	maintain(time.Minute)
	if len(h.logs) != 2 || h.logs[0] != "class-booking prune events failed: internal" {
		t.Fatalf("logs = %v", h.logs)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "boom") || strings.Contains(l, testStripeKey) || strings.Contains(l, "example.com") {
			t.Errorf("log %q holds text it must not", l)
		}
	}
	if len(f.calls) != 1 {
		t.Errorf("%d Stripe calls, want 1 (the failing product create)", len(f.calls))
	}
}

// TestMaintainResyncUnconfiguredSilent: without keys nothing is fetched or
// logged and the products are not even listed.
func TestMaintainResyncUnconfiguredSilent(t *testing.T) {
	h := newFakeHost(t)
	f := useStripe(t)
	h.answer = func(c call) (string, error) {
		if c.sql == activeRulesSQL {
			return "[]", nil
		}
		return "null", nil
	}
	maintain(time.Minute)
	if len(f.calls) != 0 || len(h.logs) != 0 {
		t.Errorf("%d fetches, logs %v", len(f.calls), h.logs)
	}
	for _, c := range h.calls {
		if c.sql == staleProductsSQL {
			t.Error("products listed without keys")
		}
	}
}

func TestMaintainPaySQLShape(t *testing.T) {
	for _, sql := range []string{pruneWebhookSQL, expireCreditsSQL, staleProductsSQL} {
		assertGuardWords(t, sql)
	}
}

// retentionCalls counts the retention statements the fake host saw.
func retentionCalls(h *fakeHost) int {
	n := 0
	for _, c := range h.calls {
		if c.sql == retentionSQL {
			n++
		}
	}
	return n
}

// TestMaintainRetentionStopsOnBudget: retention runs last but for the room block purge, in at most
// retainBatches full batches, and not at all once the budget is spent.
func TestMaintainRetentionStopsOnBudget(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case activeRulesSQL, orphanMembershipsSQL:
			return "[]", nil
		case retentionSQL:
			return `{"done":200,"cancelled":0}`, nil
		}
		return "null", nil
	}
	maintain(time.Minute)
	if n := retentionCalls(h); n != retainBatches {
		t.Errorf("%d retention statements, want %d", n, retainBatches)
	}
	last := h.calls[len(h.calls)-1]
	if last.sql != roomBlocksPurgeSQL || h.calls[len(h.calls)-2].sql != retentionSQL {
		t.Error("retention is not the last step before the room block purge")
	}
	h.calls = nil
	maintain(-time.Second)
	if n := retentionCalls(h); n != 0 {
		t.Errorf("%d retention statements after the budget was spent", n)
	}
}

// TestMaintainSkipsRetentionWhenSettingsFail: no settings, no retention.
func TestMaintainSkipsRetentionWhenSettingsFail(t *testing.T) {
	h := newFakeHost(t)
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	h.answer = func(c call) (string, error) {
		if c.sql == activeRulesSQL || c.sql == orphanMembershipsSQL {
			return "[]", nil
		}
		return "null", nil
	}
	maintain(time.Minute)
	if n := retentionCalls(h); n != 0 {
		t.Errorf("%d retention statements with failing settings", n)
	}
}
