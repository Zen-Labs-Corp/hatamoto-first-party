package main

import "strings"

const (
	linkHostPrefix = "link_host:"
	linkHostTTL    = 400 * 24 * 3600 // seconds; refreshed by every event of a live entry
)

// linkHostOf is the lower-case host of the first strict link field value, ""
// when there is none.
func linkHostOf(attrs map[string]any) string {
	for _, k := range linkFields {
		if s, _ := attrs[k].(string); strictLink(s) {
			rest := s[len("https://"):]
			if i := strings.IndexAny(rest, "/?#"); i >= 0 {
				rest = rest[:i]
			}
			return rest // strictLink already requires a lower-case host
		}
	}
	return ""
}

// knownLinkHost is true for the site's own host and for a host a live entry
// links to. A kv error counts as unknown, so the post waits.
func knownLinkHost(host string, s settings) bool {
	if host == "" || strings.EqualFold(host, s.SiteHost) {
		return true
	}
	var day string
	found, err := kvGet(linkHostPrefix+host, &day)
	return err == nil && found
}

// noteLinkHost records the link host of a live entry. It fails open.
func noteLinkHost(e entityDTO) {
	if h := linkHostOf(e.Attributes); h != "" {
		if err := kvSetTTL(linkHostPrefix+h, now().UTC().Format("2006-01-02"), linkHostTTL); err != nil {
			logID("listings: link host not saved", e.ID)
		}
	}
}
