package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func pageIn(path string, q map[string]string) sdk.PageContext {
	return sdk.PageContext{Path: path, Query: q, Blocks: []sdk.Block{
		{ID: "intro", Type: "text"},
		{ID: "ph", Type: "content", Title: "Book", Fields: map[string]any{"anchor": "table-booking"}},
	}}
}

// placed returns the block the filter put on the page and fails when the page
// has no such block.
func placed(t *testing.T, out sdk.PageContext, typ string) sdk.Block {
	t.Helper()
	if len(out.Blocks) != 2 || out.Blocks[0].Type != "text" {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	b := out.Blocks[1]
	if b.Type != typ || b.ID != "ph" || b.Title != "Book" {
		t.Fatalf("placeholder block = %+v, want %s keeping id and title", b, typ)
	}
	return b
}

func TestReserveListsTimesFromQuery(t *testing.T) {
	h := newFlowHost(t, nil)
	out, err := pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15", "party": "2"}))
	if err != nil {
		t.Fatal(err)
	}
	b := placed(t, out, "tb_slots")
	// Reading the page is GET only: it reads and never writes.
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH p AS") || strings.Contains(c.sql, "INSERT INTO tb_holds") {
			t.Errorf("the page wrote: %.60q", c.sql)
		}
	}
	html := renderSection(t, "tb_slots", b.Content)
	if n := strings.Count(html, `action="/p/table-booking/book/hold"`); n != 9 {
		t.Errorf("%d time forms, want 9 (19:00 to 21:00)", n)
	}
	for _, want := range []string{`name="time" value="19:00"`, `name="time" value="21:00"`, `name="service" value="1"`, `name="date" value="2027-01-15"`,
		`<input type="radio" name="area" value="" checked>`, `<input type="radio" name="area" value="inside">`} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	// The form token is signed with the plugin key; it ages in before it is accepted.
	ft, _ := b.Content["ft"].(string)
	setNow(t, now().Add(10*time.Second))
	if !tokenFresh(bytes.Repeat([]byte{0xab}, 32), ft) {
		t.Errorf("ft = %q is not a fresh token", ft)
	}
	if len(html) > 1<<20 {
		t.Errorf("content of %d bytes", len(html))
	}
}

func TestReserveAreaFilterAndStepMessage(t *testing.T) {
	newFlowHost(t, nil)
	out, _ := pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15", "party": "2", "area": "inside", "step": "taken"}))
	b := placed(t, out, "tb_slots")
	html := renderSection(t, "tb_slots", b.Content)
	if !strings.Contains(html, `<input type="radio" name="area" value="inside" checked>`) || !strings.Contains(html, "That time was just taken.") {
		t.Errorf("area or message missing: %s", markup(html))
	}
	out, _ = pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15", "party": "2", "step": "<script>alert(1)</script>"}))
	if html := renderSection(t, "tb_slots", placed(t, out, "tb_slots").Content); strings.Contains(html, "alert") || strings.Contains(html, `role="status"`) {
		t.Error("an unknown step code is echoed")
	}
	// An unknown area code falls back to any.
	out, _ = pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15", "party": "2", "area": "rooftop"}))
	if html := renderSection(t, "tb_slots", placed(t, out, "tb_slots").Content); !strings.Contains(html, `value="" checked>`) {
		t.Error("an unknown area is not treated as any")
	}
}

func TestReserveOtherPathNoHostCall(t *testing.T) {
	h := newFlowHost(t, nil)
	for _, path := range []string{"/", "/reserve/other", "/gift-cards/other", "/my-booking", "/p/table-booking/slots"} {
		in := pageIn(path, nil)
		out, err := pageFilter(in)
		if err != nil || out.Blocks[1].Type != "content" {
			t.Errorf("%s: %+v %v", path, out.Blocks, err)
		}
	}
	if len(h.calls)+len(h.entityCalls) != 0 {
		t.Errorf("host calls for other paths: %v", h.calls)
	}
}

