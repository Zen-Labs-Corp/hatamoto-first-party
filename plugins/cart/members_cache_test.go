package main

import (
	"fmt"
	"testing"
)

// fillInstanceCaches fills both caches to their caps with fresh data (tests).
// The data is referenced only by the caches.
func fillInstanceCaches(t *testing.T) {
	t.Helper()
	resetMembersCache()
	resetViewCache()
	per := membersCacheMembers / membersCacheSlugs
	for s := 0; s < membersCacheSlugs; s++ {
		items := make([]memberSummary, per)
		for i := range items {
			id := fmt.Sprintf("%026d", s*per+i)
			items[i] = memberSummary{
				ID: id, At: int64(i), Price: int64(1000 + i), Name: "product " + id,
				Opts: [3][]string{{"red", "blue"}, {"s", "m", "l"}},
				Keys: []string{id + "/a", id + "/b"},
			}
		}
		storeMembers(fmt.Sprintf("collection-%d", s), "v1", items)
	}
	idsPer := viewCacheIDs / viewCacheEntries
	for v := 0; v < viewCacheEntries; v++ {
		ids := make([]string, idsPer)
		var vals [3][]string
		for i := range ids {
			ids[i] = fmt.Sprintf("%026d", v*idsPer+i)
		}
		for p := range vals {
			vals[p] = make([]string, idsPer)
			for i := range vals[p] {
				vals[p][i] = fmt.Sprintf("value-%d-%d", p, i)
			}
		}
		storeView(viewKey{Slug: fmt.Sprintf("collection-%d", v%membersCacheSlugs), Ver: "v1", Query: fmt.Sprintf("q=%d", v)},
			viewEntry{IDs: ids, Values: vals})
	}
	membersCache.Lock()
	nm := len(membersCache.m)
	membersCache.Unlock()
	viewCache.Lock()
	nv, ni := len(viewCache.m), viewCache.ids
	viewCache.Unlock()
	if nm != membersCacheSlugs || nv != viewCacheEntries || ni == 0 {
		t.Fatalf("caches not full: %d collections, %d views, %d ids", nm, nv, ni)
	}
}

func TestFreeInstanceMemoryEmptiesCaches(t *testing.T) {
	t.Cleanup(func() { resetMembersCache(); resetViewCache() })
	fillInstanceCaches(t)
	freeInstanceMemory()
	membersCache.Lock()
	if membersCache.m != nil {
		t.Errorf("members cache holds %d entries", len(membersCache.m))
	}
	membersCache.Unlock()
	viewCache.Lock()
	if viewCache.m != nil || viewCache.ids != 0 {
		t.Errorf("view cache holds %d entries, %d ids", len(viewCache.m), viewCache.ids)
	}
	viewCache.Unlock()
	freeInstanceMemory() // empty caches: no panic
}
