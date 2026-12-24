package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestMaintainPrunes(t *testing.T) {
	h := newFakeHost(t)
	n := 0
	h.answer = func(c call) (string, error) {
		if c.sql == sqlRetainOrders {
			return `{"count":0}`, nil
		}
		if c.sql == sqlCouponsDue {
			return `[]`, nil
		}
		if c.sql == sqlFeedState {
			return freshFeedCell(), nil
		}
		if c.sql == sqlMembersFreshList {
			return `["all"]`, nil
		}
		if c.sql == sqlCollectionsAll {
			return `[]`, nil
		}
		if c.sql != sqlPruneCarts {
			return `{"count":0,"sessions":[]}`, nil
		}
		if n++; n > 12 {
			return `{"rows_affected":3}`, nil
		}
		return `{"rows_affected":200}`, nil
	}
	maintain(maintainBudget)
	if len(h.calls) != 26 {
		t.Fatalf("%d calls, want 13 prune batches, 1 expiry, 1 event queue read, 1 event prune, 1 coupon read, 2 retention statements, 1 limits prune, 1 gift fails prune, 1 recovery prune, 1 import prune, 2 collections statements and 1 feed state read (fresh): full batches go on past any fixed count", len(h.calls))
	}
	for _, c := range h.calls[:13] {
		if c.sql != sqlPruneCarts || len(c.args) != 1 || c.args[0] != stamp(now().Add(-720*time.Hour)) {
			t.Errorf("call = %+v", c)
		}
	}
	if h.calls[0].args[0] != "2026-12-02T12:00:00Z" {
		t.Errorf("cutoff = %v", h.calls[0].args[0])
	}
}

func TestMaintainStopsOnShortBatch(t *testing.T) {
	h := newFakeHost(t)
	rows := []string{`{"rows_affected":200}`, `{"rows_affected":7}`}
	h.answer = func(c call) (string, error) {
		if c.sql == sqlRetainOrders {
			return `{"count":0}`, nil
		}
		if c.sql == sqlCouponsDue {
			return `[]`, nil
		}
		if c.sql == sqlFeedState {
			return freshFeedCell(), nil
		}
		if c.sql == sqlMembersFreshList {
			return `["all"]`, nil
		}
		if c.sql == sqlCollectionsAll {
			return `[]`, nil
		}
		if c.sql != sqlPruneCarts {
			return `{"count":0,"sessions":[]}`, nil
		}
		r := rows[0]
		rows = rows[1:]
		return r, nil
	}
	maintain(maintainBudget)
	if len(h.calls) != 15 { // two prune batches, one expiry, one event queue read, one event prune, one coupon read, two retention statements, one limits prune, one gift fails prune, one recovery prune, one import prune, two collections statements, one feed state read (fresh)
		t.Errorf("%d calls, want 15", len(h.calls))
	}
}

func TestPruneStopsWhenOver(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"rows_affected":200}`, nil }
	checks := 0
	err := pruneCarts(func() bool { checks++; return checks > 2 })
	if err != nil || len(h.calls) != 2 {
		t.Errorf("%d batches, err %v; want 2 batches", len(h.calls), err)
	}
}

func TestMaintainFailOpen(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
	}
	maintain(maintainBudget) // must not panic or fail
	if len(h.calls) != 12 {
		t.Errorf("%d calls after an error, want prune, expiry, events, event prune, coupons, retention, limits, gift fails, recovery, import prune, collections, feed", len(h.calls))
	}
	if len(h.logs) != 12 || !strings.Contains(h.logs[0], sdk.ErrUnavailable) || strings.Contains(h.logs[0], "secret") {
		t.Errorf("logs = %v", h.logs)
	}
	h.answer = func(c call) (string, error) { return "", errors.New("plain") }
	h.logs = nil
	maintain(maintainBudget)
	if len(h.logs) != 12 || !strings.HasSuffix(h.logs[0], ": error") {
		t.Errorf("logs = %v", h.logs)
	}
}

// expiryHost answers prune with a short batch and expiry with the batches in
// order; a Stripe call answers 200 or, for the ids in refuse, 402.
func expiryHost(t *testing.T, batches []string, refuse map[string]bool) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testHookKey + `"}`
	h.answer = func(c call) (string, error) {
		if c.sql == sqlPruneCarts {
			return `{"rows_affected":0}`, nil
		}
		if c.sql == sqlRetainOrders || c.sql == sqlRetainStaffCards {
			return `{"count":0}`, nil
		}
		if c.sql == sqlCouponsDue || c.sql == sqlPendingEvents {
			return `[]`, nil
		}
		if c.sql == sqlPruneEvents || c.sql == sqlPruneLimits || c.sql == sqlPruneGiftFails || c.sql == sqlPruneRecovery || c.sql == sqlImportPrune {
			return `{"rows_affected":0}`, nil
		}
		if c.sql == sqlFeedState {
			return freshFeedCell(), nil
		}
		if c.sql == sqlMembersFreshList {
			return `["all"]`, nil
		}
		if c.sql == sqlCollectionsAll {
			return `[]`, nil
		}
		b := batches[0]
		batches = batches[1:]
		return b, nil
	}
	h.fetch = func(a map[string]any) (string, error) {
		u, _ := a["url"].(string)
		for id := range refuse {
			if strings.Contains(u, id) {
				return `{"status":402,"body":"{}"}`, nil
			}
		}
		return `{"status":200,"body":"{}"}`, nil
	}
	return h
}

