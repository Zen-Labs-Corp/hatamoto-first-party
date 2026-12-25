package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const channelsAnswer = `[{"id":"courtyard","name":"Courtyard double","active":true,"units":2,
 "feeds":[{"id":3,"channel":"booking","host":"admin.booking.com","tail":".ics","last_ok_at":"2027-01-01T11:50:00Z","last_error":"the channel answered an error","last_count":4,"fail_count":3}],
 "export":{"created_at":null,"path":"/p/stay-booking/ical/courtyard"}}]`

func channelsHost(t *testing.T) *fakeHost {
	h := newFakeHost(t)
	h.entities = func(string, map[string]any) (string, error) { return `{"url":"https://hotel.example.test/book"}`, nil }
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM stay_room_types ORDER BY active") {
			return channelsAnswer, nil
		}
		return "null", nil
	}
	return h
}

func TestChannelsGetHasNoAddress(t *testing.T) {
	h := channelsHost(t)
	status, body := adminGet(t, "/admin/channels", asOwner, nil)
	if status != http.StatusOK || body["site_origin"] != "https://hotel.example.test" {
		t.Fatalf("%d %v", status, body)
	}
	rooms, _ := body["room_types"].([]any)
	if len(rooms) != 1 {
		t.Fatalf("room_types = %v", body["room_types"])
	}
	feeds := rooms[0].(map[string]any)["feeds"].([]any)
	if f := feeds[0].(map[string]any); f["host"] != "admin.booking.com" || f["tail"] != ".ics" || f["fail_count"] != float64(3) {
		t.Errorf("feed = %v", f)
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "f.url,") || strings.Contains(c.sql, "f.url ") {
			t.Errorf("the feed address is selected: %.80q", c.sql)
		}
		assertGuardWords(t, c.sql)
	}
}

func TestChannelsSaveFeed(t *testing.T) {
	h := channelsHost(t)
	const addr = "https://admin.booking.com/ical/room-1.ics?t=SECRETVALUE"
	status, body := adminPost(t, "/admin/channels", nil, asOwner,
		`{"action":"save_feed","room_type_id":"courtyard","channel":"booking","url":"`+addr+`"}`)
	if status != http.StatusOK {
		t.Fatalf("%d %v", status, body)
	}
	c := h.dbCalls()[0]
	if !strings.Contains(c.sql, "ON CONFLICT (room_type_id, channel) DO UPDATE") ||
		c.args[0] != "courtyard" || c.args[1] != "booking" || c.args[2] != addr || c.args[3] != "admin.booking.com" || c.args[4] != "ALUE" {
		t.Errorf("saved %v", c.args)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "SECRETVALUE") {
			t.Error("address logged")
		}
	}
	for _, ch := range []string{"outlook", "icloud"} {
		in := `{"action":"save_feed","room_type_id":"courtyard","channel":"` + ch + `","url":"https://p42-caldav.icloud.com/published/2/xyz"}`
		if status, _ := adminPost(t, "/admin/channels", nil, asOwner, in); status != http.StatusOK {
			t.Errorf("channel %s: status %d, want 200", ch, status)
		}
	}
	for name, in := range map[string]string{
		"http":      `{"action":"save_feed","room_type_id":"courtyard","channel":"booking","url":"http://admin.booking.com/x"}`,
		"host":      `{"action":"save_feed","room_type_id":"courtyard","channel":"booking","url":"https://evil.example.test/x"}`,
		"channel":   `{"action":"save_feed","room_type_id":"courtyard","channel":"nope","url":"https://admin.booking.com/x"}`,
		"room id":   `{"action":"save_feed","room_type_id":"a/b","channel":"booking","url":"https://admin.booking.com/x"}`,
		"extra key": `{"action":"save_feed","room_type_id":"courtyard","channel":"booking","url":"https://admin.booking.com/x","x":1}`,
	} {
		if status, _ := adminPost(t, "/admin/channels", nil, asOwner, in); status != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, status)
		}
	}
}

func TestChannelsRemoveFeed(t *testing.T) {
	h := channelsHost(t)
	if status, _ := adminPost(t, "/admin/channels", nil, asOwner, `{"action":"remove_feed","feed_id":3}`); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	c := h.dbCalls()[0]
	if !strings.Contains(c.sql, "DELETE FROM stay_nights WHERE ical_event_id IN") || !strings.Contains(c.sql, "DELETE FROM stay_ical_feeds WHERE id = $1") || c.args[0] != float64(3) && c.args[0] != int64(3) {
		t.Errorf("%.120q %v", c.sql, c.args)
	}
}

