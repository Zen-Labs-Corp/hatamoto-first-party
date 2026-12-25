package main

import (
	"net/http"
	"net/url"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// channelNames are the channels a feed may be filed under (contract section 13).
var channelNames = map[string]bool{"booking": true, "airbnb": true, "expedia": true, "vrbo": true, "google": true, "outlook": true, "icloud": true, "other": true}

// exportPathPrefix is where the public export lives below the site; the token
// is added as a query only in the one reply that creates it.
const exportPathPrefix = "/p/stay-booking/ical/"

type channelFeed struct {
	ID        int64   `json:"id"`
	Channel   string  `json:"channel"`
	Host      string  `json:"host"`
	Tail      string  `json:"tail"`
	LastOKAt  *string `json:"last_ok_at"`
	LastError *string `json:"last_error"`
	LastCount int     `json:"last_count"`
	FailCount int     `json:"fail_count"`
}

type channelExport struct {
	CreatedAt *string `json:"created_at"`
	Path      string  `json:"path"`
}

type channelRoom struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Active bool          `json:"active"`
	Units  int           `json:"units"`
	Feeds  []channelFeed `json:"feeds"`
	Export channelExport `json:"export"`
}

// channelsSQL lists the room types with their feeds. The feed address itself
// (stay_ical_feeds.url) is never selected: only its host and last characters.
const channelsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object(
  'id', rt.id, 'name', rt.name, 'active', rt.active,
  'units', (SELECT count(*) FROM stay_units u WHERE u.room_type_id = rt.id AND u.active),
  'feeds', (SELECT COALESCE(jsonb_agg(jsonb_build_object('id', f.id, 'channel', f.channel, 'host', f.url_host,
      'tail', f.url_tail, 'last_ok_at', f.last_ok_at, 'last_error', f.last_error, 'last_count', f.last_count, 'fail_count', f.fail_count) ORDER BY f.id), '[]'::jsonb)
    FROM stay_ical_feeds f WHERE f.room_type_id = rt.id),
  'export', jsonb_build_object('created_at', rt.ical_token_created_at, 'path', $1::text || rt.id)
) ORDER BY rt.active DESC, rt.name, rt.id), '[]'::jsonb)
FROM (SELECT * FROM stay_room_types ORDER BY active DESC, name, id LIMIT 100) rt`

// serveChannelsGet is GET /admin/channels (owner): the feeds and export links
// per room type. No address and no token is returned.
func serveChannelsGet(u *sdk.HTTPUser) sdk.HTTPResponse {
	if !ownerOnly(u) {
		return forbidden()
	}
	rooms := []channelRoom{}
	if err := dbJSON(channelsSQL, &rooms, exportPathPrefix); err != nil {
		return unavailable()
	}
	for i := range rooms {
		if rooms[i].Feeds == nil {
			rooms[i].Feeds = []channelFeed{}
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "site_origin": siteOrigin(), "room_types": rooms})
}

type channelsIn struct {
	Action     string `json:"action"`
	RoomTypeID string `json:"room_type_id"`
	Channel    string `json:"channel"`
	URL        string `json:"url"`
	FeedID     int64  `json:"feed_id"`
}

// serveChannelsPost is POST /admin/channels (owner): one route, the action in
// the body (save_feed, remove_feed, sync_feed, new_export_link).
func serveChannelsPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var in channelsIn
	if msg := decodeBody(r, &in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	switch in.Action {
	case "save_feed":
		return saveFeed(in)
	case "remove_feed":
		return removeFeed(in.FeedID)
	case "sync_feed":
		return syncFeedNow(in.FeedID)
	case "new_export_link":
		return newExportLink(in.RoomTypeID)
	}
	return failReply(http.StatusBadRequest, "unknown action")
}

// feedTail is the last 4 characters of a feed address, shown with the host so
// the owner can tell feeds apart.
func feedTail(raw string) string {
	runes := []rune(raw)
	return string(runes[max(0, len(runes)-4):])
}

func saveFeed(in channelsIn) sdk.HTTPResponse {
	if !roomTypeIDRe.MatchString(in.RoomTypeID) || !channelNames[in.Channel] {
		return failReply(http.StatusBadRequest, "unknown room or channel")
	}
	if !feedURLOK(in.URL) || !utf8.ValidString(in.URL) {
		return failReply(http.StatusBadRequest, "the address must be https on a channel host")
	}
	u, _ := url.Parse(in.URL)
	n, err := dbExecN(`INSERT INTO stay_ical_feeds (room_type_id, channel, url, url_host, url_tail)
SELECT id, $2, $3, $4, $5 FROM stay_room_types WHERE id = $1
ON CONFLICT (room_type_id, channel) DO UPDATE SET url = EXCLUDED.url, url_host = EXCLUDED.url_host,
  url_tail = EXCLUDED.url_tail, last_error = NULL, next_due = now()`,
		in.RoomTypeID, in.Channel, in.URL, u.Hostname(), feedTail(in.URL))
	switch {
	case err != nil:
		return unavailable()
	case n == 0:
		return failReply(http.StatusNotFound, "room not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

func removeFeed(id int64) sdk.HTTPResponse {
	n, err := dbExecN(`WITH ev AS (SELECT id FROM stay_ical_events WHERE feed_id = $1),
n AS (DELETE FROM stay_nights WHERE ical_event_id IN (SELECT id FROM ev))
DELETE FROM stay_ical_feeds WHERE id = $1`, id)
	switch {
	case err != nil:
		return unavailable()
	case n == 0:
		return failReply(http.StatusNotFound, "feed not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// syncFeedBudget is how long "Sync now" may take.
const syncFeedBudget = 6 * time.Second

// syncFeedNow reads one feed at once and answers its status only.
func syncFeedNow(id int64) sdk.HTTPResponse {
	var f *feedRow
	if err := dbJSON(`SELECT COALESCE((SELECT jsonb_build_object('id', id, 'room_type_id', room_type_id, 'url', url)
  FROM stay_ical_feeds WHERE id = $1), 'null'::jsonb)`, &f, id); err != nil {
		return unavailable()
	}
	if f == nil {
		return failReply(http.StatusNotFound, "feed not found")
	}
	s, _ := readFlowSettings()
	if err := syncFeed(*f, s.Loc, hotelToday(s.Loc), newDeadline(syncFeedBudget)); err != nil {
		return unavailable()
	}
	var st channelFeed
	if err := dbJSON(`SELECT jsonb_build_object('id', id, 'channel', channel, 'host', url_host, 'tail', url_tail,
  'last_ok_at', last_ok_at, 'last_error', last_error, 'last_count', last_count, 'fail_count', fail_count) FROM stay_ical_feeds WHERE id = $1`, &st, id); err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "last_ok_at": st.LastOKAt, "last_error": st.LastError, "last_count": st.LastCount, "fail_count": st.FailCount})
}

// newExportLink replaces the room type's export link. The reply is the only
// place the token leaves: it is stored hashed.
func newExportLink(roomTypeID string) sdk.HTTPResponse {
	if !roomTypeIDRe.MatchString(roomTypeID) {
		return failReply(http.StatusNotFound, "room not found")
	}
	tok, ok, err := newExportToken(roomTypeID)
	switch {
	case err != nil:
		return unavailable()
	case !ok:
		return failReply(http.StatusNotFound, "room not found")
	}
	path := exportPathPrefix + roomTypeID
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "url": siteOrigin() + path + "?token=" + tok, "path": path,
		"created_at": now().UTC().Format(time.RFC3339),
	})
}
