package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func monthsAgo(n int) time.Time { return t0.AddDate(0, -n, 0) }

// addMember puts a member with one row in every child table.
func addMember(m *model, id int64, status string, lastActive, created time.Time) {
	m.members = append(m.members, &memberRow{ID: id, Email: "m" + string(rune('0'+id)) + "@example.com", Status: status, LastActive: lastActive, Created: created})
	m.consents = append(m.consents, &consentRow{MemberID: id, Kind: "signup"})
	m.tokens = append(m.tokens, &tokenRecord{Hash: strings.Repeat(string(rune('a'+id)), 64), MemberID: id, Created: t0})
	m.sessions = append(m.sessions, &sessionRecord{Hash: strings.Repeat(string(rune('A'+id)), 64), MemberID: id, Created: t0, Expires: t0.Add(time.Hour)})
	m.saved = append(m.saved, &savedRow{MemberID: id, EntityID: "p1"})
	m.events = append(m.events, &eventRow{MemberID: id, Kind: "signup"})
}

func memberIDs(m *model) map[int64]bool {
	out := map[int64]bool{}
	for _, r := range m.members {
		out[r.ID] = true
	}
	return out
}

// TestPruneUnsubscribedAndEnded: an active member who unsubscribed by the link,
// or whose paid plan ended, and who is on no list is pruned after the retention
// period. The status is never changed, and a reader still on a list is kept.
func TestPruneUnsubscribedAndEnded(t *testing.T) {
	unsub := func(m *model, id int64) {
		m.events = append(m.events, &eventRow{MemberID: id, Kind: "prefs", Ref: "unsubscribe"})
	}
	t.Run("site with a list", func(t *testing.T) {
		_, m := site(t)
		m.segments = []*segmentRow{{ID: 1, Kind: "list", Slug: "news"}}
		addMember(m, 1, "active", monthsAgo(25), monthsAgo(30))
		unsub(m, 1)
		addMember(m, 2, "active", monthsAgo(23), monthsAgo(30))
		unsub(m, 2)
		addMember(m, 3, "active", monthsAgo(25), monthsAgo(30))
		unsub(m, 3)
		m.memberSegs[[2]int64{3, 1}] = true
		addMember(m, 4, "active", monthsAgo(25), monthsAgo(30))
		m.plans[4] = planState{Status: "canceled"}
		addMember(m, 5, "active", monthsAgo(25), monthsAgo(30))
		m.plans[5] = planState{Status: "canceled"}
		m.memberSegs[[2]int64{5, 1}] = true
		addMember(m, 6, "active", monthsAgo(25), monthsAgo(30))
		end := monthsAgo(1)
		m.plans[6] = planState{Status: "canceled", PeriodEnd: &end}
		addMember(m, 7, "active", monthsAgo(30), monthsAgo(30))
		if err := onPrune(sdk.CronEvent{}); err != nil {
			t.Fatal(err)
		}
		got := memberIDs(m)
		if got[1] || got[4] || !got[2] || !got[3] || !got[5] || !got[6] || !got[7] || len(got) != 5 {
			t.Fatalf("members left %v", got)
		}
		for _, r := range m.members {
			if r.Status != "active" {
				t.Errorf("member %d is %s", r.ID, r.Status)
			}
		}
	})
	t.Run("site without lists", func(t *testing.T) {
		_, m := site(t)
		addMember(m, 1, "active", monthsAgo(25), monthsAgo(30))
		m.plans[1] = planState{Status: "canceled"}
		addMember(m, 2, "active", monthsAgo(25), monthsAgo(30))
		unsub(m, 2)
		if err := onPrune(sdk.CronEvent{}); err != nil {
			t.Fatal(err)
		}
		if got := memberIDs(m); !got[1] || got[2] || len(got) != 1 {
			t.Fatalf("members left %v", got)
		}
	})
}

