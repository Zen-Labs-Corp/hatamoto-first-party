package main

import (
	"regexp"

	"hatamoto.dev/sdk"
)

// mediaIDRe is a canonical lowercase UUID, as core sends media ids (SDK 0.32 MediaRef).
var mediaIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// wellFormedTarget reports whether an access.check value names exactly one
// thing: an entry (entity id, no media) or a media item (a UUID media id and
// an empty entity). Anything else is denied before the session is read.
func wellFormedTarget(c sdk.AccessCheckValue) bool {
	if c.Media == nil {
		return c.Entity.ID != ""
	}
	return c.Entity == (sdk.EntityRef{}) && mediaIDRe.MatchString(c.Media.ID)
}
