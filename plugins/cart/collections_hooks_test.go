package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func staleMarks(h *fakeHost) (n int) {
	for _, c := range h.calls {
		if c.sql == sqlMembersStaleAll {
			n++
		}
	}
	return n
}

func TestEntityHookOtherSchemaCostsNothing(t *testing.T) {
	h := newFakeHost(t)
	for _, schema := range []string{"page", "post", ""} {
		if err := onProductChange(sdk.EntityEvent{ID: "e1", SchemaSlug: schema}); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.calls) != 0 || h.entityCalls != 0 || h.listCalls != 0 || len(h.logs) != 0 {
		t.Errorf("host calls for a non-product: %v", h.calls)
	}
}

func TestEntityHookMarksStale(t *testing.T) {
	h := newFakeHost(t)
	if err := onProductChange(sdk.EntityEvent{ID: "p1", SchemaSlug: schemaProduct}); err != nil {
		t.Fatal(err)
	}
	if staleMarks(h) != 1 || len(h.calls) != 1 || h.listCalls != 0 || h.entityCalls != 0 {
		t.Errorf("calls = %v, list %d, get %d: want one UPDATE and no walk", h.calls, h.listCalls, h.entityCalls)
	}
}

func TestEntityHookFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
	}
	if err := onProductChange(sdk.EntityEvent{ID: "p1", SchemaSlug: schemaProduct}); err != nil {
		t.Fatalf("hook failed: %v", err)
	}
	if len(h.logs) != 1 || strings.Contains(h.logs[0], "secret") {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestImportCompletedMarksStale(t *testing.T) {
	h := newFakeHost(t)
	markStale("import")
	if staleMarks(h) != 1 {
		t.Errorf("calls = %v", h.calls)
	}
}

func TestVariantSaveMarksStale(t *testing.T) {
	h := productHost(t, productRowsOwner)
	h.answer = func(c call) (string, error) {
		return `{"known":true,"keeps":true,"restorable":true,"saved":["s"]}`, nil
	}
	if resp, _ := variantsPost("owner", "p-jumper", `{"rows":[{"key":"s","price":100}]}`); resp.Status != 200 {
		t.Fatalf("save = %d %s", resp.Status, resp.Body)
	}
	if staleMarks(h) != 1 {
		t.Errorf("variant save: %d stale marks", staleMarks(h))
	}
	// A refused save marks nothing.
	h.calls = nil
	if resp, _ := variantsPost("editor", "p-jumper", `{"rows":[{"key":"s","price":100}]}`); resp.Status != 403 {
		t.Fatalf("editor = %d", resp.Status)
	}
	if staleMarks(h) != 0 {
		t.Error("a refused save marked the caches")
	}
	// An options save does.
	h.calls = nil
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlGridRows:
			return `[]`, nil
		case saveOptionsSQL:
			return `{"done":true,"added":2,"archived":0,"options":1}`, nil
		}
		return "null", nil
	}
	body := `{"options":[{"name":"Size","values":["S","M"]}],"was":[]}`
	if resp, _ := optionsPost("owner", "p-jumper", body); resp.Status != 200 {
		t.Fatalf("options = %d %s", resp.Status, resp.Body)
	}
	if staleMarks(h) != 1 {
		t.Errorf("options save: %d stale marks", staleMarks(h))
	}
}

func TestImportVariantsMarksStaleOnlyWhenImported(t *testing.T) {
	h := newFakeHost(t)
	imported := `{"imported":0}`
	h.answer = func(c call) (string, error) { return imported, nil }
	e := entryOf(t, productEntry)
	if _, err := importVariants(e, "GBP"); err != nil {
		t.Fatal(err)
	}
	if staleMarks(h) != 0 {
		t.Error("nothing imported but the caches were marked")
	}
	imported = `{"imported":2}`
	if n, err := importVariants(e, "GBP"); err != nil || n != 2 || staleMarks(h) != 1 {
		t.Errorf("imported %d, err %v, marks %d", n, err, staleMarks(h))
	}
}

func TestStockChangeKeepsCache(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"done":true,"existed":true,"on_hand":4,"reserved":0}`, nil }
	if code, m := stockPost(t, "owner", `{"product_id":"p1","variant_key":"","on_hand":4,"was":3,"track":true}`); code != 200 {
		t.Fatalf("stock save = %d %v", code, m)
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "collection_members") {
			t.Errorf("a stock change touched the collection cache: %s", c.sql)
		}
	}
}

func TestMaintainSeedsMissingAndStaleRows(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(5), 100)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlFeedState:
			return freshFeedCell(), nil
		case sqlMembersBegin:
			return `{}`, nil
		case sqlMembersFreshList:
			return `["fresh"]`, nil // "all" has no row, "late" is stale
		case sqlCollectionsAll:
			return `[` + collectionJSON("fresh") + `,` + collectionJSON("late") + `]`, nil
		case sqlRetainOrders:
			return `{"count":0}`, nil
		case sqlPruneCarts:
			return `{"rows_affected":0}`, nil
		}
		return `{"count":0,"sessions":[]}`, nil
	}
	maintain(maintainBudget)
	n, slugs := upserts(h)
	if n != 2 || strings.Join(slugs, ",") != "all,late" || h.listCalls != 1 {
		t.Errorf("upserts %v, walks %d: want the built-in and the stale one seeded with one walk", slugs, h.listCalls)
	}
}

func collectionJSON(slug string) string {
	return `{"id":1,"slug":"` + slug + `","title":"T","kind":"rules","match":"all","rules":[],"entry_ids":[],"sort":"new","published":true,"updated_at":"2027-01-01T00:00:00Z"}`
}

func TestMaintainRefreshStopsAtTheBudget(t *testing.T) {
	h := newFakeHost(t)
	h.list = pagedList(productFixtures(300), 100)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlMembersFreshList:
			return `[]`, nil
		case sqlCollectionsAll:
			return `[]`, nil
		}
		return "null", nil
	}
	budget := 0
	over := func() bool { budget++; return budget > 3 }
	if err := refreshStale(over); !errors.Is(err, errWalkBudget) {
		t.Errorf("err = %v, want over budget", err)
	}
	if n, _ := upserts(h); n != 0 || h.listCalls > 1 {
		t.Errorf("an over-budget walk wrote %d rows after %d list calls", n, h.listCalls)
	}
	// Nothing due: no walk. Over budget: no statement at all.
	h2 := newFakeHost(t)
	h2.answer = func(c call) (string, error) {
		if c.sql == sqlMembersFreshList {
			return `["all"]`, nil
		}
		return `[]`, nil
	}
	if err := refreshStale(never); err != nil || h2.listCalls != 0 {
		t.Errorf("idle refresh: err %v, walks %d", err, h2.listCalls)
	}
	n := len(h2.calls)
	if err := refreshStale(func() bool { return true }); err != nil || len(h2.calls) != n {
		t.Errorf("over budget made calls: %v", h2.calls[n:])
	}
}
