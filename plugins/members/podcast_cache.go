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
func resetPodcastCaches() { feedOriginMemo = feedOriginState{} }
