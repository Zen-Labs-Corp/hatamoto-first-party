package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
)

// Where a visit happens. A service without a rule is at the business.
const (
	locBusiness = "at_business"
	locCustomer = "at_customer"
	maxWindows  = 6
)

// arrivalWindow is one arrival window of a visit at the customer's address:
// the customer sees the label, never the start of the visit inside it.
type arrivalWindow struct {
	Label string `json:"label"` // 1..40 runes
	Start string `json:"start"` // "HH:MM", multiple of 5
	End   string `json:"end"`   // "HH:MM" or "24:00", after Start
}

var defaultWindows = []arrivalWindow{
	{"8am to 12pm", "08:00", "12:00"},
	{"12pm to 4pm", "12:00", "16:00"},
}

// sameWindows reports whether two lists are equal.
func sameWindows(a, b []arrivalWindow) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// validWindows returns "" when ws is a usable list: 1 to 6 windows with a
// label, sorted by start, none overlapping.
func validWindows(ws []arrivalWindow) string {
	if len(ws) < 1 || len(ws) > maxWindows {
		return "a visit needs 1 to 6 arrival windows"
	}
	prevEnd := 0
	for _, w := range ws {
		n := utf8.RuneCountInString(w.Label)
		start, ok1 := parseClock(w.Start)
		end, ok2 := parseClock(w.End)
		switch {
		case n < 1 || n > 40:
			return "an arrival window label is 1 to 40 characters"
		case !ok1 || !ok2 || start >= end || start == 1440:
			return "an arrival window starts and ends on 5 minutes and ends after it starts"
		case start < prevEnd:
			return "arrival windows are in order and do not overlap"
		}
		prevEnd = end
	}
	return ""
}

// windowsOrDefault reads the stored windows; NULL or anything unusable is the
// defaults, so a bad row never breaks a page.
func windowsOrDefault(raw json.RawMessage) []arrivalWindow {
	var ws []arrivalWindow
	if len(raw) == 0 || json.Unmarshal(raw, &ws) != nil || validWindows(ws) != "" {
		return defaultWindows
	}
	return ws
}

// engineWindows turns validated windows into the engine's minutes.
func engineWindows(ws []arrivalWindow) []slots.Window {
	out := make([]slots.Window, 0, len(ws))
	for _, w := range ws {
		start, _ := parseClock(w.Start)
		end, _ := parseClock(w.End)
		out = append(out, slots.Window{Label: w.Label, StartMin: start, EndMin: end})
	}
	return out
}

// windowCandidates is every (start, person) that can take a visit in window w
// of day: the earliest start first, the people of a start in team order. The
// caller tries them in turn; a lost race moves on to the next.
func windowCandidates(in slots.Input, w slots.Window, day time.Time) []slots.Slot {
	var out []slots.Slot
	for _, first := range slots.InWindow(slots.Day(in, day), w, in.Loc) {
		out = append(out, slots.At(in, first.Start)...)
	}
	return out
}

// ampmText is a local time as "8am", "12pm" or "8:30am".
func ampmText(t time.Time, loc *time.Location) string {
	l := t.In(loc)
	h, suffix := l.Hour()%12, "am"
	if l.Hour() >= 12 {
		suffix = "pm"
	}
	if h == 0 {
		h = 12
	}
	if l.Minute() == 0 {
		return strconv.Itoa(h) + suffix
	}
	return fmt.Sprintf("%d:%02d%s", h, l.Minute(), suffix)
}

// windowText is "8am to 12pm": what the customer is told, never the start.
func windowText(start, end time.Time, loc *time.Location) string {
	return ampmText(start, loc) + " to " + ampmText(end, loc)
}

// oneLine keeps a typed value on one line: control characters become spaces.
func oneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

// windowAt is the bounds of the window of raw (the stored windows of the
// service) that holds start, nil when none does.
func windowAt(raw json.RawMessage, start time.Time, loc *time.Location) *[2]time.Time {
	ws := engineWindows(windowsOrDefault(raw))
	i := slots.WindowOf(ws, start, loc)
	if i < 0 {
		return nil
	}
	l := start.In(loc)
	ws0, we := ws[i].Bounds(time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC), loc)
	return &[2]time.Time{ws0, we}
}
