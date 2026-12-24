package main

import (
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	// viewCacheEntries is how many views an instance keeps.
	viewCacheEntries = 32
	// viewCacheIDs is the total ids held per instance over all views.
	viewCacheIDs = 20000
	// maxViewKeyBytes is the longest query key that is cached.
	maxViewKeyBytes = 512
)

// viewKey names one filtered, sorted list: the collection, the version of its
// member row, its updated_at, the new_stock setting, the stock version it was
// computed against ("" when the view reads no stock) and the query without the
// page.
type viewKey struct{ Slug, Ver, Updated, NewStock, StockVer, Query string }

// viewEntry is the filtered and sorted id list of a view and the option values
// of the whole collection per position. Its slices are read-only: never sort
// or append in place.
type viewEntry struct {
	IDs    []string
	Values [3][]string
	used   uint64
}

// viewCache is the per-instance views. The mutex is for tests under -race; the
// guest is single threaded.
var viewCache struct {
	sync.Mutex
	m    map[viewKey]*viewEntry
	tick uint64
	ids  int
}

// cachedView returns a copy of the entry of k and marks it used.
func cachedView(k viewKey) (viewEntry, bool) {
	viewCache.Lock()
	defer viewCache.Unlock()
	e, ok := viewCache.m[k]
	if !ok {
		return viewEntry{}, false
	}
	viewCache.tick++
	e.used = viewCache.tick
	return *e, true
}

// storeView keeps e as the view k, evicting the least recently used entries
// until both caps hold. A list over the id cap, or a long query key, is not
// kept.
func storeView(k viewKey, e viewEntry) {
	viewCache.Lock()
	defer viewCache.Unlock()
	if old, ok := viewCache.m[k]; ok {
		viewCache.ids -= len(old.IDs)
		delete(viewCache.m, k)
	}
	if len(e.IDs) > viewCacheIDs || len(k.Query) > maxViewKeyBytes {
		return
	}
	if viewCache.m == nil {
		viewCache.m = map[viewKey]*viewEntry{}
	}
	for len(viewCache.m) >= viewCacheEntries || viewCache.ids+len(e.IDs) > viewCacheIDs {
		var oldest viewKey
		found := false
		for key, v := range viewCache.m {
			if !found || v.used < viewCache.m[oldest].used {
				oldest, found = key, true
			}
		}
		viewCache.ids -= len(viewCache.m[oldest].IDs)
		delete(viewCache.m, oldest)
	}
	viewCache.tick++
	e.used = viewCache.tick
	viewCache.m[k] = &e
	viewCache.ids += len(e.IDs)
}

// resetViewCache empties the cache (tests and dropInstanceCaches).
func resetViewCache() bool {
	viewCache.Lock()
	defer viewCache.Unlock()
	had := len(viewCache.m) > 0
	viewCache.m, viewCache.tick, viewCache.ids = nil, 0, 0
	return had
}

// viewQueryKey is v without the page: the filters in a fixed order, the option
// pairs sorted, then the sort.
func viewQueryKey(v collectionView) string {
	pairs := slices.Clone(v.Opts)
	slices.SortFunc(pairs, func(a, b optPair) int {
		if a.Pos != b.Pos {
			return a.Pos - b.Pos
		}
		return strings.Compare(a.Value, b.Value)
	})
	var b strings.Builder
	b.WriteString("min=" + strconv.FormatInt(v.Min, 10) + ";max=" + strconv.FormatInt(v.Max, 10))
	if v.Avail {
		b.WriteString(";avail=1")
	}
	b.WriteString(";opt=")
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Itoa(p.Pos) + ":" + strconv.Quote(p.Value))
	}
	b.WriteString(";sort=" + strconv.Quote(v.Sort))
	return b.String()
}
