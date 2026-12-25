package main

import (
	"time"

	"hatamoto.dev/sdk"
)

const linkPages = 5 // per type and status: 1,000 entries

// linkStaged records the entry ids of the speakers and sessions the owner has
// published (or still holds as drafts) so the drafts route does not pack them
// again. A changeset publish fires no per-entry event, so the route asks. It
// never fails and stops at the deadline.
func linkStaged(s settings, until time.Time) {
	if s.unread {
		return
	}
	listLink(s.SpeakerType, "published", until, func(e entityDTO) {
		_ = linkSpeaker(speakerFrom(e))
	})
	for _, status := range []string{"draft", "published"} {
		listLink(s.SessionType, status, until, func(e entityDTO) {
			_ = linkSession(e.ID, attrString(e.Attributes, "source_uid"))
		})
	}
}

// listLink calls fn for every entry of one type and status, at most linkPages
// pages. A listing error or the deadline ends it quietly.
func listLink(slug, status string, until time.Time, fn func(entityDTO)) {
	cursor := ""
	for pages := 0; pages < linkPages && clock().Before(until); pages++ {
		args := map[string]any{"schema_slug": slug, "status": status, "limit": listPageSize}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var out struct {
			Items      []entityDTO `json:"items"`
			NextCursor string      `json:"next_cursor"`
		}
		if callHost(sdk.FnEntitiesList, args, &out) != nil {
			return
		}
		for _, e := range out.Items {
			if e.SchemaSlug == slug && e.ID != "" {
				fn(e)
			}
		}
		if out.NextCursor == "" {
			return
		}
		cursor = out.NextCursor
	}
}
