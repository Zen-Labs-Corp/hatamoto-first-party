package main

import (
	"runtime"
	"sync"
)

const (
	// membersCacheSlugs is how many collections an instance keeps decoded.
	membersCacheSlugs = 8
	// membersCacheMembers is the total members held per instance; a bigger
	// list is decoded per request.
	membersCacheMembers = 5000
)

// membersEntry is the decoded members of one collection at the row version
// ver. items are read-only: never sort or filter them in place.
type membersEntry struct {
	ver   string
	items []memberSummary
	used  uint64
}

// membersCache is the per-instance decoded member lists, by collection slug.
// The mutex is for tests under -race; the guest is single threaded.
var membersCache struct {
	sync.Mutex
	m    map[string]*membersEntry
	tick uint64
}

// cachedVersion returns a copy of the entry of slug and marks it used.
func cachedVersion(slug string) (membersEntry, bool) {
	membersCache.Lock()
	defer membersCache.Unlock()
	e, ok := membersCache.m[slug]
	if !ok {
		return membersEntry{}, false
	}
	membersCache.tick++
	e.used = membersCache.tick
	return *e, true
}

// storeMembers keeps items as the members of slug at version ver, evicting the
// least recently used entries until both caps hold. A list over the member cap
// is not kept, and drops the old entry of slug.
func storeMembers(slug, ver string, items []memberSummary) {
	membersCache.Lock()
	defer membersCache.Unlock()
	delete(membersCache.m, slug)
	if len(items) > membersCacheMembers {
		return
	}
	if membersCache.m == nil {
		membersCache.m = map[string]*membersEntry{}
	}
	for len(membersCache.m) >= membersCacheSlugs || cachedMemberCount()+len(items) > membersCacheMembers {
		oldest, found := "", false
		for s, e := range membersCache.m {
			if !found || e.used < membersCache.m[oldest].used {
				oldest, found = s, true
			}
		}
		delete(membersCache.m, oldest)
	}
	membersCache.tick++
	membersCache.m[slug] = &membersEntry{ver: ver, items: items, used: membersCache.tick}
}

// cachedMemberCount is the number of members held; the caller holds the lock.
func cachedMemberCount() int {
	n := 0
	for _, e := range membersCache.m {
		n += len(e.items)
	}
	return n
}

// resetMembersCache empties the cache (tests).
func resetMembersCache() {
	membersCache.Lock()
	defer membersCache.Unlock()
	membersCache.m, membersCache.tick = nil, 0
}

// dropInstanceCaches empties the per-instance caches (members and views)
// before a large read and reports whether anything was held.
func dropInstanceCaches() bool {
	membersCache.Lock()
	had := len(membersCache.m) > 0
	membersCache.m, membersCache.tick = nil, 0
	membersCache.Unlock()
	return resetViewCache() || had
}

// freeInstanceMemory empties the per-instance caches and, when they held
// anything, runs the GC, so a large or must-not-fail request reuses that memory
// instead of growing the instance's heap (wasm memory never shrinks).
func freeInstanceMemory() {
	if dropInstanceCaches() {
		runtime.GC()
	}
}
