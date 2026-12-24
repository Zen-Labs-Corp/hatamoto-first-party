package main

import (
	"runtime"
	"testing"
)

// The checkout queries read orders by id, token or cart only (nothing scans the
// order list), so these tests fill what an instance really keeps from earlier
// browsing, the collection caches, and check that a post frees them. A native
// proxy: tests have no wasm memory cap.

func liveHeap() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

func instanceCachesEmpty() bool {
	membersCache.Lock()
	defer membersCache.Unlock()
	viewCache.Lock()
	defer viewCache.Unlock()
	return membersCache.m == nil && viewCache.m == nil && viewCache.ids == 0
}

// A checkout post frees the collection lists an instance keeps, so it never
// needs more heap on top of them.
func TestCheckoutFreesInstanceCaches(t *testing.T) {
	t.Cleanup(func() { resetMembersCache(); resetViewCache() })
	newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
	fillInstanceCaches(t)
	before := liveHeap()
	res := postCheckout(t, payForm("confirm_0", "1", "price", "1", "total", "1"))
	wantSee(t, res, stripePage, "")
	if !instanceCachesEmpty() {
		t.Error("the instance caches survived the checkout post")
	}
	after := liveHeap()
	t.Logf("live heap before %d, after %d", before, after)
	if after+1<<20 > before {
		t.Errorf("live heap %d after the post, %d before: the caches were not freed", after, before)
	}
}

// A /pay restart frees them too.
func TestPayFreesInstanceCaches(t *testing.T) {
	t.Cleanup(func() { resetMembersCache(); resetViewCache() })
	h := newCoHost(t)
	h.order = coOrder("expired", "released", "2026-12-31T12:00:00Z", 1)
	h.lines = "[]"
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlOrderByToken || c.sql == sqlOrderByID {
			return h.order, nil
		}
		return inner(c)
	}
	fillInstanceCaches(t)
	res := payPost(t, testToken)
	wantSee(t, res, stripePage, "")
	if !instanceCachesEmpty() {
		t.Error("the instance caches survived the pay post")
	}
}

// A checkout post without a live cart does not drop the caches: a bare POST
// must not be a way to force the rebuild.
func TestCheckoutWithoutCartKeepsInstanceCaches(t *testing.T) {
	t.Cleanup(func() { resetMembersCache(); resetViewCache() })
	h := newCoHost(t)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlCartLive {
			return "false", nil
		}
		return inner(c)
	}
	fillInstanceCaches(t)
	postCheckout(t, payForm())
	if instanceCachesEmpty() {
		t.Error("a post without a live cart dropped the caches")
	}
}

// Ninety checkout posts in a row, each after the caches were filled again, all
// answer 303 and leave the live heap where it started.
func TestCheckoutNinetyPostsKeepHeapFlat(t *testing.T) {
	t.Cleanup(func() { resetMembersCache(); resetViewCache() })
	newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
	post := func() {
		t.Helper()
		fillInstanceCaches(t)
		res := postCheckout(t, payForm("confirm_0", "1", "price", "1", "total", "1"))
		if res.Status != 303 {
			t.Fatalf("status %d, want 303", res.Status)
		}
		if !instanceCachesEmpty() {
			t.Fatal("the instance caches survived the post")
		}
	}
	post()
	base := liveHeap()
	for i := 1; i < 90; i++ {
		post()
	}
	end := liveHeap()
	t.Logf("live heap after the first post %d, after 90 posts %d", base, end)
	if end > base+1<<20 {
		t.Errorf("live heap grew from %d to %d over 90 posts", base, end)
	}
}