func expireCalls(h *fakeHost) (n int) {
	for _, c := range h.calls {
		if c.sql == expireStmt {
			n++
		}
	}
	return
}

func TestMaintainExpiresWithNow(t *testing.T) {
	h := expiryHost(t, []string{`{"count":1,"sessions":["cs_test_a"]}`}, nil)
	maintain(maintainBudget)
	var got *call
	for i := range h.calls {
		if h.calls[i].sql == expireStmt {
			got = &h.calls[i]
		}
	}
	if got == nil || len(got.args) != 2 || got.args[0] != stamp(now()) || got.args[1] != float64(50) && got.args[1] != 50 {
		t.Fatalf("expire call = %+v", got)
	}
	if len(h.fetches) != 1 || !strings.HasSuffix(h.fetches[0]["url"].(string), "/v1/checkout/sessions/cs_test_a/expire") {
		t.Errorf("fetches = %v", h.fetches)
	}
}

func TestMaintainExpiryStopsOnShortBatch(t *testing.T) {
	full := `{"count":50,"sessions":[]}`
	h := expiryHost(t, []string{full, full, `{"count":2,"sessions":["cs_test_a","cs_test_b"]}`}, nil)
	maintain(maintainBudget)
	if n := expireCalls(h); n != 3 {
		t.Errorf("%d expiry batches, want 3", n)
	}
	if len(h.fetches) != 2 {
		t.Errorf("%d sessions closed, want 2", len(h.fetches))
	}
}

func TestExpiryStopsWhenOver(t *testing.T) {
	full := `{"count":50,"sessions":[]}`
	h := expiryHost(t, []string{full, full, full, full}, nil)
	checks := 0
	if err := expireLapsed(func() bool { checks++; return checks > 2 }); err != nil {
		t.Fatal(err)
	}
	if n := expireCalls(h); n != 2 {
		t.Errorf("%d batches, want 2", n)
	}
}

