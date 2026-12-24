package main

import (
	"testing"
	"time"
)

// A stale stored feed is rebuilt by the refresh cron with one walk and one flip; a
// feed that is off or fresh costs no walk.
func TestRefreshBuildsStaleFeed(t *testing.T) {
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

// The feed is built before the collection rows.
func TestRefreshFeedFirstThenCollections(t *testing.T) {
	h, st := feedHostStore(t, feedFixtures())
	st.build, st.stale, st.key = 4, true, "other"
	h.list = pagedList(productFixtures(5), 100)
	stock := st.stock
	st.stock = func(c call) (string, error) {
		switch c.sql {
		case sqlMembersBegin:
			return `{}`, nil
		case sqlMembersFreshList:
			return `[]`, nil
		case sqlCollectionsAll:
			return `[]`, nil
		case sqlMembersUpsert:
			return `null`, nil
		case sqlStockMany:
			return stock(c)
		}
		return `null`, nil
	}
	refresh(refreshBudget)
	flip, upsert := -1, -1
	for i, c := range h.calls {
		switch {
		case c.sql == sqlFeedFlip && flip < 0:
			flip = i
		case c.sql == sqlMembersUpsert && upsert < 0:
			upsert = i
		}
	}
	if st.flips != 1 || h.statements(sqlMembersUpsert) != 1 || flip < 0 || upsert < flip {
		t.Errorf("flips %d, upserts %d, flip at %d, upsert at %d", st.flips, h.statements(sqlMembersUpsert), flip, upsert)
	}
}

// A feed build that overruns its share of the budget does not keep the
// collection rows from being built in the same run.
func TestRefreshFeedOverrunLeavesTimeForCollections(t *testing.T) {
	h, st := feedHostStore(t, feedFixtures())
	st.build, st.stale, st.key = 4, true, "other"
	stock := st.stock
	st.stock = func(c call) (string, error) {
		switch c.sql {
		case sqlMembersBegin:
			return `{}`, nil
		case sqlMembersFreshList, sqlCollectionsAll:
			return `[]`, nil
		case sqlMembersUpsert:
			return `null`, nil
		case sqlStockMany:
			return stock(c)
		}
		return `null`, nil
	}
	clock := time.Unix(1_700_000_000, 0)
	old := now
	now = func() time.Time { return clock }
	t.Cleanup(func() { now = old })
	list := pagedList(productFixtures(5), 100)
	first := true
	h.list = func(args map[string]any) (string, error) {
		if first {
			first = false
			clock = clock.Add(refreshBudget/feedShare + time.Second)
		}
		return list(args)
	}
	refresh(refreshBudget)
	if st.flips != 0 || h.statements(sqlMembersUpsert) != 1 {
		t.Errorf("flips %d, upserts %d", st.flips, h.statements(sqlMembersUpsert))
	}
}
