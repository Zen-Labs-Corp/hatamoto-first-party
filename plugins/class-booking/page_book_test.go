package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// pageRig is a fake host for the booking pages: one session on Fri 11 Dec
// 2026 at 18:00 studio time, a signed-in customer (or none), and the view the
// scenario sets.
type pageRig struct {
	*fakeHost
	cookies  map[string]string
	view     map[string]any
	account  string
	lastUsed time.Time
	viewErr  error
}

func newPageRig(t *testing.T, signedIn bool) *pageRig {
	t.Helper()
	loc := berlin(t)
	fixedNow(t, time.Date(2026, 12, 10, 6, 0, 0, 0, loc))
	r := &pageRig{fakeHost: newFakeHost(t), cookies: map[string]string{}, lastUsed: now().Add(-time.Minute)}
	withBookHost(t)
	r.settings = `{"timezone":"Europe/Berlin","booking_opens_days":14,"studio_name":"Studio","terms_version":2}`
	if signedIn {
		r.cookies[sessionCookieName] = strings.Repeat("c", tokenLen)
	}
	start := time.Date(2026, 12, 11, 18, 0, 0, 0, loc)
	r.view = map[string]any{
		"class_id": "c1", "class_name": "Sample Class", "instructor_name": "Instructor One", "room_name": "Room A",
		"starts_at": start.UTC().Format(time.RFC3339), "ends_at": start.Add(50 * time.Minute).UTC().Format(time.RFC3339),
		"status": "scheduled", "capacity": 12, "spaces_left": 3, "opens_ok": true,
		"terms_ok": true, "source": "credit", "lot_left": 3, "waitlist_count": 0,
	}
	r.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM cb_meta"):
			return testKeyCell, nil
		case strings.Contains(c.sql, "FROM cb_auth_sessions a JOIN"):
			return fmt.Sprintf(`{"id":3,"customer_id":5,"email":"a@example.test","name":"Lea","last_used_at":%q}`, r.lastUsed.UTC().Format(time.RFC3339)), nil
		case c.sql == bookViewSQL:
			if r.viewErr != nil {
				return "", r.viewErr
			}
			return jsonString(r.view), nil
		case c.sql == accountViewSQL:
			return r.account, nil
		}
		return "null", nil
	}
	return r
}

func jsonString(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// render runs the page filter and returns the content of the one block it put
// on the page.
func (r *pageRig) render(t *testing.T, path string, q map[string]string) (map[string]any, sdk.PageContext) {
	t.Helper()
	out, err := pageFilter(sdk.PageContext{Path: path, Query: q, Cookies: r.cookies})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Blocks) != 1 {
		t.Fatalf("%s: %d blocks, want 1", path, len(out.Blocks))
	}
	return out.Blocks[0].Content, out
}

