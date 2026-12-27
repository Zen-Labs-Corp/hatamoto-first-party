package main

import (
	"testing"
	"time"
)

// setRule stores the rule of class c1.
func setRule(t *testing.T, e *pgEnvT, booking, who, tiers, included string) {
	t.Helper()
	seed(t, e, `INSERT INTO cb_class_rules (class_id, booking, who, tiers, included_tiers) VALUES ('c1', $1, $2, $3::text[], $4::text[])
 ON CONFLICT (class_id) DO UPDATE SET booking = $1, who = $2, tiers = $3::text[], included_tiers = $4::text[]`, booking, who, tiers, included)
}

// clearBookings removes every booking and the credits spent on them.
func clearBookings(t *testing.T, e *pgEnvT) {
	t.Helper()
	seed(t, e, `DELETE FROM cb_credits WHERE booking_id IS NOT NULL`)
	seed(t, e, `DELETE FROM cb_bookings`)
}

func visitorBook(t *testing.T, s, cust int64, level string, tiers []string, expect string) bookResult {
	t.Helper()
	a := args(s, cust)
	a.Level, a.Tiers, a.Expect = level, tiers, expect
	return mustBook(t, a)
}

// TestBookingRules is the server-side rule check: who may book, a session type
// that is closed, the included source, and what a form cannot change.
func TestBookingRules(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 3, "", "all")

	setRule(t, e, "open", "members", "{}", "{}")
	if got := visitorBook(t, s, c, "public", nil, "").Reason; got != "members_only" {
		t.Errorf("public visitor on members-only: %q", got)
	}
	if got := visitorBook(t, s, c, "members", nil, "").Reason; got != "booked" {
		t.Errorf("member on members-only: %q", got)
	}
	clearBookings(t, e)

	setRule(t, e, "open", "tiers", "{gold}", "{}")
	if got := visitorBook(t, s, c, "members", []string{"basic"}, "").Reason; got != "members_only" {
		t.Errorf("visitor without the tier: %q", got)
	}
	if got := visitorBook(t, s, c, "members", []string{"gold"}, "").Reason; got != "booked" {
		t.Errorf("visitor with the tier: %q", got)
	}
	clearBookings(t, e)

	setRule(t, e, "none", "everyone", "{}", "{}")
	if got := visitorBook(t, s, c, "members", []string{"gold"}, "").Reason; got != "closed" {
		t.Errorf("booking none: %q", got)
	}
	// a desk walk-in ignores every rule
	setRule(t, e, "none", "tiers", "{gold}", "{}")
	w := args(s, c)
	w.Desk, w.ActorRole, w.ActorID = true, "editor", "u1"
	if res := mustBook(t, w); res.Reason != "booked" || res.Source != "credit" {
		t.Errorf("walk-in on a none class: %+v", res)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE session_id = $1 AND status = 'booked'`, s); n != 1 {
		t.Errorf("%d bookings, want only the walk-in", n)
	}
}

// TestBookingRulesIncluded: the included source comes only from the stored
// rule and the visitor's tiers; a form value can only be compared with it.
func TestBookingRulesIncluded(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 3, "", "all")
	setRule(t, e, "open", "everyone", "{}", "{gold}")

	if got := visitorBook(t, s, c, "members", []string{"basic"}, "included").Reason; got != "changed" {
		t.Errorf("expect=included without the tier: %q", got)
	}
	// a rule on another class does not include this one
	seed(t, e, `UPDATE cb_class_rules SET class_id = 'other'`)
	if got := visitorBook(t, s, c, "members", []string{"gold"}, "included").Reason; got != "changed" {
		t.Errorf("expect=included on a class with no rule: %q", got)
	}
	seed(t, e, `UPDATE cb_class_rules SET class_id = 'c1'`)

	if res := visitorBook(t, s, c, "members", []string{"basic"}, ""); res.Source != "credit" {
		t.Errorf("without the tier: %+v", res)
	}
	clearBookings(t, e)

	// a form saying credit while the tier makes it included is a change, not a charge
	if got := visitorBook(t, s, c, "members", []string{"gold"}, "credit").Reason; got != "changed" {
		t.Errorf("expect=credit with the tier: %q", got)
	}
	res := visitorBook(t, s, c, "members", []string{"gold"}, "included")
	if res.Reason != "booked" || res.Source != "included" {
		t.Fatalf("with the tier: %+v", res)
	}
	if got := balance(t, e, c); got != 3 {
		t.Errorf("credits left %d, want 3: an included booking spends none", got)
	}
	// cancelling it returns nothing: nothing was spent
	var out map[string]any
	if err := dbJSON(cancelSQL, &out, s, c, false, 12, "forfeit", "", "", false); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, e, c); got != 3 || count(t, e, `SELECT count(*) FROM cb_bookings WHERE source = 'included' AND status = 'cancelled'`) != 1 {
		t.Errorf("after cancelling: balance %d", got)
	}
}

// TestBookingRulesWaitlist: the who rule applies at join, the included flag is
// kept on the entry, and promotion honours it with nobody to ask.
func TestBookingRulesWaitlist(t *testing.T) {
	e := openPG(t)
	s := fullSession(t, e)
	c := addCustomer(t, e, true)
	setRule(t, e, "open", "tiers", "{gold}", "{gold}")

	st := defaultSettings()
	if got, err := joinWaitlist(s, c, st, "members", []string{"basic"}, nil); err != nil || got != "members_only" {
		t.Fatalf("join without the tier: %q %v", got, err)
	}
	if got, err := joinWaitlist(s, c, st, "members", []string{"gold"}, nil); err != nil || got != "joined" {
		t.Fatalf("join with the tier (included, so no credit needed): %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_waitlist WHERE included`); n != 1 {
		t.Fatalf("%d included entries, want 1", n)
	}
	// the rule changes and nobody asks the provider: the snapshot decides
	setRule(t, e, "open", "everyone", "{}", "{}")
	seed(t, e, `UPDATE cb_bookings SET status = 'cancelled' WHERE session_id = $1`, s)
	if n := promoteSession(s, st, 3); n != 1 {
		t.Fatalf("promoted %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM cb_bookings WHERE customer_id = $1 AND status = 'booked' AND source = 'included'`, c); n != 1 {
		t.Errorf("the promoted booking is not included")
	}
}

