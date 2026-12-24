package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const (
	bitKey     = "FIXTURE-KEY-123"
	bitProfile = "Pale Harbour Club"
	bitURL     = "https://rest.bandsintown.com/artists/Pale%20Harbour%20Club/events?app_id=" + bitKey + "&date=upcoming"
)

// bitNow is the moment the fixture is read at: after the first on-sale times,
// before the Berlin one.
var bitNow = time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/bandsintown/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func bitHost(t *testing.T, pages map[string]fakePage) *runHost {
	t.Helper()
	h := &runHost{pages: pages}
	h.install(t)
	return h
}

func TestBandsintownReadsTheFixture(t *testing.T) {
	h := bitHost(t, map[string]fakePage{bitURL: {status: 200, body: fixture(t, "upcoming.json")}})
	events, why := fetchBandsintownWithin(bitProfile, bitKey, time.UTC, bitNow, importFetchMs)
	if why != "" || len(events) != 5 {
		t.Fatalf("%d events, reason %q", len(events), why)
	}
	if len(h.fetched) != 1 || h.fetched[0] != bitURL {
		t.Fatalf("fetched %v", h.fetched)
	}
	leeds := events[0]
	want := importEvent{
		UID: "bandsintown:1030000001", Title: "Leeds", Start: time.Date(2027, 2, 6, 19, 0, 0, 0, time.UTC),
		Venue: "Chapel Hall", City: "Leeds", Address: "1 Mill Street, LS6 1AA, West Yorkshire, United Kingdom",
		Lineup: []string{"Pale Harbour Club", "Tin Moth"}, Availability: "on_sale", OnSale: time.Date(2027, 1, 5, 10, 0, 0, 0, time.UTC),
		TicketURL: "https://www.bandsintown.com/t/1030000001?came_from=267&utm_medium=api",
	}
	if !reflect.DeepEqual(leeds, want) {
		t.Errorf("leeds = %+v\nwant %+v", leeds, want)
	}
	if events[1].Availability != "sold_out" || events[1].Venue != "Riverside Rooms" {
		t.Errorf("glasgow = %+v", events[1])
	}
	if events[2].Title != "Mill Street show" || events[2].Availability != "on_sale" || !events[2].OnSale.IsZero() {
		t.Errorf("manchester = %+v", events[2])
	}
	if events[3].Availability != "not_yet" || events[3].OnSale.Format("2006-01-02T15:04") != "2027-02-20T10:00" {
		t.Errorf("berlin = %+v", events[3])
	}
	if events[4].City != "Hamburg" || len(events[4].Lineup) != 1 {
		t.Errorf("hamburg = %+v", events[4])
	}
}

func TestBandsintownReadsTimesInTheSiteZone(t *testing.T) {
	bitHost(t, map[string]fakePage{bitURL: {status: 200, body: fixture(t, "upcoming.json")}})
	berlin, _ := time.LoadLocation("Europe/Berlin")
	events, _ := fetchBandsintownWithin(bitProfile, bitKey, berlin, bitNow, importFetchMs)
	if got := events[0].Start.UTC().Format("2006-01-02T15:04"); got != "2027-02-06T18:00" {
		t.Errorf("start = %s", got)
	}
}

func TestBandsintownEscapesTheProfileName(t *testing.T) {
	for name, want := range map[string]string{
		"Pale Harbour Club": "Pale%20Harbour%20Club",
		"AC/DC":             "AC%252FDC",
		"What?":             "What%253F",
		"Star*":             "Star%252A",
		`Say "hi"`:          "Say%20%27Chi%27C",
	} {
		if got := bandsintownPath(name); got != want {
			t.Errorf("bandsintownPath(%q) = %q, want %q", name, got, want)
		}
	}
	addr := bandsintownAPI + "AC%252FDC/events?app_id=" + bitKey + "&date=upcoming"
	h := bitHost(t, map[string]fakePage{addr: {status: 200, body: "[]"}})
	if _, why := fetchBandsintownWithin("AC/DC", bitKey, time.UTC, bitNow, importFetchMs); why != "" || len(h.fetched) != 1 {
		t.Errorf("reason %q, fetched %v", why, h.fetched)
	}
}

