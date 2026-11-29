package main

import (
	"strings"
	"testing"
)

func doneHost(t *testing.T, settingsJSON string, doc string) *checkinHost {
	t.Helper()
	h := newCheckinHost(t)
	h.db = bookingDB(doc)
	h.settings = settingsJSON
	atDay(t, 2027, 6, 10)
	return h
}

func doneDoc() string {
	return strings.Replace(bookingDoc("confirmed"), `"c":null`, `"c":{"status":"done"}`, 1)
}

func TestCheckinDonePageShowsQRAndNotes(t *testing.T) {
	h := doneHost(t, `{"hotel_name":"Casa Albero","address":"Calle Rosario 14, Cadiz","phone":"+34 956 000 000","checkin_from":"15:00",
		"arrival_notes":"Garage: Calle Sopranis, 3 min\n<b>Late</b> arrival: call us"}`, doneDoc())
	for _, path := range []string{pathCheckInDone, pathCheckIn} {
		b := checkinGet(t, h, path, nil)
		if b.Type != "stay_checkin_done" {
			t.Fatalf("%s: block %s", path, b.Type)
		}
		html := renderSection(t, b.Type, b.Content)
		tok := tokenOfKind(kindCheckin)
		for _, want := range []string{`<img src="/p/stay-booking/qr/` + tok + `"`, "You&#39;re checked in", "See you on Saturday 12 June.",
			"Rooms from 15:00.", "Garage: Calle Sopranis, 3 min", "&lt;b&gt;Late&lt;/b&gt; arrival", "Calle Rosario 14, Cadiz", "openstreetmap.org/search?query=Calle", "34956000000"} {
			if !strings.Contains(html, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
		if strings.Contains(html, "<b>") || strings.Contains(html, "data:") {
			t.Errorf("%s: unescaped note or a data: URL", path)
		}
	}
}

func TestCheckinDonePageWithoutNotes(t *testing.T) {
	h := doneHost(t, `{}`, doneDoc())
	b := checkinGet(t, h, pathCheckInDone, nil)
	html := renderSection(t, b.Type, b.Content)
	if !strings.Contains(html, "<img") || strings.Contains(html, "openstreetmap") {
		t.Errorf("html %s", html)
	}
}

func TestCheckinDonePageNotDoneYet(t *testing.T) {
	h := doneHost(t, `{}`, bookingDoc("confirmed"))
	b := checkinGet(t, h, pathCheckInDone, nil)
	if b.Type != "stay_notice" || !strings.Contains(b.Content["title"].(string), "not checked in") {
		t.Fatalf("block %+v", b)
	}
	if back := b.Content["back"].(string); !strings.HasPrefix(back, "/check-in?t=") {
		t.Errorf("back %q", back)
	}
	html := renderSection(t, b.Type, b.Content)
	if strings.Contains(html, "CA-4K7Q") || strings.Contains(html, "Marta") {
		t.Error("the not-yet page shows the booking")
	}
}
