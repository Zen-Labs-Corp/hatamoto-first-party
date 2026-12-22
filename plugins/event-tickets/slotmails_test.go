package main

import (
	"reflect"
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