func TestBookPageScreens(t *testing.T) {
	book := map[string]string{"session": "9"}
	cases := []struct {
		name     string
		signedIn bool
		change   map[string]any
		query    map[string]string
		screen   string
		want     map[string]string
	}{
		{"anonymous", false, nil, book, "signin", map[string]string{"next": "/book?session=9", "rule": "Free cancellation until 12 hours before class."}},
		{"anonymous full", false, map[string]any{"spaces_left": 0}, book, "signin", map[string]string{"next": "/book?session=9&step=waitlist"}},
		{"no terms", true, map[string]any{"terms_ok": false}, book, "terms", map[string]string{"back": "", "label": "I accept the studio waiver and terms (version 2)", "terms_path": "/waiver"}},
		{"no terms, full", true, map[string]any{"terms_ok": false, "spaces_left": 0}, book, "terms", map[string]string{"back": "waitlist"}},
		{"booked", true, map[string]any{"booking_id": 4, "booking_status": "booked", "booking_source": "credit", "credit_left": 2, "credit_size": 3, "booking_first_class": true},
			book, "booked", map[string]string{"greeting": "See you Friday, Lea.", "credits": "Credits left 2 of 3", "first_class": "Arrive 10 minutes early for your first class.",
				"reminder": "Reminder email the day before. Cancel free until Fri 06:00.", "line": "Fri 18:00  Room A · Instructor One"}},
		{"full", true, map[string]any{"spaces_left": 0, "source": "membership", "mem_unlimited": true, "waitlist_count": 1}, book, "waitlist",
			map[string]string{"state": "join", "button": "Join the waitlist (you're 2nd)", "booked_line": "Instructor One · 12 of 12 booked", "pay_line": "It uses your membership, so there's nothing to pay.",
				"cutoff_line": "If a spot opens before 16:00 we book you in and email you."}},
		{"listed", true, map[string]any{"spaces_left": 0, "waitlist_pos": 2}, book, "waitlist", map[string]string{"state": "listed", "position": "You're 2nd on the waitlist."}},
		{"waitlist full", true, map[string]any{"spaces_left": 0, "waitlist_count": 10}, book, "waitlist", map[string]string{"state": "closed", "text": "The waitlist for this class is full."}},
		{"waitlist desk only", true, map[string]any{"spaces_left": 0, "source": "desk"}, book, "waitlist", map[string]string{"state": "closed"}},
		{"no source", true, map[string]any{"source": nil}, book, "pay", map[string]string{"text": "You need a class pack or membership to book this class. Ask the studio."}},
		{"ok", true, nil, book, "confirm", map[string]string{"expect": "credit", "rule": "Free cancellation until 12 hours before class.",
			"source_line": "It uses one credit (2 left after this one)."}},
		{"ok inside the window", true, map[string]any{"starts_at": time.Date(2026, 12, 10, 6, 35, 0, 0, time.UTC).Format(time.RFC3339), "ends_at": time.Date(2026, 12, 10, 7, 25, 0, 0, time.UTC).Format(time.RFC3339)}, book, "confirm",
			map[string]string{"rule": "It's less than 12 hours before class, so cancelling counts as a late cancel."}},
		{"anonymous inside the window", false, map[string]any{"starts_at": time.Date(2026, 12, 10, 6, 35, 0, 0, time.UTC).Format(time.RFC3339), "ends_at": time.Date(2026, 12, 10, 7, 25, 0, 0, time.UTC).Format(time.RFC3339)}, book, "signin",
			map[string]string{"rule": "It's less than 12 hours before class, so cancelling counts as a late cancel."}},
		{"no booking", true, map[string]any{"booking": "none"}, book, "closed", map[string]string{"text": "No booking needed for this class."}},
		{"no booking, signed out", false, map[string]any{"booking": "none"}, book, "closed", map[string]string{"text": "No booking needed for this class."}},
		{"no booking, booked before", true, map[string]any{"booking": "none", "booking_id": 4, "booking_status": "booked", "booking_source": "credit"}, book, "booked", nil},
		{"no booking, booked before, cancel", true, map[string]any{"booking": "none", "booking_id": 4, "booking_status": "booked", "booking_source": "credit"}, map[string]string{"session": "9", "step": "cancel"}, "cancel", nil},
		{"no booking, on the waitlist", true, map[string]any{"booking": "none", "spaces_left": 0, "waitlist_pos": 2}, map[string]string{"session": "9", "step": "waitlist"}, "waitlist", map[string]string{"state": "listed"}},
		{"members only", true, map[string]any{"members_only": true}, book, "closed", map[string]string{"text": "This class is for members."}},
		{"members only, booked before", true, map[string]any{"members_only": true, "booking_id": 4, "booking_status": "booked", "booking_source": "desk"}, book, "booked", nil},
		{"included", true, map[string]any{"source": "included", "included_tier": "family-plus"}, book, "confirm",
			map[string]string{"expect": "included", "source_line": "Included in Family Plus, so there's nothing to pay."}},
		{"included, full", true, map[string]any{"source": "included", "included_tier": "gold", "spaces_left": 0}, book, "waitlist",
			map[string]string{"state": "join", "pay_line": "Included in Gold, so there's nothing to pay."}},
		{"cancelled class", true, map[string]any{"status": "cancelled"}, book, "closed", nil},
		{"not open", true, map[string]any{"opens_ok": false}, book, "closed", nil},
		{"no session", true, nil, map[string]string{}, "none", nil},
		{"bad session", true, nil, map[string]string{"session": "9x"}, "none", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newPageRig(t, tc.signedIn)
			for k, v := range tc.change {
				r.view[k] = v
			}
			c, _ := r.render(t, "/book", tc.query)
			if c["screen"] != tc.screen {
				t.Fatalf("screen %v, want %s: %v", c["screen"], tc.screen, c)
			}
			for k, want := range tc.want {
				if got := fmt.Sprint(c[k]); got != want {
					t.Errorf("%s = %q, want %q", k, got, want)
				}
			}
			if tc.screen == "booked" {
				key, _ := signingKey()
				if c["ics_url"] != "/p/class-booking/ics/"+signID(key, "ics", 4) {
					t.Errorf("ics_url %v", c["ics_url"])
				}
			}
			if (tc.screen == "confirm" || tc.screen == "terms") && tc.change["starts_at"] == nil {
				if c["when"] != "Fri 11 Dec, 18:00 to 18:50" || (tc.change["spaces_left"] == nil && c["meta"] != "Instructor One · Room A · 3 spots left") {
					t.Errorf("when/meta: %v / %v", c["when"], c["meta"])
				}
			}
		})
	}
}

