package main

import (
	"html"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

// recordCalls wraps the host and logs every call, in order.
func recordCalls(log *[]string) {
	inner := callHost
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		*log = append(*log, fn+" "+sql)
		return inner(fn, args, out)
	}
}

func TestComposeTimedKeepsEventsOnComposeAuto(t *testing.T) {
	newAutoHost(t)
	fixedNow(t, beforeGig)
	row := sendRow{Kind: "reminder", RefID: 0, OrderID: 7, EventID: "e1", Code: strings.Repeat("ab", 16)}
	var viaAuto, viaTimed []string
	recordCalls(&viaAuto)
	m1, ok1, err1 := composeAuto(row)
	newAutoHost(t)
	recordCalls(&viaTimed)
	m2, ok2, err2 := composeTimed(row)
	if err1 != nil || err2 != nil || !ok1 || !ok2 {
		t.Fatalf("%v %v %v %v", ok1, ok2, err1, err2)
	}
	if !reflect.DeepEqual(viaAuto, viaTimed) || len(viaAuto) == 0 {
		t.Errorf("host calls differ:\n%q\n%q", viaAuto, viaTimed)
	}
	if m1.To != m2.To || m1.Subject != m2.Subject { // the links differ: each host has its own signing key
		t.Error("the mail differs for ref_id 0")
	}
}

func TestSlotFanoutsWriteSlotRefs(t *testing.T) {
	h := newAutoHost(t)
	a := defaultAutomations()
	a.ReminderHours, a.Thanks = 24, true
	fanoutSlotReminders(a, never)
	fanoutSlotThanks(a, never)
	if len(h.inserts) != 2 {
		t.Fatalf("%d statements, want 2", len(h.inserts))
	}
	for i, kind := range []string{"reminder", "thanks"} {
		sql := h.inserts[i].sql
		for _, want := range []string{"'" + kind + "', sl.id, sl.entity_id", "o.slot_id = sl.id", "s.ref_id = sl.id", "sl.status <> 'cancelled'",
			"NOT EXISTS (SELECT 1 FROM unsubscribes", "ON CONFLICT DO NOTHING"} {
			if !strings.Contains(sql, want) {
				t.Errorf("%s statement lacks %q", kind, want)
			}
		}
	}
	if jsonText(h.inserts[0].args) != `[24,1000]` || jsonText(h.inserts[1].args) != `[1000]` {
		t.Errorf("args %s %s", jsonText(h.inserts[0].args), jsonText(h.inserts[1].args))
	}
}

func TestSlotFanoutsRespectTheSwitches(t *testing.T) {
	h := newAutoHost(t)
	a := defaultAutomations()
	a.Reminder, a.Thanks = false, false
	fanoutSlotReminders(a, never)
	fanoutSlotThanks(a, never)
	a.Reminder, a.Thanks = true, true
	over := func() bool { return true }
	fanoutSlotReminders(a, over)
	fanoutSlotThanks(a, over)
	if len(h.inserts) != 0 {
		t.Errorf("%d statements with the mails off or the budget used", len(h.inserts))
	}
}

func TestZoneCityAndSlotZone(t *testing.T) {
	lis, _ := time.LoadLocation("Europe/Lisbon")
	ba, _ := time.LoadLocation("America/Argentina/Buenos_Aires")
	if zoneCity(lis) != "Lisbon" || zoneCity(ba) != "Buenos Aires" || zoneCity(time.UTC) != "UTC" {
		t.Errorf("%q %q %q", zoneCity(lis), zoneCity(ba), zoneCity(time.UTC))
	}
	cases := []struct {
		f    slotFacts
		e    slotEntry
		want string
	}{
		{slotFacts{TZ: "Europe/Lisbon"}, slotEntry{TimeZone: "Asia/Tokyo"}, "Europe/Lisbon"},
		{slotFacts{}, slotEntry{TimeZone: "Asia/Tokyo"}, "Asia/Tokyo"},
		{slotFacts{TZ: "Nowhere/Land"}, slotEntry{TimeZone: "Asia/Tokyo"}, "Asia/Tokyo"},
		{slotFacts{}, slotEntry{}, "UTC"},
	}
	for _, c := range cases {
		if got := slotZone(c.f, c.e).String(); got != c.want {
			t.Errorf("%+v %+v: %s, want %s", c.f, c.e, got, c.want)
		}
	}
}