func TestPrune(t *testing.T) {
	h, m := site(t)
	addMember(m, 1, "unsubscribed", monthsAgo(25), monthsAgo(30))
	addMember(m, 2, "lapsed", monthsAgo(25), monthsAgo(30))
	addMember(m, 3, "unsubscribed", monthsAgo(23), monthsAgo(30))
	addMember(m, 4, "active", monthsAgo(30), monthsAgo(30))
	addMember(m, 5, "pending", t0, t0.Add(-31*24*time.Hour))
	addMember(m, 6, "pending", t0, t0.Add(-29*24*time.Hour))
	m.tokens = append(m.tokens,
		&tokenRecord{Hash: strings.Repeat("t", 64), MemberID: 3, Created: t0.Add(-16 * time.Minute)},
		&tokenRecord{Hash: strings.Repeat("u", 64), MemberID: 3, Created: t0.Add(-14 * time.Minute)})
	m.sessions = append(m.sessions,
		&sessionRecord{Hash: strings.Repeat("x", 64), MemberID: 3, Created: monthsAgo(2), Expires: t0.Add(-time.Minute)},
		&sessionRecord{Hash: strings.Repeat("y", 64), MemberID: 3, Created: t0, Expires: t0.Add(time.Minute)})

	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	got := memberIDs(m)
	if got[1] || got[2] || got[5] || !got[3] || !got[4] || !got[6] || len(got) != 3 {
		t.Fatalf("members left %v", got)
	}
	for _, id := range []int64{1, 2, 5} {
		for _, c := range m.consents {
			if c.MemberID == id {
				t.Errorf("consent of %d kept", id)
			}
		}
		for _, s := range m.sessions {
			if s.MemberID == id {
				t.Errorf("session of %d kept", id)
			}
		}
		for _, s := range m.saved {
			if s.MemberID == id {
				t.Errorf("saved of %d kept", id)
			}
		}
		for _, e := range m.events {
			if e.MemberID == id {
				t.Errorf("event of %d kept", id)
			}
		}
		for _, tk := range m.tokens {
			if tk.MemberID == id {
				t.Errorf("token of %d kept", id)
			}
		}
	}
	// Member 3: the 16 minute old token and the expired session went, the rest stayed.
	var tokens, sessions []string
	for _, tk := range m.tokens {
		if tk.MemberID == 3 {
			tokens = append(tokens, tk.Hash[:1])
		}
	}
	for _, s := range m.sessions {
		if s.MemberID == 3 {
			sessions = append(sessions, s.Hash[:1])
		}
	}
	if strings.Join(tokens, "") != "du" || strings.Join(sessions, "") != "Dy" {
		t.Fatalf("tokens %v sessions %v", tokens, sessions)
	}
	assertNoSecrets(t, h.logs)
}

func TestPruneRetentionSetting(t *testing.T) {
	h, m := site(t)
	h.settings = `{"retention_months":6}`
	addMember(m, 1, "unsubscribed", monthsAgo(7), monthsAgo(30))
	addMember(m, 2, "unsubscribed", monthsAgo(5), monthsAgo(30))
	_ = onPrune(sdk.CronEvent{})
	if got := memberIDs(m); got[1] || !got[2] {
		t.Fatalf("members left %v", got)
	}
}

func TestPruneSettingsErrorSkipsMembers(t *testing.T) {
	h, m := site(t)
	h.hostErr[sdk.FnSettingsGet] = &sdk.HostError{Code: sdk.ErrInternal, Message: "boom ada@example.com"}
	addMember(m, 1, "unsubscribed", monthsAgo(30), monthsAgo(30))
	addMember(m, 2, "pending", t0, monthsAgo(3))
	m.tokens = append(m.tokens, &tokenRecord{Hash: strings.Repeat("t", 64), MemberID: 1, Created: monthsAgo(1)})
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if got := memberIDs(m); !got[1] || !got[2] {
		t.Fatalf("a member went without settings: %v", got)
	}
	for _, tk := range m.tokens {
		if tk.Hash[:1] == "t" {
			t.Fatal("old token kept")
		}
	}
	if len(h.logs) != 1 || !strings.HasPrefix(h.logs[0], "prune: settings") {
		t.Fatalf("logs %v", h.logs)
	}
	assertNoSecrets(t, h.logs)
}

