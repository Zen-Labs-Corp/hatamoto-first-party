package main

import (
	"net/url"
	"strings"
	"testing"
)

func confirmHost(t *testing.T, outcome, status string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"venue_name":"Osteria Marea","contact_email":"owner@example.com","reminder_hours_before":24}`
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH h AS (SELECT id FROM tb_holds"):
			return `{"outcome":"` + outcome + `"}`, nil
		case strings.HasPrefix(c.sql, "SELECT to_jsonb(count(*)) FROM tb_bookings WHERE email"):
			return `0`, nil
		case strings.HasPrefix(c.sql, "SELECT to_jsonb((SELECT status"):
			return `"` + status + `"`, nil
		}
		t.Errorf("unexpected statement %.60q", c.sql)
		return "null", nil
	}
	return h
}

func confirmCall(t *testing.T, h *fakeHost) call {
	t.Helper()
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "WITH h AS (SELECT id FROM tb_holds") {
			return c
		}
	}
	t.Fatal("no confirm statement ran")
	return call{}
}

var someGuest = guestIn{Name: "Ana Reis", Email: "ana@example.com", Phone: "+351 912 345 678", Occasion: "birthday"}

func TestDietSealedWithBookingContext(t *testing.T) {
	h := confirmHost(t, "confirmed", "")
	g := someGuest
	g.Notes = "no tree nuts"
	out, err := confirm(&bookingView{ID: 9}, strings.Repeat("a", 32), g)
	if err != nil || out != "confirmed" {
		t.Fatalf("confirm = %q, %v", out, err)
	}
	a := confirmCall(t, h).args
	if a[7] != "S(diet:9):no tree nuts" {
		t.Errorf("sealed note = %#v", a[7])
	}
	if a[9] != "S(tok:9):"+strings.Repeat("a", 32) {
		t.Errorf("sealed token = %#v", a[9])
	}
	for _, v := range a {
		if s, ok := v.(string); ok && strings.Contains(s, "tree nuts") && !strings.HasPrefix(s, "S(diet:9)") {
			t.Errorf("the note reaches the database in the clear: %q", s)
		}
	}
	if a[10] != "OM" || a[11] != 24 || a[12] != true {
		t.Errorf("prefix %v, reminder %v, owner mail %v", a[10], a[11], a[12])
	}
	assertGuardWords(t, confirmSQL)
}

func TestNoSealCallForEmptyNote(t *testing.T) {
	h := confirmHost(t, "confirmed", "")
	if _, err := confirm(&bookingView{ID: 9}, strings.Repeat("a", 32), someGuest); err != nil {
		t.Fatal(err)
	}
	for _, s := range h.seals {
		if strings.HasPrefix(s.Context, "diet:") {
			t.Errorf("sealed an empty note: %+v", s)
		}
	}
	if a := confirmCall(t, h).args; a[7] != nil {
		t.Errorf("note arg = %#v, want null", a[7])
	}
}

// TestSealOffStillConfirms: with sealing unavailable the booking confirms
// without the note and without a sealed link (D15).
func TestSealOffStillConfirms(t *testing.T) {
	h := confirmHost(t, "confirmed", "")
	h.sealOff = true
	g := someGuest
	g.Notes = "vegan"
	out, err := confirm(&bookingView{ID: 9}, strings.Repeat("a", 32), g)
	if err != nil || out != "confirmed_no_note" {
		t.Fatalf("confirm = %q, %v", out, err)
	}
	a := confirmCall(t, h).args
	if a[7] != nil || a[9] != nil {
		t.Errorf("sealed args = %#v %#v, want null", a[7], a[9])
	}
	// Without a note, sealing off is simply "confirmed".
	if out, _ := confirm(&bookingView{ID: 9}, strings.Repeat("a", 32), someGuest); out != "confirmed" {
		t.Errorf("no note, sealing off = %q", out)
	}
}

func TestConfirmOutcomes(t *testing.T) {
	for _, tc := range []struct{ sql, status, want string }{
		{"none", "confirmed", "duplicate"},
		{"none", "expired", "lapsed"},
		{"none", "held", "lapsed"},
		{"none", "cancelled", "lapsed"},
	} {
		confirmHost(t, tc.sql, tc.status)
		if out, err := confirm(&bookingView{ID: 9}, strings.Repeat("a", 32), someGuest); err != nil || out != tc.want {
			t.Errorf("%+v: %q, %v", tc, out, err)
		}
	}
}

func form(kv ...string) url.Values {
	v := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v
}

func TestGuestValidation(t *testing.T) {
	ok := form("name", " Ana Reis ", "email", "Ana@Example.COM", "phone", "+351 (912) 345-678", "occasion", "birthday", "notes", " no nuts ", "news", "1")
	g, bad := guestFrom(ok, "")
	if bad != "" || g.Name != "Ana Reis" || g.Email != "ana@example.com" || g.Notes != "no nuts" || !g.News || g.Occasion != "birthday" {
		t.Fatalf("valid form = %+v %q", g, bad)
	}
	for name, v := range map[string]url.Values{
		"no name":        form("email", "a@example.com"),
		"long name":      form("name", strings.Repeat("a", 101), "email", "a@example.com"),
		"control name":   form("name", "A\x07", "email", "a@example.com"),
		"no email":       form("name", "A"),
		"display name":   form("name", "A", "email", "Ana <a@example.com>"),
		"no domain dot":  form("name", "A", "email", "a@localhost"),
		"two addresses":  form("name", "A", "email", "a@example.com, b@example.com"),
		"phone letters":  form("name", "A", "email", "a@example.com", "phone", "call me"),
		"phone long":     form("name", "A", "email", "a@example.com", "phone", strings.Repeat("1", 31)),
		"occasion other": form("name", "A", "email", "a@example.com", "occasion", "party"),
		"notes long":     form("name", "A", "email", "a@example.com", "notes", strings.Repeat("é", 501)),
		"notes control":  form("name", "A", "email", "a@example.com", "notes", "a\x00b"),
	} {
		if _, bad := guestFrom(v, ""); bad == "" {
			t.Errorf("%s accepted", name)
		}
	}
	if g, bad := guestFrom(form("name", "A", "email", "a@example.com", "notes", strings.Repeat("é", 500)), ""); bad != "" || g.News {
		t.Errorf("500 runes: %q news=%v", bad, g.News)
	}
}

func TestConfirmTickRequired(t *testing.T) {
	v := form("name", "A", "email", "a@example.com")
	if _, bad := guestFrom(v, "I accept the tasting terms"); bad == "" {
		t.Error("a missing tick was accepted")
	}
	v.Set("confirm", "1")
	if _, bad := guestFrom(v, "I accept the tasting terms"); bad != "" {
		t.Errorf("ticked: %q", bad)
	}
	if _, bad := guestFrom(form("name", "A", "email", "a@example.com"), ""); bad != "" {
		t.Errorf("no tick needed: %q", bad)
	}
}

func TestRefPrefix(t *testing.T) {
	for in, want := range map[string]string{
		"Osteria Marea": "OM", "Marea": "M", "  the old mill house ": "TO", "": "TB", "123 456": "TB", "Élan Café": "C",
	} {
		if got := refPrefix(in); got != want {
			t.Errorf("refPrefix(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBookingByTokenShape(t *testing.T) {
	h := newFakeHost(t)
	for _, tok := range []string{"", "abc", strings.Repeat("A", 32), strings.Repeat("a", 31), strings.Repeat("a", 33)} {
		if b, ok := bookingByToken(tok, "manage"); ok || b != nil {
			t.Errorf("%q found a booking", tok)
		}
	}
	if _, ok := bookingByToken(strings.Repeat("a", 32), "other"); ok {
		t.Error("an unknown kind found a booking")
	}
	if len(h.calls) != 0 {
		t.Errorf("a malformed token reached the database: %v", h.calls)
	}
}
