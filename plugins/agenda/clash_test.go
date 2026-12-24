package main

import (
	"fmt"
	"testing"
)

func sess(id, day, start, end, room string, speakers ...string) sessionRow {
	r := sessionRow{EntryID: id, Room: room, Kind: "session", SpeakerIDs: speakers}
	if day != "" {
		r.Day = &day
		r.StartMin, r.EndMin = clockMinutes(start), clockMinutes(end)
	}
	return r
}

func kinds(cs []clash) (room, speaker int) {
	for _, c := range cs {
		if c.Kind == "room" {
			room++
		} else {
			speaker++
		}
	}
	return
}

func TestFindClashes(t *testing.T) {
	brk := sess("brk", "2026-06-03", "10:00", "12:00", "")
	brk.Kind = "break"
	cases := []struct {
		name         string
		rows         []sessionRow
		room, person int
	}{
		{"room overlap", []sessionRow{sess("a", "2026-06-03", "10:30", "11:15", "Room 2"), sess("b", "2026-06-03", "11:00", "11:30", "Room 2")}, 1, 0},
		{"back to back", []sessionRow{sess("a", "2026-06-03", "10:00", "10:30", "Room 2"), sess("b", "2026-06-03", "10:30", "11:00", "Room 2")}, 0, 0},
		{"different days", []sessionRow{sess("a", "2026-06-03", "10:00", "11:00", "Room 2"), sess("b", "2026-06-04", "10:00", "11:00", "Room 2")}, 0, 0},
		{"break ignored", []sessionRow{brk, sess("b", "2026-06-03", "10:30", "11:00", "Room 2")}, 0, 0},
		{"speaker in two rooms", []sessionRow{sess("a", "2026-06-03", "14:00", "15:00", "Room 1", "p1"), sess("b", "2026-06-03", "14:30", "15:30", "Room 2", "p1")}, 0, 1},
		{"speaker back to back", []sessionRow{sess("a", "2026-06-03", "14:00", "15:00", "Room 1", "p1"), sess("b", "2026-06-03", "15:00", "16:00", "Room 2", "p1")}, 0, 0},
		{"unscheduled ignored", []sessionRow{sess("a", "", "", "", "Room 2"), sess("b", "2026-06-03", "10:00", "11:00", "Room 2")}, 0, 0},
		{"room case", []sessionRow{sess("a", "2026-06-03", "10:00", "11:00", "Room 2"), sess("b", "2026-06-03", "10:30", "11:30", "room 2")}, 1, 0},
		{"no room is no clash", []sessionRow{sess("a", "2026-06-03", "10:00", "11:00", ""), sess("b", "2026-06-03", "10:30", "11:30", "")}, 0, 0},
		{"three in one room", []sessionRow{sess("a", "2026-06-03", "10:00", "11:00", "R"), sess("b", "2026-06-03", "10:15", "11:00", "R"), sess("c", "2026-06-03", "10:30", "11:00", "R")}, 3, 0},
	}
	for _, c := range cases {
		got := findClashes(c.rows, settings{}, nil)
		if r, p := kinds(got); r != c.room || p != c.person {
			t.Errorf("%s: room %d speaker %d, want %d and %d: %+v", c.name, r, p, c.room, c.person, got)
		}
	}
}

func TestRoomClashDetails(t *testing.T) {
	got := findClashes([]sessionRow{sess("a", "2026-06-04", "10:30", "11:15", "Room 2"), sess("b", "2026-06-04", "11:00", "11:30", "Room 2")}, settings{Rooms: []string{"Room 2"}}, nil)
	if len(got) != 1 || got[0].Minutes != 15 || got[0].At != "11:00" || got[0].Day != "2026-06-04" {
		t.Fatalf("got %+v", got)
	}
	if want := "Room 2, Thu 11:00: two sessions overlap by 15 minutes."; got[0].Text != want {
		t.Errorf("text = %q, want %q", got[0].Text, want)
	}
}

