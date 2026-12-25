package main

import (
	"strings"
	"testing"
	"time"
)

func cacheHost(t *testing.T) *fakeHost {
	t.Helper()
	h := &fakeHost{meta: map[string]string{}}
	h.install(t)
	return h
}

func TestFeedCacheFreshAndStale(t *testing.T) {
	cacheHost(t)
	s := loadSettings()
	at := now()
	if _, fresh, gen := readFeedCache(s, at); fresh || gen != "0" {
		t.Fatalf("empty cache: fresh = %v, gen = %q", fresh, gen)
	}
	body := "BEGIN:VCALENDAR\r\n"
	_, _, gen := readFeedCache(s, at)
	writeFeedCache(cachedFeed{ETag: feedETag(body), Built: at.Unix(), Settings: settingsHash(s), Body: body}, gen)
	c, fresh, _ := readFeedCache(s, at.Add(feedCacheTTL-time.Second))
	if !fresh || c.Body != body {
		t.Fatalf("within the TTL: fresh = %v, body = %q", fresh, c.Body)
	}
	if _, fresh, _ := readFeedCache(s, at.Add(feedCacheTTL)); fresh {
		t.Error("a cache at the TTL is fresh")
	}
	if _, fresh, _ := readFeedCache(s, at.Add(-time.Minute)); fresh {
		t.Error("a cache built in the future is fresh")
	}
	changed := s
	changed.SchemaSlug = "other"
	if _, fresh, _ := readFeedCache(changed, at); fresh {
		t.Error("a cache built for other settings is fresh")
	}
}

func TestFeedCacheWriteRefusedAfterDrop(t *testing.T) {
	h := cacheHost(t)
	s := loadSettings()
	at := now()
	_, _, gen := readFeedCache(s, at)
	dropFeedCache() // an event changed after the read
	writeFeedCache(cachedFeed{ETag: `"x"`, Built: at.Unix(), Settings: settingsHash(s), Body: "b"}, gen)
	if _, ok := h.meta[feedCacheKey]; ok {
		t.Fatal("a build older than the last drop was stored")
	}
	_, _, gen = readFeedCache(s, at)
	writeFeedCache(cachedFeed{ETag: `"x"`, Built: at.Unix(), Settings: settingsHash(s), Body: "b"}, gen)
	if _, ok := h.meta[feedCacheKey]; !ok {
		t.Fatal("a build against the current generation was refused")
	}
	dropFeedCache()
	if _, ok := h.meta[feedCacheKey]; ok || h.meta[feedGenKey] != "2" {
		t.Errorf("after a drop: meta = %v", h.meta)
	}
}

func TestFeedCacheSkipsOversizedBody(t *testing.T) {
	h := cacheHost(t)
	s := loadSettings()
	_, _, gen := readFeedCache(s, now())
	writeFeedCache(cachedFeed{ETag: `"x"`, Built: now().Unix(), Settings: settingsHash(s), Body: strings.Repeat("a", maxCachedFeed+1)}, gen)
	if len(h.metaExecs) != 0 {
		t.Errorf("an oversized body was written: %v", h.metaExecs)
	}
}

func TestFeedCacheUnreadableIsAMiss(t *testing.T) {
	h := cacheHost(t)
	h.meta[feedCacheKey] = "not json"
	if _, fresh, gen := readFeedCache(loadSettings(), now()); fresh || gen != "0" {
		t.Errorf("unreadable row: fresh = %v, gen = %q", fresh, gen)
	}
	h.meta = nil // no db
	if _, fresh, gen := readFeedCache(loadSettings(), now()); fresh || gen != "" {
		t.Errorf("db error: fresh = %v, gen = %q", fresh, gen)
	}
	writeFeedCache(cachedFeed{Body: "b"}, "") // no generation: nothing to write against
}
