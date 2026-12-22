package main

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func getICS(t *testing.T, tok string) (status int, headers map[string]string, body string) {
	t.Helper()
	r := publicGet(t, "/ticket/{token}/event.ics", map[string]string{"token": tok}, nil)
	return r.Status, r.Headers, r.Body
}

func TestTicketICSOfABookedTime(t *testing.T) {
	h := newTicketHost(t)
	h.ticket, h.entity = slotHolderRow, walkEntity
	fakeSlots(walkFacts)
	fixedNow(t, time.Date(2027, 7, 1, 8, 30, 0, 0, time.UTC))
	tok := h.token(t, kindTicket)
	status, hdr, body := getICS(t, tok)
	if status != 200 {
		t.Fatalf("status %d: %s", status, body)
	}
	for k, v := range map[string]string{"Content-Type": "text/calendar; charset=utf-8", "Content-Disposition": `attachment; filename="booking.ics"`, "Cache-Control": "no-store, private"} {
		if hdr[k] != v {
			t.Errorf("%s = %q, want %q", k, hdr[k], v)
		}
	}
	if strings.Contains(strings.ReplaceAll(body, "\r\n", ""), "\n") || !strings.HasSuffix(body, "END:VCALENDAR\r\n") || !strings.HasPrefix(body, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n") {
		t.Errorf("CRLF line ends only: %q", body)
	}
	unfolded := strings.ReplaceAll(body, "\r\n ", "")
	for _, want := range []string{"DTSTART:20270709T170000Z\r\n", "DTEND:20270709T190000Z\r\n", "DTSTAMP:20270701T083000Z\r\n", "SUMMARY:Old Harbour Walk\r\n",
		`LOCATION:Quay Street 4\, Old Town` + "\r\n", `DESCRIPTION:Look for the green flag.\nhttps://example.org/p/event-tickets/ticket/` + tok + "\r\n",
		"UID:5-0123456789abcdef@event-tickets\r\n", "METHOD:PUBLISH\r\n"} {
		if !strings.Contains(unfolded, want) {
			t.Errorf("lacks %q: %q", want, unfolded)
		}
	}
	if strings.Contains(body, "Ana") || strings.Contains(body, "example.com") || strings.Count(body, "@") != 1 {
		t.Errorf("no holder name or address: %s", body)
	}
}

func TestTicketICSRefusals(t *testing.T) {
	h := newTicketHost(t)
	h.entity = walkEntity
	fakeSlots(walkFacts)
	tok := h.token(t, kindTicket)
	h.ticket = slotHolderRow
	if status, _, body := getICS(t, flipTok(tok)); status != 404 || strings.Contains(body, "BEGIN") {
		t.Errorf("forged token: %d", status)
	}
	h.ticket = holderRow // a plain event ticket
	if status, _, _ := getICS(t, tok); status != 404 {
		t.Errorf("plain ticket: %d", status)
	}
	for _, st := range []string{"refunded", "cancelled", "pending", "expired"} {
		h.ticket = strings.Replace(slotHolderRow, `"active"`, `"`+st+`"`, 1)
		if status, _, _ := getICS(t, tok); status != 404 {
			t.Errorf("%s ticket: %d", st, status)
		}
	}
	h.ticket = "null"
	if status, _, _ := getICS(t, tok); status != 404 {
		t.Errorf("unknown ticket: %d", status)
	}
	h.ticket = slotHolderRow
	fakeSlots(strings.Replace(walkFacts, `"open"`, `"cancelled"`, 1))
	if status, _, _ := getICS(t, tok); status != 404 {
		t.Errorf("cancelled time: %d", status)
	}
	fakeSlots("null")
	if status, _, _ := getICS(t, tok); status != 404 {
		t.Errorf("slot gone: %d", status)
	}
}

func TestTicketICSHostErrorSaysLater(t *testing.T) {
	h := newTicketHost(t)
	h.ticket, h.entity = slotHolderRow, walkEntity
	fakeSlots(walkFacts)
	inner := callHost
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		if sql, _ := a["sql"].(string); strings.Contains(sql, "FROM slots sl LEFT JOIN schedules") {
			return errors.New("db: connection refused at 10.0.0.1")
		}
		return inner(fn, args, out)
	}
	status, _, body := getICS(t, h.token(t, kindTicket))
	if status != 503 || body != laterError {
		t.Errorf("%d %q", status, body)
	}
}

func TestICSFoldsLongLinesOnCharacterBoundaries(t *testing.T) {
	desc := strings.Repeat("é", 100) + strings.Repeat("a, b; ", 20)
	body := icsEvent(icsIn{UID: "1-x@event-tickets", Summary: "Walk", Description: desc,
		Start: time.Date(2027, 7, 9, 17, 0, 0, 0, time.UTC), End: time.Date(2027, 7, 9, 19, 0, 0, 0, time.UTC), Stamp: time.Date(2027, 7, 1, 0, 0, 0, 0, time.UTC)})
	for _, l := range strings.Split(strings.TrimSuffix(body, "\r\n"), "\r\n") {
		if len(l) > 75 || !utf8.ValidString(l) {
			t.Errorf("line of %d octets or broken UTF-8: %q", len(l), l)
		}
	}
	unfolded := strings.ReplaceAll(body, "\r\n ", "")
	if !strings.Contains(unfolded, "DESCRIPTION:"+strings.Repeat("é", 100)+strings.Repeat(`a\, b\; `, 20)+"\r\n") {
		t.Errorf("unfolding does not give the text back: %q", unfolded)
	}
	if !regexp.MustCompile(`(?m)^ \S`).MatchString(body) {
		t.Error("a continuation starts with one space")
	}
}

func TestICSEscape(t *testing.T) {
	if got := icsEscape("a\\b;c,d\ne\r\nf"); got != `a\\b\;c\,d\ne\nf` {
		t.Errorf("%q", got)
	}
	if got := icsFold(strings.Repeat("x", 75)); got != strings.Repeat("x", 75)+"\r\n" {
		t.Errorf("75 octets stay on one line: %q", got)
	}
	if got := icsFold(strings.Repeat("x", 76)); got != strings.Repeat("x", 75)+"\r\n x\r\n" {
		t.Errorf("%q", got)
	}
}