// composeWalkMail composes the reminder or thank-you of the walk order at now.
func composeWalkMail(t *testing.T, kind, entity, settings string, at time.Time) (outMail, bool) {
	t.Helper()
	h := newAutoHost(t)
	h.entity, h.order, h.settings = entity, slotOrderJSON, settings
	fakeSlots(walkFacts)
	fixedNow(t, at)
	m, ok, err := composeSlotAuto(sendRow{ID: 3, Kind: kind, RefID: 5, OrderID: 7, EventID: "p1", Code: strings.Repeat("ab", 16)})
	if err != nil {
		t.Fatal(err)
	}
	return m, ok
}

var (
	walkEve   = time.Date(2027, 7, 8, 17, 30, 0, 0, time.UTC) // 23.5 hours before the walk
	walkAfter = time.Date(2027, 7, 9, 19, 30, 0, 0, time.UTC) // after it ended
)

func TestSlotReminderHasTheMeetingPointAndLinks(t *testing.T) {
	m, ok := composeWalkMail(t, "reminder", walkEntity, `{}`, walkEve)
	if !ok {
		t.Fatal("not sent")
	}
	ics := regexp.MustCompile(`https://example\.org/p/event-tickets/ticket/[0-9a-f]{32}\.[0-9a-f]{32}/event\.ics`)
	for _, body := range []string{html.UnescapeString(m.HTML), m.Text} {
		for _, want := range []string{"Fri 9 Jul 2027, 18:00 to 20:00", "All times are in Lisbon time.", "Meet at Lighthouse steps, Quay Street 4, Old Town.", "Look for the green flag.",
			"Open in maps: ", "https://www.openstreetmap.org/search?query=Quay+Street+4+Lisbon", "Add to calendar"} {
			if !strings.Contains(body, want) {
				t.Errorf("lacks %q: %s", want, body)
			}
		}
		if got := ics.FindAllString(body, -1); len(got) < 1 {
			t.Errorf("no calendar link: %s", body)
		}
	}
	if strings.Count(m.Text, "Add to calendar") != 1 {
		t.Errorf("one calendar link: %s", m.Text)
	}
}

func TestSlotReminderWithoutAMeetingPoint(t *testing.T) {
	m, ok := composeWalkMail(t, "reminder", strings.Replace(walkEntity, `"meeting_point"`, `"other"`, 1), `{}`, walkEve)
	if !ok {
		t.Fatal("not sent")
	}
	for _, body := range []string{m.HTML, m.Text} {
		if strings.Contains(body, "Meet at") || strings.Contains(body, "Open in maps") {
			t.Errorf("no meeting block: %s", body)
		}
		if !strings.Contains(body, "Lisbon time") || !strings.Contains(body, "Add to calendar") {
			t.Errorf("time and calendar stay: %s", body)
		}
	}
}

func TestSlotThanksCarriesTheReviewLinkOnlyWhenSet(t *testing.T) {
	m, ok := composeWalkMail(t, "thanks", walkEntity, `{"review_url":"https://reviews.example.org/walk"}`, walkAfter)
	if !ok {
		t.Fatal("not sent")
	}
	for _, body := range []string{m.HTML, m.Text} {
		for _, want := range []string{"Tell others how it went:", "Leave a review", "https://reviews.example.org/walk"} {
			if !strings.Contains(body, want) {
				t.Errorf("lacks %q: %s", want, body)
			}
		}
		if strings.Contains(body, "Meet at") || strings.Contains(body, "event.ics") {
			t.Errorf("the thank-you has no meeting block or calendar link: %s", body)
		}
	}
	for _, raw := range []string{`{}`, `{"review_url":"http://reviews.example.org/walk"}`} {
		m, ok := composeWalkMail(t, "thanks", walkEntity, raw, walkAfter)
		if !ok || strings.Contains(m.Text, "review") || strings.Contains(m.HTML, "review") {
			t.Errorf("%s: no review link: %s", raw, m.Text)
		}
	}
}
