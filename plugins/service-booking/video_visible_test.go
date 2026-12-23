package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

const videoLinkMarker = "https://meet.example/secret-room"

func TestOwnerNoticeNamesVideoOnly(t *testing.T) {
	env := mailEnv{set: defaultSettings()}
	b := sampleBooking()
	b.Mode = modeVideo
	doc, ok := ownerDoc("new", b, env)
	if !ok {
		t.Fatal("no owner notice")
	}
	found := false
	for _, r := range doc.Rows {
		if r[0] == "Mode" && r[1] == "Video" {
			found = true
		}
		if strings.Contains(r[1], videoLinkMarker) {
			t.Errorf("row %v carries the link", r)
		}
	}
	if !found {
		t.Errorf("rows %v have no Mode: Video", doc.Rows)
	}
	for _, mode := range []string{"", modeInPerson} {
		b.Mode = mode
		doc, _ = ownerDoc("new", b, env)
		for _, r := range doc.Rows {
			if r[0] == "Mode" {
				t.Errorf("mode %q adds a row %v", mode, r)
			}
		}
	}
	b.Mode = modeVideo // the client's mail has no such row
	if rows := visitRows(b, env, false); len(rows) > 0 {
		for _, r := range rows {
			if r[0] == "Mode" {
				t.Errorf("client rows carry the mode: %v", r)
			}
		}
	}
}

func TestICSVideoHasNoBusinessAddress(t *testing.T) {
	b, set := icsSample()
	b.Mode = modeVideo
	got := unfoldICS(writeICS(b, set, "h", time.Now()))
	// The main event has no LOCATION; the test visit (in person) keeps it.
	main := strings.SplitN(got, "END:VEVENT", 2)[0]
	if strings.Contains(main, "LOCATION") || strings.Contains(main, "High Street") {
		t.Errorf("video event has a location:\n%s", main)
	}
	if strings.Contains(got, "meet.example") {
		t.Error("the file carries a link")
	}
	b.Mode = modeInPerson
	if got := writeICS(b, set, "h", time.Now()); !strings.Contains(got, "LOCATION:1 High Street") {
		t.Error("in-person event lost its location")
	}
}

func TestVideoPeopleListOnlyLinked(t *testing.T) {
	people := []availPerson{{ID: 1, Name: "Priya", Video: true}, {ID: 2, Name: "Omar"}}
	old := offersVideo
	offersVideo = func(string) bool { return true }
	t.Cleanup(func() { offersVideo = old })
	names := func(mode string) string {
		var n []string
		for _, p := range peopleLinks(people, 0, []string{"cut"}, "2027-01-15", "", mode) {
			n = append(n, p["name"].(string))
		}
		return strings.Join(n, ",")
	}
	if got := names(modeVideo); got != "Anyone,Priya" {
		t.Errorf("video people = %s", got)
	}
	if got := names(modeInPerson); got != "Anyone,Priya,Omar" {
		t.Errorf("in-person people = %s", got)
	}
}

func TestVideoLinkErrorNamesRealCap(t *testing.T) {
	long := "https://meet.example/" + strings.Repeat("a", 600)
	if httpsURL(long) {
		t.Fatal("a long link is accepted")
	}
	src, err := readSource("staff_admin.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(src, "64 KB") || !strings.Contains(src, "up to 500 characters") {
		t.Error("the video link message does not match the 500 cap")
	}
}

func readSource(name string) (string, error) {
	b, err := os.ReadFile(name)
	return string(b), err
}
