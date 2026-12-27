package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strconv"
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
		{"no terms", true, map[string]any{"terms_ok": false}, book, "terms", map[string]string{"back": "", "label": "I accept the waiver and terms (version 2)", "terms_path": "/waiver"}},
		{"no terms, full", true, map[string]any{"terms_ok": false, "spaces_left": 0}, book, "terms", map[string]string{"back": "waitlist"}},
		{"booked", true, map[string]any{"booking_id": 4, "booking_status": "booked", "booking_source": "credit", "credit_left": 2, "credit_size": 3, "booking_first_class": true},
			book, "booked", map[string]string{"greeting": "See you Friday, Lea.", "credits": "Credits left 2 of 3", "first_class": "Please arrive 10 minutes early for your first visit.",
				"reminder": "Reminder email the day before. Cancel free until Fri 06:00.", "line": "Fri 18:00  Room A · Instructor One"}},
		{"full", true, map[string]any{"spaces_left": 0, "source": "membership", "mem_unlimited": true, "waitlist_count": 1}, book, "waitlist",
			map[string]string{"state": "join", "button": "Join the waitlist (you're 2nd)", "booked_line": "Instructor One · 12 of 12 booked", "pay_line": "It uses your membership, so there's nothing to pay.",
				"cutoff_line": "If a spot opens before 16:00 we book you in and email you."}},
		{"listed", true, map[string]any{"spaces_left": 0, "waitlist_pos": 2}, book, "waitlist", map[string]string{"state": "listed", "position": "You're 2nd on the waitlist."}},
		{"waitlist full", true, map[string]any{"spaces_left": 0, "waitlist_count": 10}, book, "waitlist", map[string]string{"state": "closed", "text": "The waitlist for this class is full."}},
		{"waitlist desk only", true, map[string]any{"spaces_left": 0, "source": "desk"}, book, "waitlist", map[string]string{"state": "closed"}},
		{"no source", true, map[string]any{"source": nil}, book, "pay", map[string]string{"text": "You need a class pack or membership to book this class. Please contact us."}},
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

