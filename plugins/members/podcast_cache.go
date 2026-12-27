package main

import "time"

const (
	feedOriginTTL     = time.Minute      // a known address
	feedOriginMissTTL = 10 * time.Second // no address, or a host error
)

type feedOriginState struct {
	origin string
	ok     bool
	at     time.Time
}

// feedOriginMemo keeps siteBase per instance so a feed request costs no host call.
var feedOriginMemo feedOriginState

// feedOrigin is the site origin; ok is false when the address is not set (or
// could not be read): a feed is never served or built with relative links.
func feedOrigin() (string, bool) {
	m := &feedOriginMemo
	ttl := feedOriginTTL
	if !m.ok {
		ttl = feedOriginMissTTL
	}
	if age := now().Sub(m.at); !m.at.IsZero() && age >= 0 && age < ttl {
		return m.origin, m.ok
	}
	o, err := siteBase()
	*m = feedOriginState{origin: o, ok: err == nil, at: now()}
	return o, err == nil
}

// resetPodcastCaches empties every per-instance cache (tests).
func resetPodcastCaches() {
	feedOriginMemo = feedOriginState{}
	publicBody.etag, publicBody.body = "", ""
	privateBodies.m, privateBodies.order, privateBodies.bytes = map[string]string{}, nil, 0
}

const privateCacheMax = 4 << 20 // bytes over all private bodies; 32 MiB guest memory

// publicBody is the last public feed body served, keyed by its ETag.
var publicBody struct{ etag, body string }

// privateBodies keeps private feed bodies by ETag. The ETag hashes the feed URL that
// holds the member's token, so a body never answers another link.
var privateBodies = struct {
	m     map[string]string
	order []string
	bytes int
}{m: map[string]string{}}

func cachedPrivate(etag string) (string, bool) {
	b, ok := privateBodies.m[etag]
	return b, ok
}

// keepPrivate remembers body under etag, evicting the oldest bodies until it fits.
func keepPrivate(etag, body string) {
	pb := &privateBodies
	if len(body) > privateCacheMax {
		return
	}
	if _, ok := pb.m[etag]; ok {
		return
	}
	for pb.bytes+len(body) > privateCacheMax && len(pb.order) > 0 {
		old := pb.order[0]
		pb.order = pb.order[1:]
		pb.bytes -= len(pb.m[old])
		delete(pb.m, old)
	}
	pb.m[etag] = body
	pb.order = append(pb.order, etag)
	pb.bytes += len(body)
}
