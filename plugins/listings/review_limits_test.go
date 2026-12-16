package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// limitCalls lists "kind:max" of every lst_review_limits statement, in order.
func limitCalls(h *fakeHost) []string {
	var out []string
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "lst_review_limits") {
			out = append(out, fmt.Sprintf("%v:%v", c.args[1], c.args[2]))
		}
	}
	return out
}

func TestReviewLimitsBuckets(t *testing.T) {
	h := newFakeHost(t)
	key := []byte("k")
	s := defaultSettings()
	s.ReviewsPerVisitorDay = 4
	under, err := reviewLimits(key, sdk.HTTPRequest{AddrKey: "a1", NetKey: "n1"}, "sam@example.com", "e1", s)
	if err != nil || !under {
		t.Fatalf("under = %v, err = %v", under, err)
	}
	if got, want := limitCalls(h), []string{"email:3", "entry:20", "addr:4", "net:20"}; !slices.Equal(got, want) {
		t.Errorf("buckets = %v, want %v", got, want)
	}
}

func TestReviewLimitsNoKeysAddsGlobal(t *testing.T) {
	h := newFakeHost(t)
	under, err := reviewLimits([]byte("k"), sdk.HTTPRequest{}, "sam@example.com", "e1", defaultSettings())
	if err != nil || !under {
		t.Fatalf("under = %v, err = %v", under, err)
	}
	if got, want := limitCalls(h), []string{"email:3", "entry:20", "glob:300"}; !slices.Equal(got, want) {
		t.Errorf("buckets = %v, want %v", got, want)
	}
}

func TestReviewLimitsStoreOnlyHashes(t *testing.T) {
	h := newFakeHost(t)
	reviewLimits([]byte("k"), sdk.HTTPRequest{AddrKey: "addr-secret"}, "sam@example.com", "e1", defaultSettings())
	for _, c := range h.dbCalls() {
		for _, a := range c.args {
			if v, _ := a.(string); strings.Contains(v, "sam@example.com") || strings.Contains(v, "addr-secret") {
				t.Errorf("raw value in %v", c.args)
			}
		}
	}
}

func TestReviewLimitSpentStopsAndHostErrorFails(t *testing.T) {
	newFakeHost(t)
	inner := callHost
	counted := 0
	callHost = func(fn string, args, out any) error {
		if a, _ := args.(map[string]any); fn == sdk.FnDBExec && strings.Contains(a["sql"].(string), "lst_review_limits") {
			counted++
			return jsonInto(`{"rows_affected":0}`, out)
		}
		return inner(fn, args, out)
	}
	under, err := reviewLimits([]byte("k"), sdk.HTTPRequest{AddrKey: "a"}, "sam@example.com", "e1", defaultSettings())
	if under || err != nil {
		t.Errorf("spent: under = %v, err = %v", under, err)
	}
	if counted != 1 {
		t.Errorf("counted %d limits, want a stop at the first spent one", counted)
	}
	callHost = func(fn string, args, out any) error {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
	}
	t.Cleanup(func() { callHost = inner })
	if under, err := reportLimits([]byte("k"), sdk.HTTPRequest{}, "sam@example.com"); under || err == nil {
		t.Errorf("host error: under = %v, err = %v", under, err)
	}
}

func TestReportLimitsBuckets(t *testing.T) {
	h := newFakeHost(t)
	if under, err := reportLimits([]byte("k"), sdk.HTTPRequest{AddrKey: "a1"}, "sam@example.com"); !under || err != nil {
		t.Fatalf("under = %v, err = %v", under, err)
	}
	if got, want := limitCalls(h), []string{"report:10", "report:10"}; !slices.Equal(got, want) {
		t.Errorf("buckets = %v, want %v", got, want)
	}
	for _, c := range h.dbCalls() {
		assertGuardWords(t, c.sql)
	}
}
