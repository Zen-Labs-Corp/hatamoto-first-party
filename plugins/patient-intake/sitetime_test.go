package main

import (
	"errors"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func stubSiteInfo(t *testing.T, info sdk.SiteInfo, err error) {
	t.Helper()
	orig := siteInfo
	t.Cleanup(func() { siteInfo = orig })
	siteInfo = func() (sdk.SiteInfo, error) { return info, err }
}

func TestSiteLocationFailsOpen(t *testing.T) {
	stubSiteInfo(t, sdk.SiteInfo{TimeZone: "Europe/London", Title: " Site "}, nil)
	if got := siteLocation().String(); got != "Europe/London" {
		t.Fatalf("location = %s", got)
	}
	if siteTitle() != "Site" {
		t.Fatalf("title = %q", siteTitle())
	}
	stubSiteInfo(t, sdk.SiteInfo{TimeZone: "Nowhere/Land"}, nil)
	if siteLocation() != time.UTC {
		t.Fatal("bad zone must fall back to UTC")
	}
	stubSiteInfo(t, sdk.SiteInfo{}, &sdk.HostError{Code: "phase_denied"})
	if siteLocation() != time.UTC || siteTitle() != "" {
		t.Fatal("host error must fall back")
	}
	stubSiteInfo(t, sdk.SiteInfo{}, errors.New("boom"))
	if siteLocation() != time.UTC {
		t.Fatal("error must fall back")
	}
}

func TestWhenText(t *testing.T) {
	loc, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2025, 7, 15, 9, 0, 0, 0, time.UTC) // BST: 10:00
	if got := whenText(at, loc); got != "Tue 15 Jul 10:00" {
		t.Fatalf("whenText = %q", got)
	}
}

func TestShortName(t *testing.T) {
	for in, want := range map[string]string{
		"Jane Smith": "J. Smith", "jane q. smith": "J. smith", "  Madonna ": "Madonna",
		"": "", "Åsa Berg": "Å. Berg",
	} {
		if got := shortName(in); got != want {
			t.Errorf("shortName(%q) = %q, want %q", in, got, want)
		}
	}
}