func TestPageCancelScreen(t *testing.T) {
	for _, tc := range []struct {
		name string
		at   time.Time
		late string
	}{
		{"free", time.Date(2026, 12, 10, 6, 0, 0, 0, berlin(t)), "0"},
		{"late", time.Date(2026, 12, 11, 8, 0, 0, 0, berlin(t)), "1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newPageRig(t, true)
			fixedNow(t, tc.at)
			r.view["booking_status"], r.view["booking_source"] = "booked", "membership"
			c, _ := r.render(t, "/book", map[string]string{"session": "9", "step": "cancel"})
			s, _ := loadSettings()
			start := time.Date(2026, 12, 11, 18, 0, 0, 0, s.Loc)
			late := cancelIsLate(start, tc.at, s)
			if c["screen"] != "cancel" || c["late"] != tc.late || late != (tc.late == "1") {
				t.Fatalf("screen %v late %v: %v", c["screen"], c["late"], c)
			}
			if c["rule"] != cancelText(late, "membership", false, s, start) {
				t.Errorf("rule %q differs from cancelText", c["rule"])
			}
			if c["line"] != "Fri 18:00 Sample Class" {
				t.Errorf("line %v", c["line"])
			}
		})
	}
}

func TestBookPageFailsOpen(t *testing.T) {
	in := sdk.PageContext{Path: "/book", Query: map[string]string{"session": "9"}, Blocks: []sdk.Block{{ID: "b1", Type: "hero"}}}
	unchanged := func(t *testing.T, r *pageRig) {
		t.Helper()
		in.Cookies = r.cookies
		out, err := pageFilter(in)
		if err != nil || !reflect.DeepEqual(out, in) {
			t.Errorf("page changed or failed: %+v, %v", out, err)
		}
	}
	t.Run("settings error", func(t *testing.T) {
		r := newPageRig(t, true)
		r.settingsErr = errors.New("down")
		unchanged(t, r)
	})
	t.Run("db error", func(t *testing.T) {
		r := newPageRig(t, true)
		r.viewErr = &sdk.HostError{Code: sdk.ErrUnavailable}
		unchanged(t, r)
	})
	t.Run("session error", func(t *testing.T) {
		r := newPageRig(t, true)
		inner := r.answer
		r.answer = func(c call) (string, error) {
			if strings.Contains(c.sql, "FROM cb_auth_sessions") {
				return "", errors.New("down")
			}
			return inner(c)
		}
		unchanged(t, r)
	})
	t.Run("panic", func(t *testing.T) {
		r := newPageRig(t, true)
		inner := r.answer
		r.answer = func(c call) (string, error) {
			if c.sql == bookViewSQL {
				panic("boom")
			}
			return inner(c)
		}
		unchanged(t, r)
	})
}

