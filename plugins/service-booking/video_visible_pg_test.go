package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// A video booking shows as Video on the day list and in the booking detail,
// never with the link; an in-person booking adds nothing to the day row.
func TestPGVideoBookingVisibleToStaff(t *testing.T) {
	e := videoSalon(t, "either")
	v := holdForm([]string{"cut"}, "", "2027-01-15", holdSlot, raceFormToken(t))
	v.Set("mode", "video")
	hold := postHold(t, v)
	if done := postDetails(t, detailsForm(hold.Query().Get("t"), nil)); done.Path != pathConfirmed {
		t.Fatalf("details = %s", done)
	}
	id := int64(count(t, e, `SELECT id FROM sbk_bookings WHERE mode = 'video'`))
	code, body := adminGet(t, "/admin/day", asEditor, map[string][]string{"date": {"2027-01-15"}})
	if code != http.StatusOK {
		t.Fatalf("day = %d %v", code, body)
	}
	var item map[string]any
	for _, c := range body["staff"].([]any) {
		for _, it := range c.(map[string]any)["items"].([]any) {
			if m := it.(map[string]any); m["kind"] == "booking" {
				item = m
			}
		}
	}
	if item == nil || item["mode"] != "video" {
		t.Fatalf("day item = %v", item)
	}
	code, body = adminRequestID(t, "editor", itoa(id))
	b, _ := body["booking"].(map[string]any)
	if code != http.StatusOK || b["mode"] != "video" {
		t.Errorf("detail = %d %v", code, body)
	}
	if s := fmt.Sprint(body); strings.Contains(s, "meet.") || strings.Contains(s, "video_link") {
		t.Error("the detail carries a link")
	}
}