func TestChannelsNewExportLink(t *testing.T) {
	h := channelsHost(t)
	status, body := adminPost(t, "/admin/channels", nil, asOwner, `{"action":"new_export_link","room_type_id":"courtyard"}`)
	if status != http.StatusOK {
		t.Fatalf("%d %v", status, body)
	}
	link, _ := body["url"].(string)
	base, tok, _ := strings.Cut(link, "?token=")
	if base != "https://hotel.example.test/p/stay-booking/ical/courtyard" || len(tok) != 32 || strings.Contains(link, ".ics") {
		t.Errorf("url = %q", link)
	}
	if body["path"] != "/p/stay-booking/ical/courtyard" {
		t.Errorf("path = %v", body["path"])
	}
	if got := strings.Count(mustJSON(body), tok); got != 1 {
		t.Errorf("token appears %d times in the reply", got)
	}
	c := h.dbCalls()[0]
	if c.args[1] != tokenHash(tok) {
		t.Errorf("stored %v, want the hash of the token", c.args[1])
	}
	for _, a := range c.args {
		if a == tok {
			t.Error("clear token stored")
		}
	}

	// Without a known site address the reply carries the path only.
	h.entities = nil
	_, body = adminPost(t, "/admin/channels", nil, asOwner, `{"action":"new_export_link","room_type_id":"courtyard"}`)
	if link, _ := body["url"].(string); !strings.HasPrefix(link, "/p/stay-booking/ical/courtyard?token=") {
		t.Errorf("url without origin = %q", link)
	}
}

func TestChannelsUnknownActionAndRoom(t *testing.T) {
	channelsHost(t)
	if status, _ := adminPost(t, "/admin/channels", nil, asOwner, `{"action":"explode"}`); status != http.StatusBadRequest {
		t.Errorf("unknown action: %d", status)
	}
	if status, _ := adminPost(t, "/admin/channels", nil, asOwner, `not json`); status != http.StatusBadRequest {
		t.Errorf("bad body: %d", status)
	}
	if status, _ := adminPost(t, "/admin/channels", nil, asOwner, `{"action":"new_export_link","room_type_id":"a.ics"}`); status != http.StatusNotFound {
		t.Errorf("odd room id: %d", status)
	}
}

func TestChannelsEditorAndAnonymousAreRefused(t *testing.T) {
	h := channelsHost(t)
	posts := []string{
		`{"action":"save_feed","room_type_id":"courtyard","channel":"booking","url":"https://admin.booking.com/x"}`,
		`{"action":"remove_feed","feed_id":3}`, `{"action":"sync_feed","feed_id":3}`,
		`{"action":"new_export_link","room_type_id":"courtyard"}`,
	}
	for _, user := range []*struct{ name string }{{"editor"}, {"anonymous"}} {
		u := asEditor
		if user.name == "anonymous" {
			u = nil
		}
		if status, _ := adminGet(t, "/admin/channels", u, nil); status != http.StatusForbidden {
			t.Errorf("%s GET: %d", user.name, status)
		}
		for _, p := range posts {
			if status, _ := adminPost(t, "/admin/channels", nil, u, p); status != http.StatusForbidden {
				t.Errorf("%s POST %.30s: %d", user.name, p, status)
			}
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("%d db calls for refused requests", len(h.dbCalls()))
	}
}

func TestChannelsSyncFeedNow(t *testing.T) {
	h := newICalFetchHost(t)
	h.body = readTestdata(t, "booking.ics")
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM stay_ical_feeds WHERE id = $1), 'null'"):
			return `{"id":3,"room_type_id":"courtyard","url":"` + feedTestURL + `"}`, nil
		case strings.Contains(c.sql, "FROM stay_ical_feeds WHERE id = $1") && strings.Contains(c.sql, "last_ok_at"):
			return `{"id":3,"channel":"booking","host":"admin.booking.com","tail":".ics","last_ok_at":"2027-01-01T12:00:00Z","last_error":null,"last_count":2,"fail_count":0}`, nil
		}
		return inner(c)
	}
	status, body := adminPost(t, "/admin/channels", nil, asOwner, `{"action":"sync_feed","feed_id":3}`)
	if status != http.StatusOK || body["last_count"] != float64(2) || body["last_error"] != nil || body["fail_count"] != float64(0) {
		t.Fatalf("%d %v", status, body)
	}
	if h.fetches != 1 || len(h.sqls("INSERT INTO stay_ical_events")) != 2 {
		t.Errorf("fetches %d, upserts %d", h.fetches, len(h.sqls("INSERT INTO stay_ical_events")))
	}
	if strings.Contains(mustJSON(body), "booking.com") {
		t.Error("sync reply carries the address")
	}

	// A feed that does not exist is a 404, and nothing is fetched.
	h2 := newICalFetchHost(t)
	status, _ = adminPost(t, "/admin/channels", nil, asOwner, `{"action":"sync_feed","feed_id":99}`)
	if status != http.StatusNotFound || h2.fetches != 0 {
		t.Errorf("missing feed: %d, %d fetches", status, h2.fetches)
	}
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
