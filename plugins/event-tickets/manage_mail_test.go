package main

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"testing"
)

const (
	cancelledOrder = `{"event_id":"p1","slot_id":5,"status":"%s","name":"Ana","email":"ana@example.com","anonymised":false,"total_cents":%d,"refunded_cents":%d,"currency":"EUR","tickets":[]}`
	movedOrder     = `{"event_id":"p1","slot_id":5,"status":"paid","name":"Ana","email":"ana@example.com","anonymised":false,"total_cents":8300,"currency":"EUR","tickets":[
{"code":"0123456789abcdef0123456789abcdef","type_name":"Adult"},{"code":"fedcba9876543210fedcba9876543210","type_name":"Child"}]}`
)

func composeCancelled(t *testing.T, status string, total, refunded int) outMail {
	t.Helper()
	h := newMailHost(t)
	h.entity = walkEntity
	h.order = fmt.Sprintf(cancelledOrder, status, total, refunded)
	fakeSlots(walkFacts)
	m, ok, err := compose(kindBookingCancelled, 7)
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	return m
}

func TestBookingCancelledMailTellsTheRefund(t *testing.T) {
	m := composeCancelled(t, "refunded", 8300, 8300)
	if m.Subject != "Cancelled: Old Harbour Walk, Fri 9 Jul 2027, 18:00 to 20:00" {
		t.Errorf("subject %q", m.Subject)
	}
	for _, body := range []string{html.UnescapeString(m.HTML), m.Text} {
		for _, want := range []string{"is cancelled, as you asked.", "All times are in Lisbon time.", formatMoney(8300, "EUR"), "5 to 10 days", "Pick another time"} {
			if !strings.Contains(body, want) {
				t.Errorf("lacks %q: %s", want, body)
			}
		}
		if strings.Contains(body, "Change or cancel") || strings.Contains(body, "/u/") {
			t.Errorf("no manage or unsubscribe link: %s", body)
		}
	}
}

func TestBookingCancelledMailWithoutARefund(t *testing.T) {
	m := composeCancelled(t, "cancelled", 8300, 0)
	if !strings.Contains(m.Text, "This booking is not refunded.") || strings.Contains(m.Text, "5 to 10 days") {
		t.Errorf("%s", m.Text)
	}
	m = composeCancelled(t, "cancelled", 0, 0)
	if strings.Contains(m.Text, "refund") || strings.Contains(m.Text, "goes back") {
		t.Errorf("a free booking has no money line: %s", m.Text)
	}
}

func TestBookingCancelledMailNeedsACancelledOrder(t *testing.T) {
	h := newMailHost(t)
	h.entity, h.order = walkEntity, strings.Replace(slotOrderJSON, `"slot_id":5`, `"slot_id":5,"status":"paid"`, 1)
	fakeSlots(walkFacts)
	if _, ok, err := compose(kindBookingCancelled, 7); ok || err != nil {
		t.Errorf("a live order: %v %v", ok, err)
	}
	h.order = `null`
	if _, ok, err := compose(kindBookingCancelled, 7); ok || err != nil {
		t.Errorf("a missing order: %v %v", ok, err)
	}
}

func TestBookingMovedMailCarriesTheTickets(t *testing.T) {
	h := newMailHost(t)
	h.entity, h.order = walkEntity, movedOrder
	fakeSlots(walkFacts)
	m, ok, err := compose(kindBookingMoved, 7)
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if m.Subject != "Moved: Old Harbour Walk, Fri 9 Jul 2027, 18:00 to 20:00" {
		t.Errorf("subject %q", m.Subject)
	}
	tickets := regexp.MustCompile(`https://example\.org/p/event-tickets/ticket/[0-9a-f]{32}\.[0-9a-f]{32}`)
	if n := len(tickets.FindAllString(m.Text, -1)); n != 3 {
		t.Errorf("%d ticket links, want 2 tickets and a calendar file: %s", n, m.Text)
	}
	for _, body := range []string{html.UnescapeString(m.HTML), m.Text} {
		for _, want := range []string{"is now on Fri 9 Jul 2027, 18:00 to 20:00.", "Your tickets stay the same.", "Ticket (Adult)", "Ticket (Child)", "Add to calendar", "/event.ics"} {
			if !strings.Contains(body, want) {
				t.Errorf("lacks %q: %s", want, body)
			}
		}
		if strings.Contains(body, "Change or cancel") || strings.Contains(body, "/u/") {
			t.Errorf("no manage or unsubscribe link: %s", body)
		}
	}
}

func TestBookingMovedMailNeedsALiveBookedTime(t *testing.T) {
	h := newMailHost(t)
	h.entity = walkEntity
	fakeSlots(walkFacts)
	for _, order := range []string{strings.Replace(movedOrder, `"paid"`, `"cancelled"`, 1), strings.Replace(movedOrder, `"slot_id":5`, `"slot_id":0`, 1), `null`} {
		h.order = order
		if _, ok, err := compose(kindBookingMoved, 7); ok || err != nil {
			t.Errorf("%s: %v %v", order, ok, err)
		}
	}
}

func TestReminderOfAMovedGuestIsDropped(t *testing.T) {
	h := newAutoHost(t)
	h.entity, h.order = walkEntity, slotOrderJSON
	fakeSlots(walkFacts)
	fixedNow(t, walkEve)
	// The queued reminder is for time 6, but the order moved to time 5.
	m, ok, err := composeSlotAuto(sendRow{ID: 3, Kind: "reminder", RefID: 6, OrderID: 7, EventID: "p1", Code: strings.Repeat("ab", 16)})
	if err != nil || ok || m.To != "" {
		t.Fatalf("%v %v %+v", ok, err, m)
	}
	if len(h.deletes) != 1 {
		t.Errorf("%d deletes, want the queued row removed", len(h.deletes))
	}
}
