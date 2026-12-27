package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// member answers access.visitor with a member, as a provider that shares identity does.
func member(subject, email, level string, tiers ...string) func() (string, error) {
	if tiers == nil {
		tiers = []string{}
	}
	raw, _ := json.Marshal(sdk.AccessVisitorResult{Level: level, Tiers: tiers, Subject: subject, Email: email})
	return func() (string, error) { return string(raw), nil }
}

func answer(raw string) func() (string, error) {
	return func() (string, error) { return raw, nil }
}

func TestReadVisitor(t *testing.T) {
	long := strings.Repeat("s", 300)
	tiers33 := make([]string, 33)
	for i := range tiers33 {
		tiers33[i] = "t" + strings.Repeat("a", i%3)
	}
	tiersJSON, _ := json.Marshal(tiers33)
	pub := visitor{Level: levelPublic}
	for _, c := range []struct {
		name string
		ans  func() (string, error)
		want visitor
	}{
		{"error", func() (string, error) { return "", errors.New("boom") }, pub},
		{"phase denied", func() (string, error) {
			return "", &sdk.HostError{Code: sdk.ErrPhaseDenied, Message: "no"}
		}, pub},
		{"no grant", nil, pub},
		{"malformed", answer(`{"level":5}`), pub},
		{"unknown level", member("s1", "a@example.test", "gold", "vip"), visitor{Level: levelPublic, Subject: "s1", Email: "a@example.test"}},
		{"33 tiers", answer(`{"level":"members","tiers":` + string(tiersJSON) + `}`), pub},
		{"bad slug dropped", member("", "", "members", "vip", "Bad Slug", "vip", "gold-2"), visitor{Level: levelMembers, Tiers: []string{"vip", "gold-2"}}},
		{"control subject", member("a\nb", "a@example.test", "members"), visitor{Level: levelMembers}},
		{"long subject", member(long, "a@example.test", "members"), visitor{Level: levelMembers}},
		{"bad email", member("s1", "not an email", "paid"), visitor{Level: levelPaid, Subject: "s1"}},
		{"email lower-cased", member("s1", "  Ada@Example.test ", "members"), visitor{Level: levelMembers, Subject: "s1", Email: "ada@example.test"}},
		{"member", member("s1", "a@example.test", "paid", "vip"), visitor{Level: levelPaid, Tiers: []string{"vip"}, Subject: "s1", Email: "a@example.test"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			newFakeHost(t)
			h := withBookHost(t)
			h.visitor = c.ans
			got := readVisitor()
			if got.Level != c.want.Level || got.Subject != c.want.Subject || got.Email != c.want.Email || !slices.Equal(got.Tiers, c.want.Tiers) {
				t.Errorf("visitor = %+v, want %+v", got, c.want)
			}
			if got.identified() != (c.want.Subject != "") {
				t.Errorf("identified = %v", got.identified())
			}
		})
	}
}

func TestReadVisitorPanic(t *testing.T) {
	newFakeHost(t)
	withBookHost(t)
	callHost = func(fn string, args, out any) error { panic("host exploded") }
	if got := readVisitor(); got.Level != levelPublic || got.identified() {
		t.Errorf("visitor = %+v, want public", got)
	}
}

func TestReadVisitorSendsEmptyObject(t *testing.T) {
	newFakeHost(t)
	h := withBookHost(t)
	h.visitor = member("s1", "", "members")
	inner := callHost
	var sent []string
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnAccessVisitor {
			raw, _ := json.Marshal(args)
			sent = append(sent, string(raw))
		}
		return inner(fn, args, out)
	}
	readVisitor()
	if len(sent) != 1 || sent[0] != "{}" {
		t.Errorf("access.visitor args = %v, want one {}", sent)
	}
}

func TestLazyVisitor(t *testing.T) {
	newFakeHost(t)
	h := withBookHost(t)
	calls := 0
	h.visitor = func() (string, error) {
		calls++
		return member("s1", "a@example.test", "members")()
	}
	get := lazyVisitor()
	if calls != 0 {
		t.Fatalf("host called before first use: %d", calls)
	}
	if a, b := get(), get(); a.Subject != "s1" || b.Subject != "s1" || calls != 1 {
		t.Errorf("visitors %+v %+v after %d host calls, want one", a, b, calls)
	}
	// a second request gets its own read
	if lazyVisitor()(); calls != 2 {
		t.Errorf("calls = %d, want 2", calls)
	}
}
