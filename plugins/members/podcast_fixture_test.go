package main

import (
	"strconv"
	"testing"

	"hatamoto.dev/sdk"
)

const podcastOrigin = "https://example.org"

// episodeEntry is one entry of the fixture show.
func episodeEntry(id, name string, attrs map[string]any) map[string]any {
	return map[string]any{
		"id": id, "slug": id, "name": name, "schema_slug": "episode", "status": "published",
		"path": "/episodes/" + id, "url": podcastOrigin + "/episodes/" + id,
		"published_at": "2026-03-0" + id[len(id)-1:] + "T08:00:00Z", "version": 1,
		"attributes": attrs,
	}
}

// podcastFixture is a show of 3 public episodes (one with an imported guid
// holding XML metacharacters, one publisher-style with only its audio path,
// no size and the /podcast/{slug} path), one paid and one members-only.
func podcastFixture(t *testing.T) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	imported := episodeEntry("e1", "Imported Ep", map[string]any{
		"guid": "a&b<c", "audio": "/media/e1.mp3", "audio_bytes": 1234.0, "audio_type": "audio/mpeg",
		"duration": 600.0, "content": "<p>Notes one</p>", "episode_number": 1.0, "season": 2.0,
		"guests": []any{"g1"},
	})
	publisher := episodeEntry("e2", "Publisher Ep", map[string]any{
		"audio": "/media/e2.mp3", "duration": "01:02:03", "content": "<p>Notes two</p>", "explicit": true,
		"featured_image": "/media/e2.jpg",
	})
	publisher["path"] = "/podcast/e2"
	publisher["url"] = nil
	plain := episodeEntry("e3", "Plain Ep", map[string]any{
		"audio": "/media/e3.mp3", "audio_bytes": 99.0, "audio_type": "audio/mpeg", "content": "<p>Notes three</p>",
		"access": "public",
	})
	paid := episodeEntry("e4", "Gated Paid Ep", map[string]any{
		"audio": "/media/e4.mp3", "audio_bytes": 10.0, "audio_type": "audio/mpeg",
		"access": map[string]any{"level": "paid"}, "content": "<p>paid notes</p>",
	})
	members := episodeEntry("e5", "Gated Members Ep", map[string]any{
		"audio": "/media/e5.mp3", "audio_bytes": 10.0, "audio_type": "audio/mpeg",
		"access": "members", "content": "<p>members notes</p>",
	})
	guest := map[string]any{
		"id": "g1", "slug": "ada", "name": "Ada Guest", "schema_slug": "guest", "status": "published",
		"path": "/guests/ada", "url": podcastOrigin + "/guests/ada", "version": 1,
		"attributes": map[string]any{"featured_image": "/media/ada.jpg"},
	}
	signin := map[string]any{"id": "s1", "path": "/signin", "url": podcastOrigin + "/signin", "attributes": map[string]any{}}
	h.entities = []map[string]any{imported, publisher, plain, paid, members, guest, signin}
	h.media = []map[string]any{
		{"id": "m2", "filename": "e2.mp3", "mime_type": "audio/mpeg", "file_size": 4567, "public_url": "/media/e2.mp3"},
		{"id": "m3", "filename": "art.jpg", "mime_type": "image/jpeg", "file_size": 9, "public_url": "/media/art.jpg", "width": 3000, "height": 3000},
	}
	listEntities(t, h)
	return h
}

// listEntities answers entities.list from h.entities by schema and status,
// paged by limit with a cursor holding the offset.
func listEntities(t *testing.T, h *fakeHost) {
	t.Helper()
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnEntitiesList {
			return inner(fn, args, out)
		}
		m := args.(map[string]any)
		limit, _ := m["limit"].(int)
		if limit <= 0 {
			limit = 50
		}
		start := 0
		if c, _ := m["cursor"].(string); c != "" {
			start, _ = strconv.Atoi(c)
		}
		var match []map[string]any
		for _, e := range h.entities {
			if e["schema_slug"] == m["schema_slug"] && e["status"] == m["status"] {
				match = append(match, e)
			}
		}
		end := min(start+limit, len(match))
		var next any
		if end < len(match) {
			next = strconv.Itoa(end)
		}
		page := []map[string]any{}
		if start < len(match) {
			page = match[start:end]
		}
		return jsonInto(mustJSON(map[string]any{"items": page, "next_cursor": next}), out)
	}
	t.Cleanup(func() { callHost = inner })
}
