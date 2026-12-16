package main

// keyIndexVersion is the kv key of the index write counter. Cached facet lists
// carry the number they were built under and are stale once it moves.
const keyIndexVersion = "index_version"

// indexVersion is the counter of index writes; 0 when unset or unreadable.
func indexVersion() int64 {
	var n int64
	if ok, err := kvGet(keyIndexVersion, &n); !ok || err != nil {
		return 0
	}
	return n
}

// bumpIndexVersion runs after a successful index write. An error is ignored:
// the cache then lives until its TTL (fail open, no log line).
func bumpIndexVersion() {
	var n int64
	if _, err := kvGet(keyIndexVersion, &n); err != nil {
		return
	}
	_ = kvSet(keyIndexVersion, n+1)
}