func TestSigninContinueBadToken(t *testing.T) {
	r := newPageRig(t, false)
	for _, tok := range []string{"short", strings.Repeat("a", tokenLen-1) + "$", strings.Repeat("a", tokenLen+1), "<script>"} {
		c, _ := r.render(t, "/signin", map[string]string{"t": tok, "next": "/account"})
		if c["screen"] != "form" {
			t.Errorf("token %q: screen %v", tok, c["screen"])
		}
		if strings.Contains(fmt.Sprint(c), tok) {
			t.Errorf("token %q echoed: %v", tok, c)
		}
	}
	good := strings.Repeat("a", tokenLen)
	c, _ := r.render(t, "/signin", map[string]string{"t": good, "next": "https://elsewhere.example.test"})
	if c["screen"] != "continue" || c["t"] != good || c["next"] != "" || c["ft"] == "" {
		t.Errorf("continue: %v", c)
	}
	c, _ = r.render(t, "/signin", map[string]string{"step": "sent"})
	if c["screen"] != "sent" || c["minutes"] != "30" {
		t.Errorf("sent: %v", c)
	}
}

func TestSigninSignedIn(t *testing.T) {
	r := newPageRig(t, true)
	c, _ := r.render(t, "/signin", nil)
	if c["screen"] != "signed_in" || c["email"] != "a@example.test" || len(fmt.Sprint(c["csrf"])) != 32 {
		t.Errorf("signed in: %v", c)
	}
}

func TestAccountAnonymousShowsSignin(t *testing.T) {
	r := newPageRig(t, false)
	c, _ := r.render(t, "/account", nil)
	if c["screen"] != "signin" || c["next"] != "/account" || c["ft"] == "" {
		t.Errorf("anonymous account: %v", c)
	}
	for _, call := range r.calls {
		if call.sql == accountViewSQL {
			t.Error("account data read without a session")
		}
	}
}

func TestAccountScreen(t *testing.T) {
	r := newPageRig(t, true)
	r.account = `{"membership":{"name":"8 a month","renews":"2027-01-01T00:00:00Z","price_cents":11900,"currency":"EUR","unlimited":false,"period":"month","classes_left":5},
 "credits":2,
 "upcoming":[{"session_id":9,"class_name":"Sample Class","room_name":"Room A","starts_at":"2026-12-14T17:00:00Z","status":"booked"}],
 "past":[{"class_name":"Sample Class","starts_at":"2026-12-01T17:00:00Z","status":"attended"}],
 "waitlist":[{"session_id":11,"class_name":"Other Class","starts_at":"2026-12-15T17:00:00Z","pos":3}]}`
	c, _ := r.render(t, "/account", nil)
	if c["screen"] != "account" || c["name"] != "Lea" || c["membership"] != "Membership 8 a month   Renews 1 Jan, EUR 119" ||
		c["classes_left"] != "Classes left this month 5" || c["credits"] != "Credits left 2" || c["data_href"] != "/p/class-booking/account/data" {
		t.Errorf("account: %v", c)
	}
	up := c["upcoming"].([]map[string]any)
	if len(up) != 1 || up[0]["when"] != "Mon 18:00" || up[0]["cancel_href"] != "/book?session=9&step=cancel" {
		t.Errorf("upcoming: %v", up)
	}
	past := c["past"].([]map[string]any)
	if len(past) != 1 || past[0]["status"] != "Attended" {
		t.Errorf("past: %v", past)
	}
	w := c["waitlist"].([]map[string]any)
	if len(w) != 1 || w[0]["position"] != "You're 3rd on the waitlist" {
		t.Errorf("waitlist: %v", w)
	}
}

func TestSlideSetsCookie(t *testing.T) {
	r := newPageRig(t, true)
	r.lastUsed = now().Add(-2 * time.Hour)
	_, out := r.render(t, "/book", map[string]string{"session": "9"})
	if len(out.SetCookies) != 1 || out.SetCookies[0].Name != sessionCookieName || out.SetCookies[0].Value != r.cookies[sessionCookieName] || out.SetCookies[0].MaxAge != sessionMaxAge {
		t.Errorf("set cookies %+v", out.SetCookies)
	}
	r2 := newPageRig(t, true)
	if _, out := r2.render(t, "/book", map[string]string{"session": "9"}); len(out.SetCookies) != 0 {
		t.Errorf("a fresh session set cookies: %+v", out.SetCookies)
	}
}