func TestSpeakerClashTexts(t *testing.T) {
	names := map[string]string{"p1": "Priya Sood"}
	got := findClashes([]sessionRow{sess("a", "2026-06-05", "14:00", "15:00", "Room 1", "p1"), sess("b", "2026-06-05", "14:00", "14:45", "Room 2", "p1")}, settings{}, names)
	if len(got) != 1 || got[0].Text != "Priya Sood speaks in two rooms at Fri 14:00." || got[0].Speaker != "Priya Sood" {
		t.Errorf("got %+v", got)
	}
	got = findClashes([]sessionRow{sess("a", "2026-06-05", "14:00", "15:00", "Room 1", "p1"), sess("b", "2026-06-05", "14:00", "14:45", "room 1", "p1")}, settings{}, names)
	_, p := kinds(got)
	if p != 1 {
		t.Fatalf("got %+v", got)
	}
	for _, c := range got {
		if c.Kind == "speaker" && c.Text != "Priya Sood is in two sessions at Fri 14:00." {
			t.Errorf("text = %q", c.Text)
		}
	}
	got = findClashes([]sessionRow{sess("a", "2026-06-05", "14:00", "15:00", "R1", "x"), sess("b", "2026-06-05", "14:00", "14:45", "R2", "x")}, settings{}, nil)
	if len(got) != 1 || got[0].Text != "A speaker speaks in two rooms at Fri 14:00." {
		t.Errorf("got %+v", got)
	}
}

func TestMockupDataHasTwoClashes(t *testing.T) {
	rows := []sessionRow{
		sess("keynote", "2026-06-03", "09:30", "10:30", "Main hall"),
		sess("anchor", "2026-06-03", "10:30", "11:15", "Main hall"),
		sess("tokens", "2026-06-03", "10:30", "11:00", "Room 2", "p2"),
		sess("ghost", "2026-06-03", "10:30", "10:45", "Room 2", "p3"),
		sess("readers", "2026-06-03", "10:30", "11:15", "Studio", "p4"),
		sess("lightning", "2026-06-03", "11:15", "12:00", "Main hall"),
		sess("ds", "2026-06-03", "11:15", "12:00", "Room 2", "p5"),
		sess("talk1", "2026-06-04", "14:00", "15:00", "Main hall", "p1"),
		sess("talk2", "2026-06-04", "14:00", "14:45", "Room 2", "p1"),
	}
	got := findClashes(rows, settings{Rooms: []string{"Main hall", "Room 2", "Studio"}}, map[string]string{"p1": "Priya Sood"})
	if len(got) != 2 {
		t.Fatalf("got %d clashes: %+v", len(got), got)
	}
	if got[0].Text != "Room 2, Wed 10:30: two sessions overlap by 15 minutes." || got[1].Text != "Priya Sood speaks in two rooms at Thu 14:00." {
		t.Errorf("texts = %q, %q", got[0].Text, got[1].Text)
	}
}

func TestClashCap(t *testing.T) {
	var rows []sessionRow
	for i := 0; i < 30; i++ { // 30 sessions in one room at once: 435 pairs
		rows = append(rows, sess(fmt.Sprintf("s%02d", i), "2026-06-03", "10:00", "11:00", "R"))
	}
	if got := findClashes(rows, settings{}, nil); len(got) != maxClashes {
		t.Errorf("clashes = %d, want %d", len(got), maxClashes)
	}
}

func TestDayLabel(t *testing.T) {
	if got := dayLabel("2026-06-04"); got != "Thu 4 Jun" {
		t.Errorf("dayLabel = %q", got)
	}
	if got := dayLabel("nonsense"); got != "nonsense" {
		t.Errorf("dayLabel = %q", got)
	}
}

func TestFindClashesIgnoresTranslations(t *testing.T) {
	en := sess("a-en", "2026-06-03", "10:00", "11:00", "Room 1", "p1")
	de := sess("a-de", "2026-06-03", "10:00", "11:00", "Room 1", "p1")
	en.Locale, de.Locale = "en", "de"
	if got := findClashes([]sessionRow{en, de}, settings{}, nil); len(got) != 0 {
		t.Errorf("translations of one session clash: %+v", got)
	}
	other := sess("b-en", "2026-06-03", "10:30", "11:30", "Room 1")
	other.Locale = "en"
	if got := findClashes([]sessionRow{en, de, other}, settings{}, nil); len(got) != 1 {
		t.Errorf("want the one real clash, got %+v", got)
	}
}

func TestOneLocale(t *testing.T) {
	a, b, c, plain := sess("a", "", "", "", ""), sess("b", "", "", "", ""), sess("c", "", "", "", ""), sess("n", "", "", "", "")
	a.Locale, b.Locale, c.Locale = "de", "en", "en"
	got := oneLocale([]sessionRow{a, b, c, plain})
	if len(got) != 3 || got[0].EntryID != "b" || got[2].EntryID != "n" {
		t.Errorf("oneLocale = %+v", got)
	}
}
