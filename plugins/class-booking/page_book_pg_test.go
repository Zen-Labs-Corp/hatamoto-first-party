package main

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// pagePG renders a booking page as the customer of a live session.
func pagePG(t *testing.T, e *pgEnvT, cust int64, path string, q map[string]string) map[string]any {
	t.Helper()
	cookie := fmt.Sprintf("%s%d", strings.Repeat("p", tokenLen-4), 1000+cust)
	seed(t, e, `INSERT INTO cb_auth_sessions (token_hash, customer_id, expires_at) VALUES ($1, $2, now() + interval '1 day') ON CONFLICT ON CONSTRAINT cb_auth_sessions_hash_key DO NOTHING`, hashToken(cookie), cust)
	out, err := pageFilter(sdk.PageContext{Path: path, Query: q, Cookies: map[string]string{sessionCookieName: cookie}})
	if err != nil || len(out.Blocks) != 1 {
		t.Fatalf("%s: %v %+v", path, err, out.Blocks)
	}
	return out.Blocks[0].Content
}

func TestPGBookScreens(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"UTC","pay_at_desk":false}`
	bh := withBookHost(t)
	s := bookFixture(t, e, 1)
	sid := strconv.FormatInt(s, 10)
	q := map[string]string{"session": sid}
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 3, "", "all")

	if got := pagePG(t, e, c, "/book", q); got["screen"] != "confirm" || got["expect"] != "credit" {
		t.Fatalf("confirm: %v", got)
	}
	res := mustBook(t, bookArgs{Session: s, Customer: c, TermsVersion: 1, OpensBefore: opensBefore(defaultSettings(), now()), TZ: "UTC"})
	if res.Reason != "booked" {
		t.Fatalf("book: %+v", res)
	}
	got := pagePG(t, e, c, "/book", q)
	if got["screen"] != "booked" || got["credits"] != "Credits left 2 of 3" || got["first_class"] == "" {
		t.Fatalf("booked: %v", got)
	}
	if got = pagePG(t, e, c, "/book", map[string]string{"session": sid, "step": "cancel"}); got["screen"] != "cancel" || got["late"] != "0" {
		t.Fatalf("cancel: %v", got)
	}
	acc := pagePG(t, e, c, "/account", nil)
	up, _ := acc["upcoming"].([]map[string]any)
	if acc["screen"] != "account" || acc["credits"] != "Credits left 2" || len(up) != 1 {
		t.Fatalf("account: %v", acc)
	}

	// The session is full now: a member sees the waitlist, then lists.
	m := addCustomer(t, e, true)
	seedMembership(t, e, m, 0, "", "all")
	got = pagePG(t, e, m, "/book", q)
	if got["screen"] != "waitlist" || got["state"] != "join" || got["button"] != "Join the waitlist (you're 1st)" {
		t.Fatalf("waitlist: %v", got)
	}
	if r, err := joinWaitlist(s, m, defaultSettingsWith(t, e), "", nil, nil); err != nil || r != "joined" {
		t.Fatalf("join: %s %v", r, err)
	}
	if got = pagePG(t, e, m, "/book", q); got["state"] != "listed" || got["position"] != "You're 1st on the waitlist." {
		t.Fatalf("listed: %v", got)
	}
	if got = pagePG(t, e, m, "/account", nil); len(got["waitlist"].([]map[string]any)) != 1 {
		t.Fatalf("account waitlist: %v", got)
	}

	// No usable payment, no terms.
	n := addCustomer(t, e, false)
	if got = pagePG(t, e, n, "/book", q); got["screen"] != "terms" || got["back"] != "waitlist" {
		t.Fatalf("terms: %v", got)
	}
	_ = bh
}

func defaultSettingsWith(t *testing.T, e *pgEnvT) settings {
	t.Helper()
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPGBookScreenCategory(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"UTC","pay_at_desk":false}`
	bh := withBookHost(t)
	s := bookFixture(t, e, 5)
	q := map[string]string{"session": strconv.FormatInt(s, 10)}
	c := addCustomer(t, e, true)
	seedCredits(t, e, c, 2, "", "category:yoga")
	bh.categories["c1"] = "pilates"
	if got := pagePG(t, e, c, "/book", q); got["screen"] != "pay" {
		t.Fatalf("other category: %v", got)
	}
	bh.categories["c1"] = "yoga"
	if got := pagePG(t, e, c, "/book", q); got["screen"] != "confirm" || got["expect"] != "credit" {
		t.Fatalf("matching category: %v", got)
	}
}