func TestBookPageHostCalls(t *testing.T) {
	r := newPageRig(t, true)
	r.render(t, "/book", map[string]string{"session": "9"}) // warms the signing key
	n := countHostCalls(t)
	r.render(t, "/book", map[string]string{"session": "9"})
	if *n > 5 {
		t.Errorf("%d host calls, want at most 5", *n)
	}
	// A customer with something bound to a category costs the entries call
	// and a second read.
	r.view["needs_category"] = true
	r.entities = func(fn string, a map[string]any) (string, error) {
		return `{"id":"c1","fields":{"category":"yoga"}}`, nil
	}
	*n = 0
	r.render(t, "/book", map[string]string{"session": "9"})
	if *n > 6 {
		t.Errorf("%d host calls with a category, want at most 6", *n)
	}
}

func TestPlaceSection(t *testing.T) {
	c := map[string]any{"screen": "x"}
	in := sdk.PageContext{Blocks: []sdk.Block{
		{ID: "a", Type: "hero"},
		{ID: "b", Type: "text", Title: "T", Fields: map[string]any{"anchor": placeholderAnchor}},
		{ID: "c", Type: typeBook, Title: "Own"},
	}}
	out := placeSection(in, typeBook, c)
	if out.Blocks[2].Content["screen"] != "x" || out.Blocks[2].Title != "Own" || out.Blocks[1].Type != "text" {
		t.Errorf("own type not preferred: %+v", out.Blocks)
	}
	in.Blocks = in.Blocks[:2]
	out = placeSection(in, typeBook, c)
	if out.Blocks[1].Type != typeBook || out.Blocks[1].ID != "b" || out.Blocks[1].Title != "T" || in.Blocks[1].Type != "text" {
		t.Errorf("anchor not filled or input changed: %+v / %+v", out.Blocks, in.Blocks)
	}
	out = placeSection(sdk.PageContext{}, typeSignin, c)
	if len(out.Blocks) != 1 || out.Blocks[0].ID != mainBlockID || out.Blocks[0].Type != typeSignin {
		t.Errorf("not appended: %+v", out.Blocks)
	}
}

func TestOrdinal(t *testing.T) {
	for n, want := range map[int]string{1: "1st", 2: "2nd", 3: "3rd", 4: "4th", 11: "11th", 12: "12th", 21: "21st", 112: "112th"} {
		if got := ordinal(n); got != want {
			t.Errorf("ordinal(%d) = %s, want %s", n, got, want)
		}
	}
}

func TestCancelRuleLine(t *testing.T) {
	at := time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC)
	s := defaultSettings()
	if got := cancelRuleLine(s, at.Add(2*24*time.Hour), at); got != "Free cancellation until 12 hours before class." {
		t.Errorf("far class: %q", got)
	}
	if got := cancelRuleLine(s, at.Add(35*time.Minute), at); !strings.Contains(got, "late cancel") || strings.Contains(got, "Free cancellation") {
		t.Errorf("near class: %q", got)
	}
	s.LateCancelRule = "free"
	if got := cancelRuleLine(s, at.Add(35*time.Minute), at); got != "Cancellation is always free." {
		t.Errorf("free rule: %q", got)
	}
}

func TestBookedFieldsReminderToday(t *testing.T) {
	s := defaultSettings()
	key := []byte("test-key")
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	reminder := func(start time.Time) string {
		f := bookedFields(&bookView{BookingID: 4}, &customerSession{}, s, key, start, at)
		for i := 0; i+1 < len(f); i += 2 {
			if f[i] == "reminder" {
				return f[i+1].(string)
			}
		}
		return ""
	}
	// The reminder goes out six hours before midnight of the class day, so
	// a class later today has had it due since booking.
	if got := reminder(at.Add(3 * time.Hour)); !strings.HasPrefix(got, "Reminder email today.") {
		t.Errorf("same day: %q", got)
	}
	if got := reminder(at.Add(48 * time.Hour)); !strings.HasPrefix(got, "Reminder email the day before.") {
		t.Errorf("two days out: %q", got)
	}
}
