package main

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// confirmGuest is the guest of the confirm tests.
var confirmGuest = guestIn{Name: "Ana Reis", Email: "ana@example.com", Phone: "+351 912 345 678", Occasion: "birthday", Notes: "no tree nuts"}

// confirmHeld looks a held booking up by its secret and confirms it.
func confirmHeld(t *testing.T, secret string) string {
	t.Helper()
	b, ok := bookingByToken(secret, "manage")
	if !ok {
		t.Errorf("held booking %q not found by its secret", secret)
		return "notfound"
	}
	out, err := confirm(b, secret, confirmGuest)
	if err != nil {
		t.Errorf("confirm: %v", err)
	}
	return out
}

func newGuestPG(t *testing.T, e *pgEnvT, tables int) (svc int64) {
	t.Helper()
	setNow(t, raceNow)
	seedVenue(t, e, tables)
	return serviceID(t, e, "Dinner")
}

func TestRaceConfirmSameBookingPG(t *testing.T) {
	e := openPG(t)
	id := newGuestPG(t, e, 1)
	res, err := hold(dinnerReq("19:00", 2, id))
	if err != nil || res.Status != "held" {
		t.Fatalf("hold = %+v, %v", res, err)
	}
	b, ok := bookingByToken(res.Secret, "manage")
	if !ok || b.Status != "held" {
		t.Fatalf("booking = %+v, %v", b, ok)
	}
	outcomes := make([]string, 20)
	gate := make(chan struct{})
	var wg sync.WaitGroup
	for i := range outcomes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			out, err := confirm(b, res.Secret, confirmGuest)
			if err != nil {
				t.Errorf("confirm %d: %v", i, err)
			}
			outcomes[i] = out
		}()
	}
	close(gate)
	wg.Wait()
	tally := map[string]int{}
	for _, o := range outcomes {
		tally[o]++
	}
	if tally["confirmed"] != 1 || tally["duplicate"] != 19 {
		t.Fatalf("outcomes = %v, want 1 confirmed and 19 duplicate", tally)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'confirm'`); n != 1 {
		t.Errorf("confirm mails queued = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_holds`); n != 0 {
		t.Errorf("holds left = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims WHERE booking_id IS NOT NULL AND hold_id IS NULL`); n != 6 {
		t.Errorf("claims owned by the booking = %d, want 6", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_guests`); n != 1 {
		t.Errorf("guests = %d, want 1", n)
	}
	countsMatch(t, e)
}

// chain is a hold followed, when held, by a confirm: what a guest does.
func chain(t *testing.T, req holdRequest) string {
	t.Helper()
	res, err := hold(req)
	if err != nil {
		t.Errorf("hold: %v", err)
		return "error"
	}
	if res.Status != "held" {
		return res.Status
	}
	return confirmHeld(t, res.Secret)
}

func raceChains(t *testing.T, req holdRequest, n int) map[string]int {
	t.Helper()
	outcomes := make([]string, n)
	gate := make(chan struct{})
	var wg sync.WaitGroup
	for i := range outcomes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			outcomes[i] = chain(t, req)
		}()
	}
	close(gate)
	wg.Wait()
	tally := map[string]int{}
	for _, o := range outcomes {
		tally[o]++
	}
	return tally
}

func TestRaceLastTableChainPG(t *testing.T) {
	e := openPG(t)
	id := newGuestPG(t, e, 1)
	got := raceChains(t, dinnerReq("19:00", 2, id), 20)
	if got["confirmed"] != 1 || got["unavailable"] != 19 {
		t.Fatalf("outcomes = %v, want 1 confirmed and 19 unavailable", got)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE status = 'confirmed'`); n != 1 {
		t.Errorf("confirmed bookings = %d, want 1", n)
	}
	countsMatch(t, e)
}

func TestRaceLastCoversChainPG(t *testing.T) {
	e := openPG(t)
	setNow(t, raceNow)
	id := seedCoversService(t, e, 2)
	got := raceChains(t, holdRequest{Date: "2027-01-15", Time: "12:00", Party: 2, ServiceID: id}, 20)
	if got["confirmed"] != 1 || got["unavailable"] != 19 {
		t.Fatalf("outcomes = %v, want 1 confirmed and 19 unavailable", got)
	}
	countsMatch(t, e)
}

// TestConfirmAfterTakeoverIsLapsedPG: a hold that lapsed and whose table a
// newer hold took over cannot be confirmed; the newer hold is untouched.
func TestConfirmAfterTakeoverIsLapsedPG(t *testing.T) {
	e := openPG(t)
	id := newGuestPG(t, e, 1)
	old, err := hold(dinnerReq("19:00", 2, id))
	if err != nil || old.Status != "held" {
		t.Fatalf("hold = %+v, %v", old, err)
	}
	expireHolds(t, e)
	start := time.Date(2027, 1, 15, 19, 0, 0, 0, time.UTC)
	tbl := count(t, e, `SELECT min(id) FROM tb_tables`)
	newer, err := runHold(holdArgs{Svc: service{ID: id, Name: "Dinner"}, Start: start, Dwell: 90 * time.Minute, Party: 2, Tables: []int64{tbl},
		Cells: cells(start, 90*time.Minute), HoldMin: 10, Manage: "m2", ICS: "i2", CoverCap: noLimit, PaceCap: noLimit})
	if err != nil {
		t.Fatalf("takeover: %v", err)
	}
	if out := confirmHeld(t, old.Secret); out != "lapsed" {
		t.Errorf("confirm after takeover = %q, want lapsed", out)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims WHERE hold_id = $1`, newer.HoldID); n != 6 {
		t.Errorf("the newer hold owns %d claims, want 6", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE status = 'confirmed'`); n != 0 {
		t.Errorf("confirmed bookings = %d, want 0", n)
	}
	if n, err := releaseLapsed(50); err != nil || n != 1 {
		t.Errorf("release = %d, %v", n, err)
	}
	countsMatch(t, e)
}

// TestConfirmAfterExpiryWithoutTakeoverPG: a lapsed hold nobody took over can
// still be confirmed (D1); once released it is lapsed.
func TestConfirmAfterExpiryWithoutTakeoverPG(t *testing.T) {
	e := openPG(t)
	id := newGuestPG(t, e, 1)
	a, _ := hold(dinnerReq("19:00", 2, id))
	expireHolds(t, e)
	if out := confirmHeld(t, a.Secret); out != "confirmed" {
		t.Errorf("confirm of an unreleased lapsed hold = %q, want confirmed", out)
	}
	b, _ := hold(dinnerReq("12:00", 2, id)) // another seating time is not offered: invalid
	if b.Status != "invalid" {
		t.Errorf("not a seating = %q", b.Status)
	}
	expireHolds(t, e)
	c, _ := hold(dinnerReq("21:00", 2, id))
	expireHolds(t, e)
	if n, _ := releaseLapsed(50); n != 1 {
		t.Fatalf("released %d, want 1", n)
	}
	if out := confirmHeld(t, c.Secret); out != "lapsed" {
		t.Errorf("confirm after release = %q, want lapsed", out)
	}
	countsMatch(t, e)
}

func TestTokensHashedAtRestPG(t *testing.T) {
	e := openPG(t)
	id := newGuestPG(t, e, 1)
	res, _ := hold(dinnerReq("19:00", 2, id))
	if out := confirmHeld(t, res.Secret); out != "confirmed" {
		t.Fatalf("confirm = %q", out)
	}
	key, err := hmacKey()
	if err != nil {
		t.Fatal(err)
	}
	ics := icsToken(key, res.Secret)
	// The fake host seals in the clear (S(ctx):plain), so the two sealed
	// columns are left out; everything else must hold no plaintext token.
	for _, tok := range []string{res.Secret, ics} {
		if n := count(t, e, `SELECT count(*) FROM tb_bookings b WHERE (to_jsonb(b) - 'token_sealed' - 'diet_sealed')::text LIKE '%' || $1 || '%'`, tok); n != 0 {
			t.Errorf("a plaintext token sits in tb_bookings (%d rows)", n)
		}
	}
	for _, tc := range []struct{ tok, kind string }{{res.Secret, "manage"}, {ics, "ics"}} {
		if b, ok := bookingByToken(tc.tok, tc.kind); !ok || b.Status != "confirmed" || !strings.HasPrefix(b.Ref, "TB-") {
			t.Errorf("%s token: %+v %v", tc.kind, b, ok)
		}
	}
	// A token of one kind never opens the other: not found, like an unknown one.
	if _, ok := bookingByToken(ics, "manage"); ok {
		t.Error("the calendar token opened the manage page")
	}
	if _, ok := bookingByToken(res.Secret, "ics"); ok {
		t.Error("the manage secret opened the calendar file")
	}
	if _, ok := bookingByToken(strings.Repeat("0", 32), "manage"); ok {
		t.Error("an unknown token found a booking")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE token_sealed LIKE 'S(tok:%' AND diet_sealed LIKE 'S(diet:%'`); n != 1 {
		t.Errorf("sealed copies missing (%d)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE diet_sealed LIKE '%tree nuts%' AND diet_sealed NOT LIKE 'S(diet:%'`); n != 0 {
		t.Error("the note is stored in the clear")
	}
}

func TestConfirmKeepsExistingGuestPG(t *testing.T) {
	e := openPG(t)
	id := newGuestPG(t, e, 2)
	book := func(g guestIn) {
		t.Helper()
		res, err := hold(dinnerReq("19:00", 2, id))
		if err != nil || res.Status != "held" {
			t.Fatalf("hold = %+v, %v", res, err)
		}
		b, _ := bookingByToken(res.Secret, "manage")
		if out, err := confirm(b, res.Secret, g); err != nil || out != "confirmed" && out != "confirmed_no_note" {
			t.Fatalf("confirm = %q, %v", out, err)
		}
	}
	book(guestIn{Name: "Ana Reis", Email: "ana@example.com", Phone: "+351 912 345 678", Occasion: "birthday"})
	book(guestIn{Name: "Mallory", Email: "ana@example.com", Phone: "", Occasion: "birthday", News: true})
	if n := count(t, e, `SELECT count(*) FROM tb_guests WHERE name = 'Ana Reis' AND phone = '+351 912 345 678'`); n != 1 {
		t.Errorf("guest name or phone was overwritten")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_guests WHERE news_opt_in OR news_consent_at IS NOT NULL OR news_consent_text IS NOT NULL`); n != 0 {
		t.Errorf("consent was recorded for an address the visitor did not prove")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE name = 'Mallory' AND status = 'confirmed'`); n != 1 {
		t.Errorf("the booking must keep its own name")
	}
}

func TestConfirmCapsBookingsPerEmailPG(t *testing.T) {
	e := openPG(t)
	id := newGuestPG(t, e, maxBookingsPerEmailDay+1)
	var last string
	for i := 0; i < maxBookingsPerEmailDay+1; i++ {
		res, err := hold(dinnerReq("19:00", 2, id))
		if err != nil || res.Status != "held" {
			t.Fatalf("hold %d = %+v, %v", i, res, err)
		}
		last = confirmHeld(t, res.Secret)
		if i < maxBookingsPerEmailDay {
			if last != "confirmed" && last != "confirmed_no_note" {
				t.Fatalf("confirm %d = %q", i, last)
			}
			// cancelled bookings count too, so cancel-and-repeat is capped
			seed(t, e, `UPDATE tb_bookings SET status = 'cancelled' WHERE status = 'confirmed'`)
		}
	}
	if last != "limit" {
		t.Errorf("confirm past the cap = %q, want limit", last)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_mail_queue WHERE kind = 'confirm'`); n != maxBookingsPerEmailDay {
		t.Errorf("confirm mails = %d, want %d", n, maxBookingsPerEmailDay)
	}
}
