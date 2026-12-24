package main

import (
	"strconv"
	"testing"
)

func idList(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "p" + strconv.Itoa(i)
	}
	return out
}

func vk(slug string) viewKey { return viewKey{Slug: slug, Ver: "1", Query: "q"} }

func TestViewCacheEvictsLeastRecent(t *testing.T) {
	resetViewCache()
	t.Cleanup(func() { resetViewCache() })
	for i := range viewCacheEntries + 1 {
		storeView(vk("s"+strconv.Itoa(i)), viewEntry{IDs: idList(1)})
	}
	if _, ok := cachedView(vk("s0")); ok {
		t.Error("the oldest view is still cached")
	}
	if _, ok := cachedView(vk("s1")); !ok {
		t.Error("a newer view was evicted")
	}
}

func TestViewCacheIDCap(t *testing.T) {
	resetViewCache()
	t.Cleanup(func() { resetViewCache() })
	storeView(vk("a"), viewEntry{IDs: idList(15000)})
	storeView(vk("b"), viewEntry{IDs: idList(15000)})
	if _, ok := cachedView(vk("a")); ok {
		t.Error("the older list survived the id cap")
	}
	if _, ok := cachedView(vk("b")); !ok {
		t.Error("the newer list was dropped")
	}
	storeView(vk("c"), viewEntry{IDs: idList(viewCacheIDs + 1)})
	if _, ok := cachedView(vk("c")); ok {
		t.Error("a list over the cap was kept")
	}
}

func TestViewQueryKeyIgnoresPageAndOptOrder(t *testing.T) {
	a := collectionView{Opts: []optPair{{2, "m"}, {1, "red"}}, Sort: sortNew, Page: 3}
	b := collectionView{Opts: []optPair{{1, "red"}, {2, "m"}}, Sort: sortNew, Page: 1}
	if viewQueryKey(a) != viewQueryKey(b) {
		t.Errorf("%q != %q", viewQueryKey(a), viewQueryKey(b))
	}
	if a.Opts[0].Pos != 2 {
		t.Error("the key sorted the view's options in place")
	}
	b.Sort = sortTitle
	if viewQueryKey(a) == viewQueryKey(b) {
		t.Error("a different sort shares a key")
	}
	b.Sort, b.Avail = sortNew, true
	if viewQueryKey(a) == viewQueryKey(b) {
		t.Error("avail shares a key")
	}
}

func TestViewQueryKeySeparatesDistinctOpts(t *testing.T) {
	a := collectionView{Opts: []optPair{{1, "a,2:b"}}}
	b := collectionView{Opts: []optPair{{1, "a"}, {2, "b"}}}
	if viewQueryKey(a) == viewQueryKey(b) {
		t.Errorf("distinct queries share the key %q", viewQueryKey(a))
	}
}

func TestDropInstanceCachesEmptiesBoth(t *testing.T) {
	resetMembersCache()
	resetViewCache()
	t.Cleanup(func() { resetMembersCache(); resetViewCache() })
	if dropInstanceCaches() {
		t.Error("empty caches reported as held")
	}
	storeMembers("x", "1", []memberSummary{{ID: "p1"}})
	storeView(vk("x"), viewEntry{IDs: idList(2)})
	if !dropInstanceCaches() {
		t.Error("held caches not reported")
	}
	if _, ok := cachedVersion("x"); ok {
		t.Error("members kept")
	}
	if _, ok := cachedView(vk("x")); ok {
		t.Error("view kept")
	}
	storeView(vk("x"), viewEntry{IDs: idList(2)})
	if !dropInstanceCaches() {
		t.Error("a held view alone is not reported")
	}
}
