package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func upserts(h *fakeHost) (n int, slugs []string) {
	for _, c := range h.calls {
		if c.sql == sqlMembersUpsert {
			n++
			slugs = append(slugs, c.args[0].(string))
		}
	}
	return n, slugs
}

func twoCollections() []collection {
	return []collection{
		{Slug: "everything", Kind: kindRules, Match: matchAll, Rules: []collectionRule{}},
		{Slug: "cheap", Kind: kindRules, Match: matchAll, Rules: []collectionRule{{Field: rulePrice, Max: 1500}}},
		{Slug: "picks", Kind: kindManual, Match: matchAll, EntryIDs: []string{"p003", "gone", "p001"}},
	}
}

func TestRefreshOneWalkForMany(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(30), 100)
	if err := refreshCollections(twoCollections(), "EUR", now(), nil); err != nil {
		t.Fatal(err)
	}
	if h.listCalls != 1 {
		t.Errorf("list calls = %d, want one walk", h.listCalls)
	}
	if n, slugs := upserts(h); n != 3 || strings.Join(slugs, ",") != "everything,cheap,picks" {
		t.Errorf("upserts = %d %v", n, slugs)
	}
	var items []memberSummary
	for _, c := range h.calls {
		if c.sql == sqlMembersUpsert && c.args[0] == "everything" {
			if err := json.Unmarshal([]byte(c.args[1].(string)), &items); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(items) != 30 || items[0].ID != "p001" || items[0].Price != 1400 {
		t.Errorf("everything holds %d items, first %+v", len(items), items[0])
	}
}

func TestRefresh1000Products(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(1000), 100)
	start := time.Now()
	if err := refreshCollections([]collection{twoCollections()[0]}, "EUR", now(), nil); err != nil {
		t.Fatal(err)
	}
	if h.listCalls > 10 || len(h.variantCalls) > 10 {
		t.Errorf("list calls %d, variant statements %d", h.listCalls, len(h.variantCalls))
	}
	if n, _ := upserts(h); n != 1 {
		t.Errorf("cache writes = %d", n)
	}
	if len(h.calls) != 2 || h.entityCalls != 0 {
		t.Errorf("other statements %d, entities.get %d", len(h.calls), h.entityCalls)
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("native time %v", d)
	}
}

// membersHost answers the cache statements: row is the sqlMembersRead answer
// and claimed whether sqlMembersClaim wins.
func membersHost(t *testing.T, row string, claimed bool) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlMembersRead:
			return row, nil
		case sqlMembersVersion:
			if row == "null" {
				return "null", nil
			}
			return `"v1"`, nil
		case sqlMembersClaim:
			return fmt.Sprintf(`{"claimed":%v}`, claimed), nil
		}
		return "null", nil
	}
	h.list = pagedList(productFixtures(3), 100)
	return h
}

func TestMembersStaleRowServedAsIs(t *testing.T) {
	h := membersHost(t, `{"items":[{"id":"old"}],"fresh":false}`, true)
	items, err := membersFor(collection{Slug: "everything", Kind: kindRules, Match: matchAll}, "EUR")
	if err != nil || len(items) != 1 || items[0].ID != "old" {
		t.Fatalf("items %+v err %v", items, err)
	}
	if n, _ := upserts(h); n != 0 || h.listCalls != 0 || statementsRun(h, sqlMembersClaim) != 0 {
		t.Errorf("a view refreshed a stale row: %d writes, %d walks", n, h.listCalls)
	}
}

func TestMembersMissingRowWalksOnceWithClaim(t *testing.T) {
	h := membersHost(t, "null", true)
	items, err := membersFor(collection{Slug: "everything", Kind: kindRules, Match: matchAll}, "EUR")
	if err != nil || len(items) != 3 {
		t.Fatalf("items %d err %v", len(items), err)
	}
	if n, _ := upserts(h); n != 1 || h.listCalls != 1 {
		t.Errorf("writes %d walks %d", n, h.listCalls)
	}
}

func TestMembersMissingRowWithoutClaimDoesNotWalk(t *testing.T) {
	h := membersHost(t, "null", false)
	if _, err := membersFor(collection{Slug: "everything"}, "EUR"); !errors.Is(err, errCollectionPending) {
		t.Errorf("err = %v, want pending", err)
	}
	if n, _ := upserts(h); n != 0 || h.listCalls != 0 {
		t.Errorf("a request without the claim walked: %d writes, %d walks", n, h.listCalls)
	}
}