func TestPruneDatabaseError(t *testing.T) {
	h, m := site(t)
	addMember(m, 1, "unsubscribed", monthsAgo(30), monthsAgo(30))
	h.hostErr[sdk.FnDBExec] = &sdk.HostError{Code: sdk.ErrInternal, Message: "row ada@example.com"}
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if n := len(h.callsOf(sdk.FnDBExec)); n != 12 {
		t.Fatalf("%d statements", n)
	}
	if len(h.logs) != 12 {
		t.Fatalf("logs %v", h.logs)
	}
	assertNoSecrets(t, h.logs)
}

func TestPruneBatchesAreBounded(t *testing.T) {
	h, _ := site(t)
	clock := useClock(t, t0)
	steps := 0
	for _, q := range []string{sqlPruneMembers, sqlPrunePending, sqlPruneTokens, sqlPruneClaims, sqlPruneSessions, sqlPruneStripeEvents, sqlPruneCounters, sqlPruneSends, sqlPruneHookEvents, sqlPruneImportRows, sqlPruneImportRuns, sqlPruneSnapshots} {
		steps++
		h.db[q] = func(a []any) (string, int64, error) {
			*clock = clock.Add(500 * time.Millisecond)
			return "null", pruneBatch, nil
		}
	}
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	// One deadline for the run: it ends within one batch of it, whatever the
	// number of steps, and every step got a turn.
	if over := clock.Sub(t0) - pruneBudget; over < 0 || over > 500*time.Millisecond {
		t.Fatalf("run took %v, budget %v", clock.Sub(t0), pruneBudget)
	}
	seen := map[string]bool{}
	for _, c := range h.callsOf(sdk.FnDBExec) {
		seen[c.sql] = true
		if c.args[1] != float64(pruneBatch) {
			t.Fatalf("batch %v", c.args[1])
		}
	}
	if len(seen) != steps {
		t.Fatalf("%d of %d steps ran", len(seen), steps)
	}
}

// Slow batches in the first steps leave the later ones less time; the run never
// starts a batch after the run deadline.
func TestPruneDeadlineIsForTheWholeRun(t *testing.T) {
	h, _ := site(t)
	clock := useClock(t, t0)
	var last time.Time
	for _, q := range []string{sqlPruneMembers, sqlPrunePending, sqlPruneTokens, sqlPruneClaims, sqlPruneSessions, sqlPruneStripeEvents, sqlPruneCounters, sqlPruneSends, sqlPruneHookEvents, sqlPruneImportRows, sqlPruneImportRuns, sqlPruneSnapshots} {
		h.db[q] = func(a []any) (string, int64, error) {
			last = *clock
			*clock = clock.Add(2 * time.Second)
			return "null", pruneBatch, nil
		}
	}
	_ = onPrune(sdk.CronEvent{})
	if !last.Before(t0.Add(pruneBudget)) {
		t.Fatalf("a batch started at %v, after the run deadline", last.Sub(t0))
	}
	if total := clock.Sub(t0); total > pruneBudget+2*time.Second {
		t.Fatalf("run took %v", total)
	}
}

func TestPruneDrainsManyBatches(t *testing.T) {
	h, m := site(t)
	h.usePruneModel(m)
	total := 2*pruneBatch + 500
	for i := 0; i < total; i++ {
		m.tokens = append(m.tokens, &tokenRecord{Hash: fmt.Sprintf("%064d", i), MemberID: 1, Created: monthsAgo(1)})
	}
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(m.tokens) != 0 {
		t.Fatalf("%d expired tokens left after one run", len(m.tokens))
	}
}

func TestPruneDropsPastCounters(t *testing.T) {
	h, m := site(t)
	h.usePruneModel(m)
	hour := t0.Truncate(time.Hour)
	past, cur := timeArg(hour.Add(-time.Hour)), timeArg(hour)
	m.counters[[2]string{"new", past}] = 7
	m.counters[[2]string{"a:x", past}] = 2
	m.counters[[2]string{"new", cur}] = 3
	if err := onPrune(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(m.counters) != 1 || m.counters[[2]string{"new", cur}] != 3 {
		t.Fatalf("counters left %v", m.counters)
	}
}
