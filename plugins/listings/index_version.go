package main

// keyIndexVersion is the kv key of the index version token. Cached facet lists
// carry the token they were built under and are stale once it moves.
const keyIndexVersion = "index_version"

// indexVersion is the current index version token; 0 when unset or unreadable.
func indexVersion() int64 {
	var n int64
	if ok, err := kvGet(keyIndexVersion, &n); !ok || err != nil {
		return 0
	}
	return n
}

// bumpIndexVersion runs after an index write, also a partly failed one. The
// token is the clock in nanoseconds: it needs no read, and two writers cannot
// land on the value a cache was built under. An error is ignored: the cache
// then lives until its TTL (fail open, no log line).
func bumpIndexVersion() {
	_ = kvSet(keyIndexVersion, now().UnixNano())
}
