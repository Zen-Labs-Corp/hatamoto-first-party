package main

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func loadZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func sampleICS(status string) icsBooking {
	start := time.Date(2026, 12, 8, 6, 0, 0, 0, time.UTC) // 07:00 in Berlin
	return icsBooking{ID: 42, Status: status, Class: "Sample Class", Room: "Room A", Instructor: "Instructor One", Studio: "Sample Studio", Start: start, End: start.Add(50 * time.Minute)}
}

var icsStamp = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

func TestICSLinesCRLFAndFolded(t *testing.T) {
	b := sampleICS("booked")
	b.Class = strings.Repeat("Yoga für Anfänger ", 12) + "日本語のクラス名" // long, multi-byte
	got := writeClassICS(b, loadZone(t, "Europe/Berlin"), icsStamp)
	if !strings.HasSuffix(got, "END:VCALENDAR\r\n") {
		t.Error("no trailing CRLF")
	}
	if strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\n") || strings.Contains(strings.ReplaceAll(got, "\r\n", ""), "\r") {
		t.Error("a bare CR or LF")
	}
	for _, l := range strings.Split(strings.TrimSuffix(got, "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Errorf("line of %d octets: %q", len(l), l)
		}
		if !utf8.ValidString(l) {
			t.Errorf("a rune was split: %q", l)
		}
	}
	// Unfolding gives the whole summary back.
	unfolded := strings.ReplaceAll(got, "\r\n ", "")
	if !strings.Contains(unfolded, "SUMMARY:"+strings.Replace(b.Class, ",", `\,`, -1)) {
		t.Error("the folded summary does not unfold to the class name")
	}
}

func TestICSBerlin(t *testing.T) {
	got := writeClassICS(sampleICS("booked"), loadZone(t, "Europe/Berlin"), icsStamp)
	for _, want := range []string{
		"DTSTART;TZID=Europe/Berlin:20261208T070000\r\n", "DTEND;TZID=Europe/Berlin:20261208T075000\r\n",
		"BEGIN:VTIMEZONE\r\nTZID:Europe/Berlin\r\n",
		"BEGIN:DAYLIGHT\r\nDTSTART:20260329T020000\r\nTZOFFSETFROM:+0100\r\nTZOFFSETTO:+0200\r\nTZNAME:CEST\r\nEND:DAYLIGHT\r\n",
		"BEGIN:STANDARD\r\nDTSTART:20261025T030000\r\nTZOFFSETFROM:+0200\r\nTZOFFSETTO:+0100\r\nTZNAME:CET\r\nEND:STANDARD\r\n",
		"UID:cb-42@class-booking\r\n", "DTSTAMP:20261201T100000Z\r\n", "SUMMARY:Sample Class\r\n", `LOCATION:Sample Studio\, Room A` + "\r\n",
		"DESCRIPTION:With Instructor One\r\n", "STATUS:CONFIRMED\r\n", "SEQUENCE:0\r\n", "METHOD:PUBLISH\r\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if strings.Count(got, "BEGIN:VTIMEZONE") != 1 || strings.Index(got, "END:VTIMEZONE") > strings.Index(got, "BEGIN:VEVENT") {
		t.Error("the VTIMEZONE must come once, before the event")
	}
	if strings.Contains(got, "RRULE") {
		t.Error("an RRULE")
	}
}

func TestICSNewYork(t *testing.T) {
	b := sampleICS("booked")
	b.Start = time.Date(2026, 7, 8, 14, 0, 0, 0, time.UTC) // 10:00 EDT
	b.End = b.Start.Add(time.Hour)
	got := writeClassICS(b, loadZone(t, "America/New_York"), icsStamp)
	for _, want := range []string{"DTSTART;TZID=America/New_York:20260708T100000", "TZOFFSETTO:-0500", "TZOFFSETTO:-0400", "BEGIN:DAYLIGHT", "BEGIN:STANDARD",
		"DTSTART:20260308T020000\r\nTZOFFSETFROM:-0500\r\nTZOFFSETTO:-0400"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestICSUTC(t *testing.T) {
	got := writeClassICS(sampleICS("booked"), time.UTC, icsStamp)
	if !strings.Contains(got, "DTSTART:20261208T060000Z\r\n") || !strings.Contains(got, "DTEND:20261208T065000Z\r\n") {
		t.Errorf("times:\n%s", got)
	}
	if strings.Contains(got, "VTIMEZONE") || strings.Contains(got, "TZID") {
		t.Error("a UTC file must have no VTIMEZONE")
	}
}

func TestICSNoTransitionZone(t *testing.T) {
	b := sampleICS("booked")
	got := writeClassICS(b, loadZone(t, "Asia/Tokyo"), icsStamp)
	if strings.Count(got, "BEGIN:STANDARD") != 1 || strings.Contains(got, "BEGIN:DAYLIGHT") {
		t.Errorf("want exactly one STANDARD:\n%s", got)
	}
	if !strings.Contains(got, "DTSTART:19700101T000000\r\nTZOFFSETFROM:+0900\r\nTZOFFSETTO:+0900") || !strings.Contains(got, "DTSTART;TZID=Asia/Tokyo:20261208T150000") {
		t.Errorf("file:\n%s", got)
	}
}

func TestICSEscaping(t *testing.T) {
	b := sampleICS("booked")
	b.Class = "Flow; Stretch, and\nBreathe\\"
	b.Room = "Room A; East"
	got := writeClassICS(b, time.UTC, icsStamp)
	if !strings.Contains(got, `SUMMARY:Flow\; Stretch\, and Breathe\\`+"\r\n") {
		t.Errorf("summary not escaped:\n%s", got)
	}
	if !strings.Contains(got, `LOCATION:Sample Studio\, Room A\; East`) {
		t.Errorf("location not escaped:\n%s", got)
	}
	for _, l := range strings.Split(got, "\r\n") {
		if strings.ContainsAny(l, "\n\r") {
			t.Errorf("raw line break in %q", l)
		}
	}
}

func TestICSCancelled(t *testing.T) {
	booked := writeClassICS(sampleICS("booked"), time.UTC, icsStamp)
	for _, status := range []string{"cancelled", "late_cancelled", "cancelled_by_studio"} {
		got := writeClassICS(sampleICS(status), time.UTC, icsStamp)
		if !strings.Contains(got, "STATUS:CANCELLED\r\n") || !strings.Contains(got, "SEQUENCE:1\r\n") || !strings.Contains(got, "UID:cb-42@class-booking\r\n") {
			t.Errorf("%s:\n%s", status, got)
		}
	}
	if strings.Contains(booked, "CANCELLED") {
		t.Error("a booked class is not cancelled")
	}
	for _, status := range []string{"attended", "no_show"} {
		if got := writeClassICS(sampleICS(status), time.UTC, icsStamp); !strings.Contains(got, "STATUS:CONFIRMED") {
			t.Errorf("%s is not cancelled", status)
		}
	}
}

func TestICSHoldsNoAccountLink(t *testing.T) {
	got := writeClassICS(sampleICS("booked"), time.UTC, icsStamp)
	for _, bad := range []string{"http", "/account", "URL"} {
		if strings.Contains(got, bad) {
			t.Errorf("the file contains %q", bad)
		}
	}
}