func TestReserveFailsOpenOnHostError(t *testing.T) {
	h := newFlowHost(t, nil)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH svc AS") {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return inner(c)
	}
	out, err := pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15"}))
	if err != nil || out.Blocks[1].Type != "content" || out.Blocks[1].Fields["anchor"] != "table-booking" {
		t.Errorf("host error: %+v %v", out.Blocks, err)
	}
	// Settings that cannot be read, and a panic, leave the page too.
	callHost = func(string, any, any) error { return &sdk.HostError{Code: sdk.ErrUnavailable} }
	if out, _ := pageFilter(pageIn("/reserve", nil)); out.Blocks[1].Type != "content" {
		t.Errorf("settings error: %+v", out.Blocks)
	}
	callHost = func(string, any, any) error { panic("boom") }
	if out, err := pageFilter(pageIn("/reserve", nil)); err != nil || out.Blocks[1].Type != "content" {
		t.Errorf("panic: %+v %v", out.Blocks, err)
	}
}

func TestReservePartyAboveLimit(t *testing.T) {
	h := newFlowHost(t, nil)
	out, _ := pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15", "party": "9"}))
	b := placed(t, out, "tb_notice")
	if b.Content["back"] != "/enquire?date=2027-01-15&party=9" {
		t.Errorf("enquiry link = %v", b.Content["back"])
	}
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH svc AS") {
			t.Error("availability was read for a party above the limit")
		}
	}
	// Within the limit, the page offers the enquiry line with the next party size.
	out, _ = pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15", "party": "8"}))
	c := placed(t, out, "tb_slots").Content
	if c["enquire_href"] != "/enquire?date=2027-01-15&party=9" || c["enquire_text"] != "9 or more?" {
		t.Errorf("enquiry line = %v %v", c["enquire_text"], c["enquire_href"])
	}
}

func bookingJSON(status string, extra string) string {
	return `{"id":9,"status":"` + status + `","ref":"TB-1001","service_id":1,"service_name":"Dinner","area_name":"Inside","starts":1799000000,"ends":1799005400,"party":4,"name":"Ana Reis","email":"ana@example.com"` + extra + `}`
}

func TestDetailsStatuses(t *testing.T) {
	tok := strings.Repeat("a", 32)
	h := newFlowHost(t, nil)
	run := func(booking string, q map[string]string) sdk.Block {
		h.booking = booking
		out, err := pageFilter(pageIn("/reserve/details", q))
		if err != nil {
			t.Fatal(err)
		}
		return out.Blocks[1]
	}
	if b := run("null", map[string]string{"t": tok}); b.Type != "tb_notice" || b.Content["title"] != "Booking not found" {
		t.Errorf("unknown token: %+v", b)
	}
	if b := run("null", map[string]string{"t": "not-a-token"}); b.Type != "tb_notice" || b.Content["title"] != "Booking not found" {
		t.Errorf("malformed token: %+v", b)
	}
	b := run(bookingJSON("held", `,"confirm_text":"I accept the terms"`), map[string]string{"t": tok, "step": "email"})
	if b.Type != "tb_details" || b.Content["t"] != tok || b.Content["confirm_text"] != "I accept the terms" || b.Content["message"] != "Please give a valid email address." {
		t.Errorf("held: %+v", b)
	}
	if !strings.Contains(fmt.Sprint(b.Content["party_label"]), "Table for 4, inside") || !strings.HasPrefix(fmt.Sprint(b.Content["until_label"]), "until ") {
		t.Errorf("labels: %v %v", b.Content["party_label"], b.Content["until_label"])
	}
	b = run(bookingJSON("confirmed", ""), map[string]string{"t": tok})
	if b.Type != "tb_notice" || b.Content["back"] != "/reserve/confirmed?t="+tok {
		t.Errorf("confirmed: %+v", b)
	}
	for _, status := range []string{"expired", "cancelled"} {
		b = run(bookingJSON(status, ""), map[string]string{"t": tok})
		back, _ := b.Content["back"].(string)
		if b.Type != "tb_notice" || !strings.HasPrefix(back, "/reserve?") || !strings.Contains(back, "party=4") || !strings.Contains(back, "date=") {
			t.Errorf("%s: %+v", status, b)
		}
	}
}