func TestAccountSavedPeople(t *testing.T) {
	r := newPageRig(t, true)
	r.account = `{"credits":0,"upcoming":[],"past":[],"waitlist":[],"receipts":[]}`
	if c, _ := r.render(t, "/account", nil); c["saved"] != nil {
		t.Errorf("an account without saved people has a saved list: %v", c["saved"])
	}
	r.account = `{"credits":0,"saved_attendees":[{"id":4,"first_name":"Ana","age":11}],"past":[],"waitlist":[],"receipts":[],
 "upcoming":[{"session_id":9,"class_name":"Sample Class","room_name":"Room A","starts_at":"2026-12-14T17:00:00Z","status":"booked","attendee_count":2,"attendees":"Ana, Bo"}]}`
	c, _ := r.render(t, "/account", nil)
	saved, _ := c["saved"].([]map[string]any)
	if len(saved) != 1 || saved[0]["label"] != "Ana (11)" || saved[0]["id"] != int64(4) || saved[0]["csrf"] == "" {
		t.Errorf("saved: %v", c["saved"])
	}
	if up := c["upcoming"].([]map[string]any); up[0]["attendees"] != "for Ana, Bo" {
		t.Errorf("upcoming: %v", up)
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

// goldenSection is the HTML a section rendered before the attendee picker.
func goldenSection(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestBookNoPickerIsUnchanged (A4): with one place per booking and no age
// rule the confirm and waitlist join screens carry no attendee field and
// render the same HTML as before attendees existed.
func TestBookNoPickerIsUnchanged(t *testing.T) {
	r := newPageRig(t, true)
	r.settings = `{"timezone":"Europe/Berlin","booking_opens_days":14,"studio_name":"Studio","terms_version":2,"max_attendees":1}`
	c, _ := r.render(t, "/book", map[string]string{"session": "9"})
	keys := []string{}
	for k := range c {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if want := "class csrf expect meta rule screen session source_line when"; strings.Join(keys, " ") != want {
		t.Errorf("confirm keys %v, want %s", keys, want)
	}
	for _, step := range []string{"places", "age", "credits", "attendees"} {
		if c, _ := r.render(t, "/book", map[string]string{"session": "9", "step": step}); c["notice"] != nil || c["picker"] != nil || c["waitlist_join"] != nil {
			t.Errorf("step %s adds attendee fields: %v", step, c)
		}
	}
	page := map[string]any{"class": "Sample Class", "when": "Mon 8 Dec, 07:00 to 07:50", "meta": "Instructor One · Room A · 3 spots left", "csrf": "c5", "session": "9",
		"screen": "confirm", "expect": "credit", "source_line": "It uses one credit (2 left after this one).", "rule": "Free cancellation until 12 hours before class."}
	if got := renderSection(t, "class_book", page); got != goldenSection(t, "class_book_confirm.golden.html") {
		t.Errorf("confirm HTML changed:\n%s", got)
	}
	join := map[string]any{"class": "Sample Class", "when": "Mon 8 Dec, 07:00 to 07:50", "meta": "Instructor One · Room A · 3 spots left", "csrf": "c5", "session": "9",
		"screen": "waitlist", "state": "join", "booked_line": "12 of 12 booked", "button": "Join the waitlist (you're 2nd)", "cutoff_line": "If a spot opens before 16:00.", "pay_line": "It uses one credit when a spot opens."}
	if got := renderSection(t, "class_book", join); got != goldenSection(t, "class_book_waitlist_join.golden.html") {
		t.Errorf("waitlist join HTML changed:\n%s", got)
	}
	r.view["spaces_left"] = 0
	if c, _ := r.render(t, "/book", map[string]string{"session": "9"}); c["picker"] != nil || c["attendees"] != nil {
		t.Errorf("waitlist join has attendee fields: %v", c)
	}
}

// TestBookPickerScreens: with attendees on, the confirm screen lists the saved
// attendees with their age on the session day, disables one outside the age
// range and explains each failed step.
func TestBookPickerScreens(t *testing.T) {
	r := newPageRig(t, true) // max_attendees defaults to 4
	r.view["min_age"], r.view["max_age"] = 10, 12
	r.view["session_day"] = "2026-12-11"
	r.view["saved"] = []map[string]any{{"id": 1, "first_name": "Ana", "dob": "2015-12-11"}, {"id": 2, "first_name": "Bo", "dob": "2015-12-12"}}
	c, _ := r.render(t, "/book", map[string]string{"session": "9"})
	items, _ := c["attendees"].([]map[string]any)
	if c["picker"] != true || len(items) != 2 || c["max"] != 4 {
		t.Fatalf("picker fields: %v", c)
	}
	ana, bo := items[0], items[1]
	if ana["label"] != "Ana (11)" || ana["disabled"] != false || ana["note"] != nil {
		t.Errorf("Ana: %v", ana)
	}
	if bo["label"] != "Bo (10)" || bo["disabled"] != false {
		t.Errorf("Bo turns 11 the day after: %v", bo)
	}
	r.view["session_day"] = "2026-12-11"
	r.view["saved"] = []map[string]any{{"id": 3, "first_name": "Cy", "dob": "2010-01-01"}}
	c, _ = r.render(t, "/book", map[string]string{"session": "9"})
	cy := c["attendees"].([]map[string]any)[0]
	if cy["disabled"] != true || cy["note"] != "this class is for ages 10 to 12, Cy can't book" {
		t.Errorf("Cy: %v", cy)
	}
	out := renderSection(t, "class_book", c)
	has(t, "picker", out, []string{`class="cb-attendees"`, `name="attendee" value="3" disabled`, "Cy (16)", `name="new_name"`, `name="new_dob"`})
	for step, want := range map[string]string{
		"places":    "Not enough places left for everyone. Book for fewer people or join the waitlist.",
		"age":       "Someone is outside the age range of this class.",
		"credits":   "A booking for several people takes one credit or membership class for each person.",
		"attendees": "Check the names and dates of birth (at most 4 people).",
	} {
		if c, _ := r.render(t, "/book", map[string]string{"session": "9", "step": step}); c["notice"] != want {
			t.Errorf("step %s notice %v, want %q", step, c["notice"], want)
		}
	}
	if c, _ := r.render(t, "/book", map[string]string{"session": "9", "step": "places"}); c["waitlist_join"] != true {
		t.Errorf("places with a credit offers the waitlist: %v", c)
	}
	r.view["source"] = "desk"
	if c, _ := r.render(t, "/book", map[string]string{"session": "9", "step": "places"}); c["waitlist_join"] != nil {
		t.Errorf("a desk customer cannot join the waitlist: %v", c)
	}
}

func TestBookedScreenNamesTheAttendees(t *testing.T) {
	r := newPageRig(t, true)
	r.view["booking_id"], r.view["booking_status"], r.view["booking_source"] = 4, "booked", "credit"
	r.view["booking_attendees"], r.view["booking_attendee_count"] = []string{"Ana", "Bo"}, 2
	if c, _ := r.render(t, "/book", map[string]string{"session": "9"}); c["who"] != "For Ana, Bo" {
		t.Errorf("who: %v", c["who"])
	}
	r.view["booking_attendees"], r.view["booking_attendee_count"] = []string{}, 1
	if c, _ := r.render(t, "/book", map[string]string{"session": "9"}); c["who"] != nil {
		t.Errorf("a single booking names nobody: %v", c["who"])
	}
}

func TestPickerMaxIncluded(t *testing.T) {
	s := settings{MaxAttendees: 4}
	if got := pickerMax(&bookView{Source: "included"}, s); strconv.Itoa(got) != includedMaxPlaces {
		t.Errorf("included picker max = %d, want %s", got, includedMaxPlaces)
	}
	for _, src := range []string{"credit", "membership", "desk", ""} {
		if got := pickerMax(&bookView{Source: src}, s); got != 4 {
			t.Errorf("%q picker max = %d, want 4", src, got)
		}
	}
}

func TestStepNoticeIncludedParty(t *testing.T) {
	if stepNotice("included_party", settings{}) == "" {
		t.Error("included_party has no notice")
	}
	if !bookSteps["included_party"] || bookStep["included_party"] == "" {
		t.Error("included_party is not a booking step")
	}
}