func TestMembersWalkGivesUpOverBudget(t *testing.T) {
	h := membersHost(t, "null", true)
	h.list = pagedList(productFixtures(300), 100)
	clock := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { clock = clock.Add(100 * time.Millisecond); return clock }
	if _, err := membersFor(collection{Slug: "everything"}, "EUR"); !errors.Is(err, errWalkBudget) {
		t.Fatalf("err = %v, want over budget", err)
	}
	if n, _ := upserts(h); n != 0 {
		t.Error("a partial walk was written")
	}
	if h.listCalls >= 3 {
		t.Errorf("the walk went on past its budget: %d list calls", h.listCalls)
	}
}

func TestMembersMissingRowWalkError(t *testing.T) {
	h := membersHost(t, "null", true)
	h.list = nil
	if _, err := membersFor(collection{Slug: "x"}, "EUR"); err == nil {
		t.Error("failing walk: no error")
	}
	if n, _ := upserts(h); n != 0 {
		t.Error("cache written after a host error")
	}
}

func TestManualKeepsOrderDropsUnpublished(t *testing.T) {
	h := newFakeHost(t)
	items := productFixtures(5)
	// p002 is a draft: parseProduct drops it.
	items[1] = strings.Replace(items[1], `"status":"published"`, `"status":"draft"`, 1)
	h.list = pagedList(items, 100)
	c := collection{Slug: "picks", Kind: kindManual, Match: matchAll, EntryIDs: []string{"p004", "p002", "p001", "missing"}}
	got, err := computeMembers([]collection{c}, "EUR", now(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range got["picks"] {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "p004,p001" {
		t.Errorf("members = %v", ids)
	}
}

func TestBuiltinAllCachedUnderSlugAll(t *testing.T) {
	h := membersHost(t, "null", true)
	h.list = pagedList(productFixtures(4), 100)
	c, ok, err := collectionBySlug("all")
	if err != nil || !ok || len(h.calls) != 0 {
		t.Fatalf("all: ok %v err %v calls %d", ok, err, len(h.calls))
	}
	if _, err := membersFor(c, "EUR"); err != nil {
		t.Fatal(err)
	}
	if _, slugs := upserts(h); len(slugs) != 1 || slugs[0] != "all" {
		t.Errorf("slugs = %v", slugs)
	}
}

func TestCollectionBySlug(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == sqlCollectionBySlug && c.args[0] == "knit" {
			return `[{"id":7,"slug":"knit","title":"Knit","kind":"rules","match":"all","rules":[],"entry_ids":[],"sort":"new","published":true,"updated_at":"2027-01-01T00:00:00Z"}]`, nil
		}
		return `[]`, nil
	}
	c, ok, err := collectionBySlug("knit")
	if err != nil || !ok || c.ID != 7 || !c.Published {
		t.Fatalf("%+v %v %v", c, ok, err)
	}
	if _, ok, _ := collectionBySlug("nope"); ok {
		t.Error("unknown slug found")
	}
	n := len(h.calls)
	if _, ok, _ := collectionBySlug("Bad Slug"); ok || len(h.calls) != n {
		t.Error("an invalid slug must cost no statement")
	}
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if _, _, err := collectionBySlug("knit"); err == nil {
		t.Error("host error swallowed")
	}
}

func TestCollectionStatementsAreGuarded(t *testing.T) {
	for _, s := range []string{sqlCollectionBySlug, sqlCollectionsPublished, sqlCollectionsAll, sqlMembersRead, sqlMembersVersion, sqlMembersUpsert, sqlMembersStaleAll, sqlMembersBegin, sqlMembersFreshList, sqlMembersClaim} {
		assertGuardWords(t, s)
	}
}

func TestRefreshWritesWithTheGenerationItBegan(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(2), 100)
	h.answer = func(c call) (string, error) {
		if c.sql == sqlMembersBegin {
			return `{"everything":4}`, nil
		}
		return "null", nil
	}
	if err := refreshCollections([]collection{twoCollections()[0], twoCollections()[1]}, "EUR", now(), nil); err != nil {
		t.Fatal(err)
	}
	got := map[string]any{}
	for _, c := range h.calls {
		if c.sql == sqlMembersUpsert {
			got[c.args[0].(string)] = c.args[3]
		}
	}
	if got["everything"] != int64(4) || got["cheap"] != int64(0) {
		t.Errorf("generations written = %v", got)
	}
}