func TestMaintainStripeFailureKeepsGoing(t *testing.T) {
	h := expiryHost(t, []string{`{"count":50,"sessions":["cs_test_a","cs_test_b"]}`, `{"count":0,"sessions":[]}`}, map[string]bool{"cs_test_a": true})
	maintain(maintainBudget)
	if len(h.fetches) != 2 || expireCalls(h) != 2 {
		t.Errorf("%d fetches, %d batches; a refused session must not stop the run", len(h.fetches), expireCalls(h))
	}
	if len(h.logs) != 1 || strings.Contains(h.logs[0], "cs_test") || strings.Contains(h.logs[0], testStripeKey) {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestMaintainPruneRunsWhenExpiryFails(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == expireStmt {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return `{"rows_affected":0}`, nil
	}
	maintain(maintainBudget)
	if len(h.calls) < 2 || h.calls[0].sql != sqlPruneCarts {
		t.Errorf("calls = %+v", h.calls)
	}
}

// couponHost answers the coupon read with orders and each coupon delete with
// the status chosen by id (200 when absent).
func couponHost(t *testing.T, due string, status map[string]int) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testHookKey + `"}`
	h.answer = func(c call) (string, error) {
		if c.sql == sqlCouponsDue {
			return due, nil
		}
		return `{"rows_affected":1}`, nil
	}
	h.fetch = func(a map[string]any) (string, error) {
		u, _ := a["url"].(string)
		for id, st := range status {
			if strings.HasSuffix(u, id) {
				return `{"status":` + strconv.Itoa(st) + `,"body":"{}"}`, nil
			}
		}
		return `{"status":200,"body":"{}"}`, nil
	}
	return h
}

func doneCalls(h *fakeHost) (n int) {
	for _, c := range h.calls {
		if c.sql == sqlCouponDone {
			n++
		}
	}
	return
}

// A completed order with two attempts loses both coupons; a missing coupon
// (404) counts as gone.
func TestCleanCouponsDeletesEveryAttempt(t *testing.T) {
	h := couponHost(t, `[{"id":7,"token":"`+testToken+`","attempt":2}]`, map[string]int{"cart-" + testToken + "-1": 404})
	if err := cleanCoupons(func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	if len(h.fetches) != 2 || h.fetches[0]["method"] != "DELETE" ||
		h.fetches[0]["url"] != "https://api.stripe.com/v1/coupons/cart-"+testToken+"-2" || h.fetches[1]["url"] != "https://api.stripe.com/v1/coupons/cart-"+testToken+"-1" {
		t.Fatalf("fetches = %v", h.fetches)
	}
	if doneCalls(h) != 1 {
		t.Errorf("%d done updates, want 1", doneCalls(h))
	}
}

// A refusal or an outage keeps the order open for the next run, tells nothing
// but the step to the log, and the next order is still tried.
func TestCleanCouponsFailureStaysOpen(t *testing.T) {
	other := strings.Repeat("b", 32)
	h := couponHost(t, `[{"id":7,"token":"`+testToken+`","attempt":1},{"id":8,"token":"`+other+`","attempt":1}]`, map[string]int{"cart-" + testToken + "-1": 500})
	err := cleanCoupons(func() bool { return false })
	if !errors.Is(err, errProviderDown) {
		t.Errorf("err = %v, want the provider outage", err)
	}
	if len(h.fetches) != 2 || doneCalls(h) != 1 {
		t.Errorf("%d fetches, %d done; the second order must still be cleaned", len(h.fetches), doneCalls(h))
	}
	h = couponHost(t, `[{"id":7,"token":"`+testToken+`","attempt":1}]`, map[string]int{"cart-" + testToken + "-1": 402})
	h.answer = func(c call) (string, error) {
		if c.sql == sqlCouponsDue {
			return `[{"id":7,"token":"` + testToken + `","attempt":1}]`, nil
		}
		return `{"rows_affected":1}`, nil
	}
	maintainOnlyCoupons := cleanCoupons(func() bool { return false })
	if !errors.Is(maintainOnlyCoupons, errProviderRefused) || doneCalls(h) != 0 {
		t.Errorf("refused: %v, %d done", maintainOnlyCoupons, doneCalls(h))
	}
	logStep("coupons", maintainOnlyCoupons)
	for _, l := range h.logs {
		if strings.Contains(l, testToken) || strings.Contains(l, testStripeKey) {
			t.Errorf("log leaks: %s", l)
		}
	}
}

// The read leaves out held orders: only pending+held ones are excluded, and
// only open ones are read.
func TestCouponsDueStatement(t *testing.T) {
	for _, want := range []string{"coupon_state = 'open'", "NOT (status = 'pending' AND hold_state = 'held')"} {
		if !strings.Contains(sqlCouponsDue, want) {
			t.Errorf("statement lacks %q", want)
		}
	}
	assertGuardWords(t, sqlCouponsDue)
	assertGuardWords(t, sqlCouponDone)
}

func TestCleanCouponsStopsWhenOver(t *testing.T) {
	h := couponHost(t, `[{"id":7,"token":"`+testToken+`","attempt":1},{"id":8,"token":"`+strings.Repeat("c", 32)+`","attempt":1}]`, nil)
	checks := 0
	if err := cleanCoupons(func() bool { checks++; return checks > 2 }); err != nil {
		t.Fatal(err)
	}
	if len(h.fetches) != 1 {
		t.Errorf("%d deletes after the budget, want 1", len(h.fetches))
	}
}

func TestStripeDeleteCouponStatuses(t *testing.T) {
	for status, want := range map[int]error{200: nil, 404: nil, 429: errProviderDown, 503: errProviderDown, 402: errProviderRefused, 400: errProviderRefused} {
		h := newFakeHost(t)
		h.fetch = func(map[string]any) (string, error) {
			return `{"status":` + strconv.Itoa(status) + `,"body":"{}"}`, nil
		}
		err := stripeDeleteCoupon(testFlow(), "cart-"+testToken+"-1", deadline{})
		if !errors.Is(err, want) || (want == nil && err != nil) {
			t.Errorf("status %d: err = %v, want %v", status, err, want)
		}
		if hd := h.fetches[0]["headers"].(map[string]string); hd["Authorization"] != "Bearer "+testStripeKey {
			t.Errorf("status %d: headers = %v", status, hd)
		}
	}
	if err := stripeDeleteCoupon(testFlow(), "../x", deadline{}); !errors.Is(err, errProviderRefused) {
		t.Errorf("bad id: %v", err)
	}
}

func TestPruneRecoveryStatement(t *testing.T) {
	h := newFakeHost(t)
	if err := pruneRecovery(); err != nil || len(h.calls) != 1 || h.calls[0].sql != sqlPruneRecovery || h.calls[0].args[0] != stamp(now()) {
		t.Fatalf("calls = %+v, err %v", h.calls, err)
	}
	assertGuardWords(t, sqlPruneRecovery)
	for _, want := range []string{"interval '12 months'", "interval '7 days'", "interval '1 day'", "DELETE FROM reminders", "DELETE FROM stock_alerts"} {
		if !strings.Contains(sqlPruneRecovery, want) {
			t.Errorf("statement lacks %q", want)
		}
	}
}

// freshFeedCell is the feed state of a stored feed that needs no rebuild.
func freshFeedCell() string {
	f, _ := readFlow()
	return fmt.Sprintf(`{"build":1,"key":%q,"fresh":true}`, feedSettingsKey(f))
}

// A stale stored feed is rebuilt by the cron with one walk and one flip; a
// feed that is off or fresh costs no walk.
func TestMaintainBuildsStaleFeed(t *testing.T) {
	h, st := feedHostStore(t, feedFixtures())
	st.build, st.stale, st.key = 4, true, "other"
	if err := refreshFeed(never); err != nil {
		t.Fatal(err)
	}
	if h.listCalls != 1 || st.flips != 1 || st.build != 5 || st.stale || st.claimed || st.nparts != 1 {
		t.Errorf("walks %d, flips %d, build %d, stale %t, claimed %t", h.listCalls, st.flips, st.build, st.stale, st.claimed)
	}
	h.listCalls = 0
	if err := refreshFeed(never); err != nil || h.listCalls != 0 || st.flips != 1 {
		t.Errorf("a fresh feed was walked: %v, walks %d", err, h.listCalls)
	}
	st.stale, st.claimed = true, true
	if err := refreshFeed(never); err != nil || h.listCalls != 0 {
		t.Errorf("a lost claim walked: %v", err)
	}
	st.claimed = false
	over := true
	if err := refreshFeed(func() bool { return over }); err != nil || h.listCalls != 0 || st.claimed {
		t.Errorf("an over budget run claimed: %v", err)
	}
	h.settings = `{"feed_enabled":false}`
	n := len(h.calls)
	if err := refreshFeed(never); err != nil || len(h.calls) != n {
		t.Errorf("a disabled feed made calls: %v", err)
	}
	h.settings = "{}"
	h.list = nil
	if err := refreshFeed(never); err == nil || st.releases != 1 || st.claimed {
		t.Errorf("a failed build: err %v, releases %d", err, st.releases)
	}
}

func TestMaintainDrainsAndPrunesEvents(t *testing.T) {
	h := eventsHost(t, pendingRows(20), false)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlPruneCarts:
			return `{"rows_affected":0}`, nil
		case sqlRetainOrders:
			return `{"count":0}`, nil
		case sqlCouponsDue, sqlCollectionsAll:
			return `[]`, nil
		case sqlFeedState:
			return freshFeedCell(), nil
		case sqlMembersFreshList:
			return `["all"]`, nil
		}
		return inner(c)
	}
	maintain(maintainBudget)
	if len(h.emits) != drainCron {
		t.Fatalf("%d emits, want %d", len(h.emits), drainCron)
	}
	prunes := h.execArgs(sqlPruneEvents)
	if len(prunes) != 1 || prunes[0][0] != stamp(now()) {
		t.Fatalf("prune calls %v", prunes)
	}
}

// The drain is the last step: a call that fails after it would lose emits whose
// rows are already marked sent.
func TestMaintainDrainsLast(t *testing.T) {
	h := eventsHost(t, pendingRows(2), false)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlPruneCarts:
			return `{"rows_affected":0}`, nil
		case sqlRetainOrders:
			return `{"count":0}`, nil
		case sqlCouponsDue, sqlCollectionsAll:
			return `[]`, nil
		case sqlFeedState:
			return freshFeedCell(), nil
		case sqlMembersFreshList:
			return `["all"]`, nil
		}
		return inner(c)
	}
	maintain(maintainBudget)
	if len(h.emits) != 2 {
		t.Fatalf("%d emits, want 2", len(h.emits))
	}
	if last := h.calls[len(h.calls)-1].sql; last != sqlMarkEmitted {
		t.Errorf("the last statement is %q, want the mark of the drain", last)
	}
}