func TestPGAccountPastClasses(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"UTC"}`
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	c := addCustomer(t, e, true)
	book := func(hours int, status string) {
		id := seedSession(t, e, "c1", 5, time.Now().Add(time.Duration(hours)*time.Hour))
		seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
			SELECT id, $2, starts_at, ends_at, $3, 'desk' FROM cb_sessions WHERE id = $1`, id, c, status)
	}
	book(-24, "attended")
	book(-48, "no_show")
	book(-72, "late_cancelled")
	book(-96, "booked")
	book(-120, "cancelled")
	book(-144, "cancelled_by_studio")
	book(24, "cancelled")
	book(48, "booked")
	past := pagePG(t, e, c, "/account", nil)["past"].([]map[string]any)
	var got []string
	for _, p := range past {
		got = append(got, p["status"].(string))
	}
	if want := "Attended Missed Late cancel Booked"; strings.Join(got, " ") != want {
		t.Fatalf("past statuses %q, want %q", got, want)
	}
	for i := 0; i < 12; i++ {
		book(-200-i, "attended")
	}
	if past = pagePG(t, e, c, "/account", nil)["past"].([]map[string]any); len(past) != 10 {
		t.Fatalf("past list holds %d, want 10", len(past))
	}
}

func TestPGBookedCreditSizeIgnoresGiveBack(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"UTC","pay_at_desk":false}`
	withBookHost(t)
	first := bookFixture(t, e, 5)
	second := seedSession(t, e, "c1", 5, time.Now().Add(72*time.Hour).Truncate(time.Minute))
	c := addCustomer(t, e, true)
	pu := seedCredits(t, e, c, 10, "", "all")
	opens := opensBefore(defaultSettings(), now())
	if res := mustBook(t, bookArgs{Session: first, Customer: c, TermsVersion: 1, OpensBefore: opens, TZ: "UTC"}); res.Reason != "booked" {
		t.Fatalf("book: %+v", res)
	}
	// A free cancel gives the credit back to the same lot.
	seed(t, e, `UPDATE cb_bookings SET status = 'cancelled' WHERE session_id = $1`, first)
	seed(t, e, `INSERT INTO cb_credits (customer_id, delta, reason, purchase_id) VALUES ($1, 1, 'cancel', $2)`, c, pu)
	if res := mustBook(t, bookArgs{Session: second, Customer: c, TermsVersion: 1, OpensBefore: opens, TZ: "UTC"}); res.Reason != "booked" {
		t.Fatalf("rebook: %+v", res)
	}
	got := pagePG(t, e, c, "/book", map[string]string{"session": strconv.FormatInt(second, 10)})
	if got["screen"] != "booked" || got["credits"] != "Credits left 9 of 10" {
		t.Fatalf("booked: %v", got)
	}
}

func TestPGAccountCheckedInBeforeStart(t *testing.T) {
	e := openPG(t)
	e.settings = `{"timezone":"UTC"}`
	withBookHost(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	c := addCustomer(t, e, true)
	for i, status := range []string{"attended", "late_cancelled"} {
		id := seedSession(t, e, "c1", 5, time.Now().Add(time.Duration(24+i)*time.Hour))
		seed(t, e, `INSERT INTO cb_bookings (session_id, customer_id, starts_at, ends_at, status, source)
			SELECT id, $2, starts_at, ends_at, $3, 'desk' FROM cb_sessions WHERE id = $1`, id, c, status)
	}
	acc := pagePG(t, e, c, "/account", nil)
	var notes []string
	for _, u := range acc["upcoming"].([]map[string]any) {
		if u["cancel_href"] != "" {
			t.Errorf("cancel link on %v", u)
		}
		notes = append(notes, u["note"].(string))
	}
	if want := "Checked in Late cancel"; strings.Join(notes, " ") != want {
		t.Errorf("upcoming notes %q, want %q", notes, want)
	}
	if past := acc["past"].([]map[string]any); len(past) != 0 {
		t.Errorf("past %v", past)
	}
}

// TestPGBookViewAttendees: the view carries the age range, the customer's own
// saved attendees (not another customer's) and the session's local date.
func TestPGBookViewAttendees(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO cb_rooms (name, capacity) VALUES ('Room A', 20)`)
	late := time.Now().Add(48 * time.Hour).UTC().Truncate(24 * time.Hour).Add(23*time.Hour + 30*time.Minute) // 23:30 UTC
	s := seedSession(t, e, "c1", 5, late)
	seed(t, e, `INSERT INTO cb_class_rules (class_id, min_age, max_age) VALUES ('c1', 5, 12)`)
	c, other := addCustomer(t, e, true), addCustomer(t, e, true)
	seed(t, e, `INSERT INTO cb_saved_attendees (customer_id, first_name, dob) VALUES ($1, 'Ana', '2016-05-06'), ($2, 'Zed', '2015-01-01')`, c, other)
	st := defaultSettings()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	st.Loc = loc
	v, err := loadBookView(s, c, st, "", nil)
	if err != nil || v == nil {
		t.Fatalf("%v %v", v, err)
	}
	if v.MinAge == nil || *v.MinAge != 5 || v.MaxAge == nil || *v.MaxAge != 12 {
		t.Errorf("age range %v %v", v.MinAge, v.MaxAge)
	}
	if len(v.Saved) != 1 || v.Saved[0].FirstName != "Ana" || v.Saved[0].DOB != "2016-05-06" {
		t.Errorf("saved %+v", v.Saved)
	}
	if want := late.In(loc).Format(dateLayout); v.SessionDay != want || want == late.Format(dateLayout) {
		t.Errorf("session day %q, want the next local day %q", v.SessionDay, want)
	}
}
