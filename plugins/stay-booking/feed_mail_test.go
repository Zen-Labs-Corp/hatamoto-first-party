package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// feedMailHostT is a text host with one Airbnb feed of "Larch Cabin" whose
// failure state the fake keeps the way feedFailedSQL and feedOKSQL do.
type feedMailHostT struct {
	*textHostT
	fail    int
	alerted bool
	status  int // answer of the channel
	lastOK  string
	fetches int
	clock   time.Time
}

// read runs the feed cron once, then lets 15 minutes pass and sends what is queued.
func (h *feedMailHostT) read(t *testing.T) {
	t.Helper()
	runICal(newDeadline(icalBudget))
	h.clock = h.clock.Add(15 * time.Minute)
	h.drain(t)
}

func newFeedMailHost(t *testing.T) *feedMailHostT {
	h := &feedMailHostT{textHostT: newTextHost(t), status: 500, lastOK: "null"}
	h.clock = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	orig := now
	now = func() time.Time { return h.clock }
	t.Cleanup(func() { now = orig })
	queue := func(kind string) {
		h.nextID++
		h.queue = append(h.queue, &queuedMail{ID: h.nextID, Kind: kind, RefID: 1})
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM stay_ical_feeds WHERE next_due"):
			return `[{"id":1,"room_type_id":"larch","url":"https://p42-caldav.icloud.com/published/2/SECRETPATH"}]`, nil
		case c.sql == feedMailSQL:
			return fmt.Sprintf(`{"channel":"airbnb","room":"Larch Cabin","room_type_id":"larch","last_ok_at":%s,"last_error":"the channel answered an error","fail_count":%d,"alerted":%v}`,
				h.lastOK, h.fail, h.alerted), nil
		case c.sql == feedFailedSQL:
			h.fail++
			if !h.alerted && h.fail >= feedBrokenAfter {
				h.alerted = true
				queue(mailOwnerFeedBroken)
			}
			return "null", nil
		case c.sql == feedOKSQL:
			if h.alerted {
				queue(mailOwnerFeedRecovered)
			}
			h.fail, h.alerted, h.lastOK = 0, false, `"2027-01-01T12:00:00Z"`
			return "null", nil
		case strings.Contains(c.sql, "WITH act AS"):
			return "[]", nil
		}
		return inner(c)
	}
	db := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnHTTPFetch {
			return db(fn, args, out)
		}
		h.fetches++
		return jsonInto(fmt.Sprintf(`{"status":%d,"body":%s}`, h.status, jsonText("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nEND:VCALENDAR\r\n")), out)
	}
	return h
}

// TestFeedMailsSentOnce: three failed reads send one broken mail, ten more
// none, the next good read one recovered mail.
func TestFeedMailsSentOnce(t *testing.T) {
	h := newFeedMailHost(t)
	for i := 0; i < 3; i++ {
		h.read(t)
	}
	if len(h.sent) != 1 {
		t.Fatalf("%d mails after 3 failures, want 1", len(h.sent))
	}
	m := h.sent[0]
	if m.To != "desk@hotel.example" || m.Subject != "Calendar feed failing: Airbnb for Larch Cabin" {
		t.Errorf("mail = %q %q", m.To, m.Subject)
	}
	for _, want := range []string{"Larch Cabin", "Airbnb", "the channel answered an error", "Last good read: never", "Channels tab"} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("text lacks %q:\n%s", want, m.Text)
		}
	}
	for _, s := range []string{m.Subject, m.Text, m.HTML} {
		if strings.Contains(s, "https://") || strings.Contains(s, "SECRETPATH") {
			t.Errorf("the mail holds an address: %q", s)
		}
	}
	for i := 0; i < 10; i++ {
		h.read(t)
	}
	if len(h.sent) != 1 {
		t.Fatalf("%d mails after 13 failures, want 1", len(h.sent))
	}
	h.status = 200
	h.read(t)
	if len(h.sent) != 2 || h.sent[1].Subject != "Calendar feed working again: Airbnb for Larch Cabin" {
		t.Fatalf("mails after recovery = %+v", h.sent)
	}
	h.read(t)
	if len(h.sent) != 2 {
		t.Errorf("%d mails after a second good read, want 2", len(h.sent))
	}
}

func TestFeedMailNothingToSend(t *testing.T) {
	// No contact email: nothing is sent and one fixed line is logged.
	h := newFeedMailHost(t)
	h.settings = `{"hotel_name":"Casa Azul"}`
	h.fail, h.alerted = 3, true
	_ = enqueueFeedForTest(h, mailOwnerFeedBroken)
	h.drain(t)
	if len(h.sent) != 0 {
		t.Errorf("%d mails without a contact email", len(h.sent))
	}
	var lines int
	for _, l := range h.logs {
		if l == "stay-booking mail owner_feed_broken skipped: no contact email" {
			lines++
		} else if strings.Contains(l, "Larch") || strings.Contains(l, "icloud") {
			t.Errorf("log holds feed data: %q", l)
		}
	}
	if lines != 1 {
		t.Errorf("%d skip lines, want 1", lines)
	}

	// A broken entry that is stale because the feed recovered, and a recovered
	// entry for a feed that broke again: nothing.
	h = newFeedMailHost(t)
	_ = enqueueFeedForTest(h, mailOwnerFeedBroken)
	h.drain(t)
	h.alerted = true
	_ = enqueueFeedForTest(h, mailOwnerFeedRecovered)
	h.drain(t)
	if len(h.sent) != 0 {
		t.Errorf("%d mails for stale entries", len(h.sent))
	}
}

// enqueueFeedForTest puts a feed mail on the fake queue.
func enqueueFeedForTest(h *feedMailHostT, kind string) error {
	h.nextID++
	h.queue = append(h.queue, &queuedMail{ID: h.nextID, Kind: kind, RefID: 1})
	return nil
}

func TestFeedMailOwnerText(t *testing.T) {
	h := newFeedMailHost(t)
	h.texts["owner_feed_broken"] = `{"subject":"Feed down: {room} {code}","body":"Please look at {room}.\n\nGuest {guest} {link}"}`
	h.fail, h.alerted = 3, true
	_ = enqueueFeedForTest(h, mailOwnerFeedBroken)
	h.drain(t)
	if len(h.sent) != 1 {
		t.Fatalf("%d mails", len(h.sent))
	}
	m := h.sent[0]
	if m.Subject != "Feed down: Larch Cabin" || !strings.Contains(m.Text, "Please look at Larch Cabin.\n\nGuest\n\nChannel: Airbnb") ||
		!strings.Contains(m.Text, "Last good read: never") {
		t.Errorf("custom mail:\n%s\n%s", m.Subject, m.Text)
	}
}
