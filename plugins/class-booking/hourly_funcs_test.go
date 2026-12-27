package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func roomPriceHost(t *testing.T, cell string) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == roomFromPriceSQL {
			return cell, nil
		}
		return "null", nil
	}
	return h
}

func TestRoomFromPriceFunc(t *testing.T) {
	h := roomPriceHost(t, `2500`)
	if got := runFunc(t, "room_from_price", `["space-canal"]`); got != "from EUR 25 an hour" {
		t.Errorf("got %q", got)
	}
	if len(h.calls) != 1 || h.calls[0].args[0] != "space-canal" {
		t.Errorf("calls %+v", h.calls)
	}
	assertGuardWords(t, h.calls[0].sql)
	roomPriceHost(t, `2550`)
	if got := runFunc(t, "room_from_price", `["space-canal"]`); got != "from EUR 25.50 an hour" {
		t.Errorf("fraction: %q", got)
	}
	// An unlinked entry, and a free room, print nothing.
	for name, cell := range map[string]string{"unlinked": `null`, "free": `0`} {
		roomPriceHost(t, cell)
		if got := runFunc(t, "room_from_price", `["space-canal"]`); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestRoomFromPriceFuncFailsEmpty(t *testing.T) {
	for name, args := range map[string]string{"no args": `[]`, "two args": `["a","b"]`, "not a string": `[7]`, "path": `["/x/y"]`, "long": `["` + strings.Repeat("a", 65) + `"]`, "empty": `[""]`} {
		h := roomPriceHost(t, `2500`)
		if got := runFunc(t, "room_from_price", args); got != "" {
			t.Errorf("%s: %q", name, got)
		}
		if len(h.calls) != 0 {
			t.Errorf("%s: host called %+v", name, h.calls)
		}
	}
	h := roomPriceHost(t, `2500`)
	h.answer = func(call) (string, error) { panic("boom") }
	if got := runFunc(t, "room_from_price", `["space-canal"]`); got != "" {
		t.Errorf("panic: %q", got)
	}
}

// A host failure is returned, so the host does not cache an empty answer.
func TestRoomFromPriceFuncReportsHostFailure(t *testing.T) {
	h := roomPriceHost(t, `2500`)
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if out, err := guest.Handle(guest.FuncExport("room_from_price"), []byte(`["space-canal"]`)); err == nil || len(out) != 0 {
		t.Errorf("db error: out %q err %v", out, err)
	}
	h = roomPriceHost(t, `2500`)
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	if out, err := guest.Handle(guest.FuncExport("room_from_price"), []byte(`["space-canal"]`)); err == nil || len(out) != 0 {
		t.Errorf("settings error: out %q err %v", out, err)
	}
}

func TestRoomBookingSection(t *testing.T) {
	got := renderSection(t, "room_booking", map[string]any{"space": "space-canal"})
	want := `<p class="cb cb-room-book">from EUR 25 an hour <a href="/meeting-rooms?room=space-canal">Book this room</a></p>`
	if strings.TrimSpace(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
	for name, content := range map[string]map[string]any{"no space": {}, "empty space": {"space": ""}, "unlinked": {"space": "none"}, "other key": {"room": "space-canal"}} {
		if got := strings.TrimSpace(renderSection(t, "room_booking", content)); got != "" {
			t.Errorf("%s: got %q, want nothing", name, got)
		}
	}
	// Without content at all the section prints nothing either.
	tpl := parseSection(t, "sections/room_booking.html")
	var sb strings.Builder
	if err := tpl.ExecuteTemplate(&sb, "section-room_booking", map[string]any{"Type": "room_booking"}); err != nil || strings.TrimSpace(sb.String()) != "" {
		t.Errorf("no content: %q %v", sb.String(), err)
	}
}
