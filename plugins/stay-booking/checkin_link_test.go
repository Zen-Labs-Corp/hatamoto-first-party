package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// linkHost answers the settings, the signing key and the /book entity.
func linkHost(t *testing.T, settings string) *checkinHost {
	h := newCheckinHost(t)
	h.settings = settings
	h.db = bookingDB("null")
	return h
}

func TestCheckinLinkerPath(t *testing.T) {
	atDay(t, 2027, 6, 10)
	for _, c := range []struct {
		name, settings, status, checkOut string
		want                             bool
	}{
		{"ok", `{"checkin_preset":"basic"}`, "confirmed", "2027-06-15", true},
		{"arrived", `{"checkin_preset":"basic"}`, "arrived", "2027-06-15", true},
		{"last day", `{"checkin_preset":"basic"}`, "confirmed", "2027-06-10", true},
		{"preset off", `{"checkin_preset":"off"}`, "confirmed", "2027-06-15", false},
		{"no preset", `{}`, "confirmed", "2027-06-15", false},
		{"held", `{"checkin_preset":"basic"}`, "held", "2027-06-15", false},
		{"cancelled", `{"checkin_preset":"basic"}`, "cancelled", "2027-06-15", false},
		{"departed", `{"checkin_preset":"basic"}`, "departed", "2027-06-15", false},
		{"no show", `{"checkin_preset":"basic"}`, "no_show", "2027-06-15", false},
		{"past check-out", `{"checkin_preset":"basic"}`, "confirmed", "2027-06-09", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			linkHost(t, c.settings)
			got := newCheckinLinker("2027-06-10").path(testSecret, c.status, c.checkOut)
			if c.want != (got != "") {
				t.Fatalf("path = %q, want link %v", got, c.want)
			}
			if c.want && got != checkinURL("", tokenOfKind(kindCheckin)) {
				t.Errorf("path = %q", got)
			}
		})
	}
	linkHost(t, `{"checkin_preset":"basic"}`)
	if newCheckinLinker("2027-06-10").path("", "confirmed", "2027-06-15") != "" {
		t.Error("a link without a booking secret")
	}
}

func TestCheckinLinkerFailOpen(t *testing.T) {
	h := linkHost(t, `{"checkin_preset":"basic"}`)
	h.db = func(c call) (string, error) { return "", errors.New("db down") }
	if got := newCheckinLinker("2027-06-10").path(testSecret, "confirmed", "2027-06-15"); got != "" {
		t.Errorf("key error: link %q", got)
	}
	// A settings failure: no link either.
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnSettingsGet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return orig(fn, args, out)
	}
	if got := newCheckinLinker("2027-06-10").path(testSecret, "confirmed", "2027-06-15"); got != "" {
		t.Errorf("settings: link %q", got)
	}
}

func TestCheckinLinkerURLOrigin(t *testing.T) {
	h := linkHost(t, `{"checkin_preset":"basic"}`)
	h.origin = "https://fallback.example"
	atDay(t, 2027, 6, 10)
	l := newCheckinLinker("2027-06-10")
	tok := tokenOfKind(kindCheckin)
	if got := l.url(testSecret, "confirmed", "2027-06-15", "https://casa-albero.example/x"); got != "https://casa-albero.example/check-in?t="+tok {
		t.Errorf("booking origin: %q", got)
	}
	before := len(h.callsOf(sdk.FnEntitiesGet))
	for i := 0; i < 3; i++ {
		if got := l.url(testSecret, "confirmed", "2027-06-15", ""); got != "https://fallback.example/check-in?t="+tok {
			t.Errorf("fallback: %q", got)
		}
	}
	if n := len(h.callsOf(sdk.FnEntitiesGet)) - before; n != 1 {
		t.Errorf("site origin read %d times, want once", n)
	}
	h.origin = ""
	l2 := newCheckinLinker("2027-06-10")
	if got := l2.url(testSecret, "confirmed", "2027-06-15", ""); got != "" {
		t.Errorf("unknown origin: %q", got)
	}
}

func TestCheckinURLMatchesEmail(t *testing.T) {
	h := newCheckinHost(t)
	h.settings = `{"hotel_name":"Casa Albero","checkin_preset":"basic"}`
	atDay(t, 2027, 6, 10)
	newShop(h, inviteBooking(7, "confirmed", "2027-06-12"))
	m, ok, err := compose(mailCheckinInvite, 7, "")
	if !ok || err != nil {
		t.Fatalf("compose: %v %v", ok, err)
	}
	link := checkinURL("", tokenOfKind(kindCheckin))
	if !strings.Contains(m.Text, "https://casa-albero.example"+link) {
		t.Errorf("the email lacks %q:\n%s", link, m.Text)
	}
	if got := newCheckinLinker("2027-06-10").path(testSecret, "confirmed", "2027-06-15"); got != link {
		t.Errorf("page link %q, email link %q", got, link)
	}
}

// tokenOfKindFor is the link token of a kind for a booking secret.
func tokenOfKindFor(kind, secret string) string { return signCode(testKeyBytes(), kind, secret) }