func TestConfirmedLinks(t *testing.T) {
	tok := strings.Repeat("a", 32)
	h := newFlowHost(t, nil)
	h.settings = `{"timezone":"Europe/Lisbon","venue_name":"Osteria Marea","address":"1 Harbour Street","reminder_hours_before":24}`
	h.booking = bookingJSON("confirmed", "")
	// The booking is a month away, so the reminder line is shown.
	setNow(t, time.Unix(1799000000, 0).Add(-30*24*time.Hour))
	out, _ := pageFilter(pageIn("/reserve/confirmed", map[string]string{"t": tok}))
	b := placed(t, out, "tb_confirmed")
	key := bytes.Repeat([]byte{0xab}, 32)
	wantICS := "/p/table-booking/ics/" + icsToken(key, tok)
	if b.Content["ics_href"] != wantICS || b.Content["manage_href"] != "/my-reservation?t="+tok {
		t.Errorf("links = %v %v", b.Content["ics_href"], b.Content["manage_href"])
	}
	if strings.Contains(fmt.Sprint(b.Content["ics_href"]), tok) {
		t.Error("the calendar link carries the manage secret")
	}
	if b.Content["heading"] != "You're booked, Ana." || b.Content["ref"] != "TB-1001" || b.Content["address"] != "1 Harbour Street" {
		t.Errorf("content = %v", b.Content)
	}
	if rt, _ := b.Content["reminder_text"].(string); !strings.Contains(rt, "morning") && !strings.Contains(rt, "afternoon") && !strings.Contains(rt, "evening") {
		t.Errorf("reminder = %q", rt)
	}
	html := renderSection(t, "tb_confirmed", b.Content)
	if !strings.Contains(html, wantICS) {
		t.Error("the section does not link the calendar file")
	}
	// Booked inside the reminder window: no reminder promised.
	setNow(t, time.Unix(1799000000, 0).Add(-2*time.Hour))
	out, _ = pageFilter(pageIn("/reserve/confirmed", map[string]string{"t": tok}))
	if _, ok := placed(t, out, "tb_confirmed").Content["reminder_text"]; ok {
		t.Error("a reminder is promised inside the window")
	}
	// A held booking is sent back to the form, an unknown one gets the same notice as ever.
	h.booking = bookingJSON("held", "")
	out, _ = pageFilter(pageIn("/reserve/confirmed", map[string]string{"t": tok}))
	if b := placed(t, out, "tb_notice"); b.Content["back"] != "/reserve/details?t="+tok {
		t.Errorf("held: %+v", b.Content)
	}
	h.booking = "null"
	out, _ = pageFilter(pageIn("/reserve/confirmed", map[string]string{"t": tok}))
	if b := placed(t, out, "tb_notice"); b.Content["title"] != "Booking not found" {
		t.Errorf("unknown: %+v", b.Content)
	}
}

// TestReserveDSTDay: on the day the clocks go forward in Lisbon the page lists
// 20:15 as 20:15 and a booking at 19:15 UTC shows 20:15.
func TestReserveDSTDay(t *testing.T) {
	newFlowHost(t, nil)
	setNow(t, time.Date(2027, 3, 20, 9, 0, 0, 0, time.UTC))
	out, _ := pageFilter(pageIn("/reserve", map[string]string{"date": "2027-03-28", "party": "2"}))
	b := placed(t, out, "tb_slots")
	html := renderSection(t, "tb_slots", b.Content)
	if n := strings.Count(html, `action="/p/table-booking/book/hold"`); n != 9 || !strings.Contains(html, `name="time" value="20:15"`) {
		t.Errorf("%d forms; 20:15 listed = %v", n, strings.Contains(html, `value="20:15"`))
	}
	if got := whenLabel(time.Date(2027, 3, 28, 19, 15, 0, 0, time.UTC), lisbon); got != "Sun 28 Mar, 20:15" {
		t.Errorf("label = %q", got)
	}
}

func TestPageHooksRegistered(t *testing.T) {
	if stepPage("/reserve") == nil || stepPage("/reserve/details") == nil || stepPage("/reserve/confirmed") == nil || stepPage("/enquire") == nil || stepPage("/enquire/sent") == nil || stepPage("/x") != nil {
		t.Error("stepPage does not cover exactly the engine pages")
	}
}
