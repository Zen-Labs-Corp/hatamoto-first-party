package main

import (
	"testing"
	"time"
)

// bookingStart is a link start for the form with a given ref and person.
func bookingStart(t *testing.T, formID int64, ref, name, email, birth string) linkStart {
	t.Helper()
	ek, err := emailKey(email)
	if err != nil {
		t.Fatal(err)
	}
	bk, err := birthKey(birth)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	return linkStart{Form: formID, Version: 1, Ref: ref, Name: name, Email: email, EmailKey: ek, BirthKey: bk,
		Staff: "Sam", At: storeNow.Add(72 * time.Hour), TokHash: tokenHash(tok), Now: storeNow}
}

// TestNormName checks the matching form of a name.
func TestNormName(t *testing.T) {
	if got := normName("  Alex \t  EXAMPLE "); got != "alex example" {
		t.Errorf("normName = %q", got)
	}
}

func TestPGOpenBookingTwice(t *testing.T) {
	e := openPG(t)
	formID := seedLiveForm(t, e, "first-visit", false)
	r1, st, err := openBookingResponse(bookingStart(t, formID, "K7M2QX", "Alex Example", "alex@example.com", "1990-05-17"))
	if err != nil || r1 == 0 || st != "started" {
		t.Fatalf("first open = %d %q %v", r1, st, err)
	}
	r2, _, err := openBookingResponse(bookingStart(t, formID, "K7M2QX", "Alex Example", "alex@example.com", "1990-05-17"))
	if err != nil || r2 != r1 {
		t.Fatalf("second open = %d, %v; want %d", r2, err, r1)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE booking_ref = 'K7M2QX' AND source = 'booking'`); n != 1 {
		t.Errorf("%d responses, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_links WHERE response = $1 AND kind = 'booking'`, r1); n != 2 {
		t.Errorf("%d links, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_people`); n != 1 {
		t.Errorf("%d people, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE staff_name = 'Sam' AND appointment_at = $1::timestamptz AND draft_until = $2::timestamptz`,
		storeNow.Add(72*time.Hour).Format(time.RFC3339), storeNow.Add(7*24*time.Hour).Format(time.RFC3339)); n != 1 {
		t.Error("response fields not set")
	}
	// A finished response gets a one-day link.
	seed(t, e, `UPDATE pti_responses SET status = 'done' WHERE id = $1`, r1)
	s := bookingStart(t, formID, "K7M2QX", "Alex Example", "alex@example.com", "1990-05-17")
	if _, st, err := openBookingResponse(s); err != nil || st != "done" {
		t.Fatalf("done open = %q %v", st, err)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_links WHERE token_hash = $1 AND expires_at = $2::timestamptz`, s.TokHash, storeNow.Add(24*time.Hour).Format(time.RFC3339)); n != 1 {
		t.Error("done link does not expire in one day")
	}
}

func TestPGOpenBookingPersonMatch(t *testing.T) {
	e := openPG(t)
	formID := seedLiveForm(t, e, "first-visit", false)
	open := func(ref, name, email, birth string) int64 {
		t.Helper()
		r, _, err := openBookingResponse(bookingStart(t, formID, ref, name, email, birth))
		if err != nil {
			t.Fatal(err)
		}
		return count(t, e, `SELECT person FROM pti_responses WHERE id = $1`, r)
	}
	a := open("AAA1", "Alex Example", "family@example.com", "1990-05-17")
	// Same email and same birth key: the same person, whatever the name.
	if b := open("AAA2", "Alexander E.", "FAMILY@example.com", "1990-05-17"); b != a {
		t.Errorf("same email and birth key: person %d, want %d", b, a)
	}
	// Same email, another birth key: a family member.
	c := open("AAA3", "Alex Example", "family@example.com", "2015-01-02")
	if c == a {
		t.Error("another birth key matched")
	}
	// Same email and name, no birth key: a booking link does not prove who
	// holds it, so a name never matches. Each is a new person.
	d := open("AAA4", " alex  EXAMPLE ", "family@example.com", "")
	e1 := open("AAA5", "Kim Other", "family@example.com", "")
	if d == a || d == c || e1 == a || e1 == c || d == e1 {
		t.Errorf("a name matched: %d %d", d, e1)
	}
	// Birth key on the link, none on the person: still no match.
	seed(t, e, `UPDATE pti_people SET birth_key = '' WHERE id = $1`, a)
	if f := open("AAA6", "Alex Example", "family@example.com", "1990-05-17"); f == a {
		t.Error("a person with no birth key matched")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_people`); n != 5 {
		t.Errorf("%d people, want 5", n)
	}
	// The plain birth date is never stored.
	if n := count(t, e, `SELECT count(*) FROM pti_people WHERE birth_key LIKE '%1990%'`); n != 0 {
		t.Error("plain birth date stored")
	}
}

func TestPGLiveForm(t *testing.T) {
	e := openPG(t)
	seedLiveForm(t, e, "first-visit", false)
	f, err := liveForm("first-visit")
	if err != nil || f == nil || f.Title != "Intake form" || f.ValidMonths != 12 || f.ShortForm {
		t.Fatalf("liveForm = %+v, %v", f, err)
	}
	seed(t, e, `UPDATE pti_forms SET status = 'archived' WHERE slug = 'first-visit'`)
	if f, err := liveForm("first-visit"); f != nil || err != nil {
		t.Errorf("archived form = %+v, %v", f, err)
	}
	if f, err := liveForm("nope"); f != nil || err != nil {
		t.Errorf("unknown form = %+v, %v", f, err)
	}
}