func TestBookingRulesClosedSessionRefusesJoin(t *testing.T) {
	e := openPG(t)
	s := fullSession(t, e)
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 1, "", "all")
	setRule(t, e, "none", "everyone", "{}", "{}")
	if got, err := joinWaitlist(s, c, defaultSettings(), "members", nil, nil); err != nil || got != "closed" {
		t.Errorf("join a none class: %q %v", got, err)
	}
	if got, err := ruleGate(s, "members", nil); err != nil || got != "closed" {
		t.Errorf("checkout gate on a none class: %q %v", got, err)
	}
	setRule(t, e, "open", "everyone", "{}", "{gold}")
	if got, err := ruleGate(s, "members", []string{"gold"}); err != nil || got != "included" {
		t.Errorf("checkout gate with an included tier: %q %v", got, err)
	}
	if got, err := ruleGate(s, "members", nil); err != nil || got != "" {
		t.Errorf("checkout gate with nothing: %q %v", got, err)
	}
}

// TestPGNoBookingClassStaysOnTheRegister: a class that is not booked online
// still has a roster and takes a desk walk-in; the schedule row has no link.
func TestPGNoBookingClassStaysOnTheRegister(t *testing.T) {
	e := openPG(t)
	withBookHost(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	setRule(t, e, "none", "members", "{}", "{}")

	w := args(s, c)
	w.Desk, w.ActorRole, w.ActorID = true, "editor", "u1"
	if res := mustBook(t, w); res.Reason != "booked" {
		t.Fatalf("walk-in: %+v", res)
	}
	_, rows := rosterOf(t, s)
	if len(rows) != 1 {
		t.Errorf("roster has %d rows, want the walk-in", len(rows))
	}
	rowsOf, _, err := loadWindow(now().Add(-time.Hour), now().Add(7*24*time.Hour))
	if err != nil || len(rowsOf) != 1 || rowsOf[0].Booking != "none" {
		t.Fatalf("window rows %+v %v", rowsOf, err)
	}
	if got := rowContent(rowsOf[0], defaultSettings(), now()); got["action_href"] != "" {
		t.Errorf("the schedule links a class that is not booked online: %v", got)
	}
}

// TestPGBookViewShowsTheRule: the /book view carries the rule for the visitor.
func TestPGBookViewShowsTheRule(t *testing.T) {
	e := openPG(t)
	s := bookFixture(t, e, 5)
	c := addCustomer(t, e, true)
	setRule(t, e, "open", "tiers", "{gold}", "{gold,silver}")
	view := func(level string, tiers []string) *bookView {
		t.Helper()
		v, err := loadBookView(s, c, defaultSettings(), level, tiers)
		if err != nil || v == nil {
			t.Fatalf("view: %v %v", v, err)
		}
		return v
	}
	if v := view("members", []string{"basic"}); !v.MembersOnly || v.Source == "included" || v.IncludedTier != nil {
		t.Errorf("without the tier: %+v", v)
	}
	if v := view("members", []string{"silver", "gold"}); v.MembersOnly || v.Source != "included" || v.IncludedTier == nil || *v.IncludedTier != "gold" {
		t.Errorf("with the tiers: %+v", v)
	}
	setRule(t, e, "none", "everyone", "{}", "{}")
	if v := view("", nil); v.Booking != "none" || v.MembersOnly {
		t.Errorf("none: %+v", v)
	}
}