func TestBandsintownStripsTheKeyFromLinks(t *testing.T) {
	for _, file := range []string{"upcoming.json", "upcoming-later.json"} {
		bitHost(t, map[string]fakePage{bitURL: {status: 200, body: fixture(t, file)}})
		events, _ := fetchBandsintownWithin(bitProfile, bitKey, time.UTC, bitNow, importFetchMs)
		for _, ev := range events {
			if ev.TicketURL == "" || strings.Contains(ev.TicketURL, bitKey) || strings.Contains(ev.TicketURL, "app_id") {
				t.Errorf("%s: ticket link %q", file, ev.TicketURL)
			}
		}
	}
	for in, want := range map[string]string{
		"https://x.example/t/1?app_id=" + bitKey + "&a=b": "https://x.example/t/1?a=b",
		"https://x.example/t/1?app_id=" + bitKey:          "https://x.example/t/1",
		"https://x.example/" + bitKey + "?app_id=other":   "",
		"https://x.example/t/1?next=" + bitKey:            "",
		"":                                                "",
	} {
		if got := stripKey(in, bitKey); got != want {
			t.Errorf("stripKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBandsintownReasonsNeverHoldTheKey(t *testing.T) {
	for name, tc := range map[string]struct {
		page fakePage
		want string
	}{
		"refused":   {fakePage{status: 401, body: bitKey}, "the Bandsintown key was refused"},
		"forbidden": {fakePage{status: 403, body: bitKey}, "the Bandsintown key was refused"},
		"missing":   {fakePage{status: 404, body: bitKey}, "the profile name was not found"},
		"server":    {fakePage{status: 500, body: bitKey}, "the answer was status 500"},
		"message":   {fakePage{status: 200, body: `{"errorMessage":"[NotFound] The artist was not found ` + bitKey + `"}`}, "the profile name was not found"},
		"junk":      {fakePage{status: 200, body: `<html>` + bitKey + `</html>`}, "the answer was not Bandsintown data"},
		"large":     {fakePage{status: 200, body: bitKey, truncated: true}, "the answer was too large"},
		"host":      {fakePage{err: &sdk.HostError{Code: sdk.ErrBlocked, Message: bitURL}}, "the address could not be fetched"},
	} {
		t.Run(name, func(t *testing.T) {
			bitHost(t, map[string]fakePage{bitURL: tc.page})
			events, why := fetchBandsintownWithin(bitProfile, bitKey, time.UTC, bitNow, importFetchMs)
			if why != tc.want || len(events) != 0 || strings.Contains(why, bitKey) {
				t.Errorf("reason %q, %d events, want %q", why, len(events), tc.want)
			}
		})
	}
}

func TestBandsintownNeedsAKeyAndAName(t *testing.T) {
	h := bitHost(t, nil)
	if _, why := fetchBandsintownWithin(bitProfile, "", time.UTC, bitNow, importFetchMs); why != "no Bandsintown key is set" {
		t.Errorf("reason %q", why)
	}
	if _, why := fetchBandsintownWithin("", bitKey, time.UTC, bitNow, importFetchMs); why != "the source has no profile name" {
		t.Errorf("reason %q", why)
	}
	if len(h.fetched) != 0 {
		t.Errorf("fetched %v", h.fetched)
	}
}

func TestBandsintownSkipsEventsItCannotUse(t *testing.T) {
	body := `[{"id":"","datetime":"2027-02-06T19:00:00","title":"No id"},{"id":"2","datetime":"soon","title":"No start"},
	{"id":"3","datetime":"2027-02-06T19:00:00"},{"id":"4","datetime":"2027-02-06T19:00:00","lineup":["Only Act"],"offers":[{"type":"Other","url":"https://x.example/o","status":"available"}]}]`
	bitHost(t, map[string]fakePage{bitURL: {status: 200, body: body}})
	events, why := fetchBandsintownWithin(bitProfile, bitKey, time.UTC, bitNow, importFetchMs)
	if why != "" || len(events) != 1 || events[0].Title != "Only Act" || events[0].TicketURL != "" || events[0].Availability != "" {
		t.Errorf("events = %+v, reason %q", events, why)
	}
}
