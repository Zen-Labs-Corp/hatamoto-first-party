package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

const (
	feedCacheKey = "feed_cache"
	feedGenKey   = "feed_gen"
	feedCacheTTL = 5 * time.Minute
	// maxCachedFeed keeps the cache row under the 1 MiB db request and result
	// caps once the body is escaped twice (CRLFs in JSON in a JSON argument).
	maxCachedFeed = 512 << 10
)

// cachedFeed is the stored feed: the body with the validators it is served
// under.
type cachedFeed struct {
	ETag     string `json:"etag"`
	Built    int64  `json:"built"`    // unix seconds, plugin clock
	Settings string `json:"settings"` // settingsHash of the build
	Body     string `json:"body"`
}

// settingsHash tells whether the settings changed since a build. settings
// holds scalars only, so its printed form is complete.
func settingsHash(s settings) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%+v", s)))
	return hex.EncodeToString(sum[:8])
}

// feedETag is the strong validator of a feed body.
func feedETag(body string) string {
	sum := sha256.Sum256([]byte(body))
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// readFeedCache returns the cached feed and whether it is fresh for s at the
// given time, and the generation to write a new one against. Any error is a
// miss with no generation (nothing is written then).
func readFeedCache(s settings, at time.Time) (c cachedFeed, fresh bool, gen string) {
	var row struct {
		Cache *string `json:"cache"`
		Gen   string  `json:"gen"`
	}
	err := dbJSON(`SELECT jsonb_build_object('cache', (SELECT value FROM meta WHERE key = $1),
 'gen', COALESCE((SELECT value FROM meta WHERE key = $2), '0'))`, &row, feedCacheKey, feedGenKey)
	if err != nil {
		return cachedFeed{}, false, ""
	}
	if row.Cache == nil || json.Unmarshal([]byte(*row.Cache), &c) != nil {
		return cachedFeed{}, false, row.Gen
	}
	age := at.Sub(time.Unix(c.Built, 0))
	fresh = c.ETag != "" && c.Settings == settingsHash(s) && age >= 0 && age < feedCacheTTL
	return c, fresh, row.Gen
}

// writeFeedCache stores c unless the cache was dropped since gen was read.
func writeFeedCache(c cachedFeed, gen string) {
	if gen == "" || len(c.Body) > maxCachedFeed {
		return
	}
	v, err := json.Marshal(c)
	if err != nil {
		return
	}
	_ = dbExec(`INSERT INTO meta (key, value) SELECT $1, $2
 WHERE COALESCE((SELECT value FROM meta WHERE key = $3), '0') = $4
 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, feedCacheKey, string(v), feedGenKey, gen)
}

// dropFeedCache forgets the cached feed and moves the generation on, so a
// build that started before the change cannot store its body. It fails open.
func dropFeedCache() {
	_ = dbExec(`WITH c AS (DELETE FROM meta WHERE key = $1)
INSERT INTO meta (key, value) VALUES ($2, '1')
ON CONFLICT (key) DO UPDATE SET value = (COALESCE(NULLIF(meta.value, ''), '0')::bigint + 1)::text`, feedCacheKey, feedGenKey)
}
