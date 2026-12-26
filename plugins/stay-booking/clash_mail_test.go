package main

import (
	"strings"
	"testing"
)

// clashMailHost is a text host that answers clashMailSQL with the given cell
// and has one clash email queued for event 1.
func clashMailHost(t *testing.T, cell string) *textHostT {
	h := newTextHost(t)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == clashMailSQL {
			return cell, nil
		}
		return inner(c)
	}
	h.nextID++
	h.queue = append(h.queue, &queuedMail{ID: h.nextID, Kind: mailOwnerChannelClash, RefID: 1})
	return h
}

func TestClashMailNamesRoomChannelNightsAndCodes(t *testing.T) {
	h := clashMailHost(t, `{"channel":"airbnb","room":"Casa Uno","first":"2027-03-15","end":"2027-03-18","codes":["AB12CD"]}`)
	h.drain(t)
	if len(h.sent) != 1 {
		t.Fatalf("%d mails, want 1", len(h.sent))
	}
	m := h.sent[0]
	if m.To != "desk@hotel.example" || !strings.Contains(m.Subject, "Casa Uno") {
		t.Errorf("mail = %q %q", m.To, m.Subject)
	}
	for _, want := range []string{"AB12CD", "15 March", "18 March", "Airbnb", "Casa Uno"} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("text lacks %q:\n%s", want, m.Text)
		}
	}
	for _, s := range []string{m.Subject, m.Text, m.HTML} {
		if strings.Contains(s, "http") {
			t.Errorf("the mail holds an address: %q", s)
		}
	}
}

func TestClashMailNothingToSend(t *testing.T) {
	for name, cell := range map[string]string{
		"no booking owns the nights": `{"channel":"airbnb","room":"Casa Uno","first":"2027-03-15","end":"2027-03-18","codes":[]}`,
		"event is gone":              `null`,
	} {
		h := clashMailHost(t, cell)
		h.drain(t)
		if len(h.sent) != 0 {
			t.Errorf("%s: %d mails sent", name, len(h.sent))
		}
	}
	h := clashMailHost(t, `{"channel":"airbnb","room":"Casa Uno","first":"2027-03-15","end":"2027-03-18","codes":["AB12CD"]}`)
	h.settings = `{"hotel_name":"Casa Azul"}`
	h.drain(t)
	if len(h.sent) != 0 {
		t.Errorf("%d mails without a contact email", len(h.sent))
	}
	lines := 0
	for _, l := range h.logs {
		if l == "stay-booking mail owner_channel_clash skipped: no contact email" {
			lines++
		}
	}
	if lines != 1 {
		t.Errorf("%d skip lines, want 1", lines)
	}
}
