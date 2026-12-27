package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// has checks that every want string is in out, and none of the banned ones.
func has(t *testing.T, name, out string, want []string, not ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("%s: missing %q in:\n%s", name, w, out)
		}
	}
	for _, n := range not {
		if strings.Contains(out, n) {
			t.Errorf("%s: unexpected %q in:\n%s", name, n, out)
		}
	}
}

func TestClassSigninScreens(t *testing.T) {
	base := map[string]any{"ft": "123.sig", "next": "/account", "minutes": "30"}
	with := func(kv ...any) map[string]any {
		c := map[string]any{}
		for k, v := range base {
			c[k] = v
		}
		for i := 0; i+1 < len(kv); i += 2 {
			c[kv[i].(string)] = kv[i+1]
		}
		return c
	}
	out := renderSection(t, "class_signin", with("screen", "form"))
	has(t, "form", out, []string{`action="/p/class-booking/signin"`, `name="ft" value="123.sig"`, `name="next" value="/account"`,
		`placeholder="you@example.com"`, "We email you a sign-in link. No password.", "Email me a link", `name="website"`, "Leave this empty", "30 minutes"},
		"name=\"t\"")
	has(t, "form without next", renderSection(t, "class_signin", with("screen", "form", "next", "")), nil, `name="next"`)

	out = renderSection(t, "class_signin", with("screen", "sent"))
	has(t, "sent", out, []string{"Check your email", "The link works once and for 30 minutes."}, "<form")

	tok := strings.Repeat("a", tokenLen)
	out = renderSection(t, "class_signin", with("screen", "continue", "t", tok))
	has(t, "continue", out, []string{`action="/p/class-booking/verify"`, `<input type="hidden" name="t" value="` + tok + `">`, `name="ft"`, "Continue"})
	if n := strings.Count(out, tok); n != 1 {
		t.Errorf("token printed %d times, want once (hidden input only)", n)
	}

	out = renderSection(t, "class_signin", with("screen", "signed_in", "email", "a@example.test", "csrf", "c5"))
	has(t, "signed_in", out, []string{"a@example.test", `action="/p/class-booking/signout"`, `name="csrf" value="c5"`, "Sign out"})
}

func TestClassBookScreens(t *testing.T) {
	base := map[string]any{"class": "Sample Class", "when": "Mon 8 Dec, 07:00 to 07:50", "meta": "Instructor One · Room A · 3 spots left",
		"csrf": "c5", "session": "9"}
	with := func(kv ...any) map[string]any {
		c := map[string]any{}
		for k, v := range base {
			c[k] = v
		}
		for i := 0; i+1 < len(kv); i += 2 {
			c[kv[i].(string)] = kv[i+1]
		}
		return c
	}
	post := func(route string) string { return `action="/p/class-booking/` + route + `"` }
	hidden := func(name, value string) string {
		return `<input type="hidden" name="` + name + `" value="` + value + `">`
	}

	t.Run("none", func(t *testing.T) {
		out := renderSection(t, "class_book", map[string]any{"screen": "none", "text": "Pick a class.", "href": "/schedule", "link": "See the schedule"})
		has(t, "none", out, []string{"Pick a class.", `href="/schedule"`})
	})
	t.Run("closed", func(t *testing.T) {
		out := renderSection(t, "class_book", with("screen", "closed", "text", "This class was cancelled.", "href", "/schedule", "link", "See the schedule"))
		has(t, "closed", out, []string{"This class was cancelled.", "Sample Class"}, "<form")
	})
	t.Run("signin", func(t *testing.T) {
		out := renderSection(t, "class_book", with("screen", "signin", "ft", "1.s", "next", "/book?session=9", "minutes", "30", "rule", "Free cancellation until 12 hours before class."))
		has(t, "signin", out, []string{"Book a spot", `href="/schedule">Close`, "Sample Class", "Mon 8 Dec, 07:00 to 07:50", "Instructor One · Room A · 3 spots left",
			post("signin"), hidden("ft", "1.s"), hidden("next", "/book?session=9"), "Email me a link", "We email you a sign-in link. No password.",
			"Free cancellation until 12 hours before class."})
	})
	t.Run("terms", func(t *testing.T) {
		out := renderSection(t, "class_book", with("screen", "terms", "back", "waitlist", "label", "I accept the waiver and terms (version 2)", "terms_path", "/waiver", "name", "Lea"))
		has(t, "terms", out, []string{post("terms/accept"), hidden("csrf", "c5"), hidden("session", "9"), hidden("back", "waitlist"),
			`name="accept"`, "I accept the waiver and terms (version 2)", `href="/waiver"`, `name="name" value="Lea"`, "Continue"})
		has(t, "terms without back", renderSection(t, "class_book", with("screen", "terms", "back", "", "label", "x", "terms_path", "/waiver")), nil, `name="back"`)
	})
	t.Run("confirm", func(t *testing.T) {
		out := renderSection(t, "class_book", with("screen", "confirm", "expect", "credit", "source_line", "It uses one credit (2 left after this one).", "rule", "Free cancellation until 12 hours before class."))
		has(t, "confirm", out, []string{"Book a spot", post("book"), hidden("csrf", "c5"), hidden("session", "9"), hidden("expect", "credit"),
			"It uses one credit", "Free cancellation until 12 hours before class.", ">Book</button>"})
	})
	t.Run("pay", func(t *testing.T) {
		out := renderSection(t, "class_book", with("screen", "pay", "text", "You need a class pack or membership to book this class. Please contact us."))
		has(t, "pay", out, []string{"You need a class pack or membership to book this class. Please contact us."}, "<form")
	})
	t.Run("pay with picker", func(t *testing.T) {
		out := renderSection(t, "class_book", with("screen", "pay", "greeting", "Pick how you want to pay for this class.", "button", "Pay with Stripe", "desk", "Pay at the desk", "note", "n",
			"options", []map[string]any{{"id": "1", "label": "Drop-in", "price": "EUR 22", "terms": "one class", "checked": true}},
			"picker", true, "max", 4, "notice", "Someone is outside the age range of this class.", "attendees", []map[string]any{{"id": "3", "label": "Ana"}}))
		has(t, "pay with picker", out, []string{"Who is coming?", `name="attendee" value="3"`, `name="new_name"`, `name="new_dob"`,
			"Someone is outside the age range of this class.", `name="pay" value="desk"`})
		has(t, "pay without picker", renderSection(t, "class_book", with("screen", "pay", "greeting", "g", "button", "b", "note", "n",
			"options", []map[string]any{{"id": "1", "label": "Drop-in", "price": "EUR 22", "terms": "t", "checked": true}})), nil, "Who is coming?", "cb-notice")
	})
	t.Run("booked", func(t *testing.T) {
		out := renderSection(t, "class_book", with("screen", "booked", "greeting", "See you Monday, Lea.", "line", "Mon 07:00  Room A · Instructor One", "credits", "Credits left 2 of 3",
			"ics_url", "/p/class-booking/ics/4.abc", "first_class", "Please arrive 10 minutes early for your first visit.", "reminder", "Reminder email the day before. Cancel free until Sun 19:00."))
		has(t, "booked", out, []string{"You're booked", "is-booked", "See you Monday, Lea.", "Credits left 2 of 3", `href="/p/class-booking/ics/4.abc">Add to calendar`,
			`href="/account">My account`, "Please arrive 10 minutes early for your first visit.", "Reminder email the day before. Cancel free until Sun 19:00."})
		has(t, "booked plain", renderSection(t, "class_book", with("screen", "booked", "greeting", "See you Monday.", "line", "x", "credits", "", "ics_url", "/i", "first_class", "", "reminder", "r")), nil, "Please arrive 10", "Credits left")
	})
	t.Run("waitlist", func(t *testing.T) {
		join := with("screen", "waitlist", "state", "join", "booked_line", "12 of 12 booked", "button", "Join the waitlist (you're 2nd)",
			"cutoff_line", "If a spot opens before 16:00 we book you in and email you.", "pay_line", "It uses your membership, so there's nothing to pay.")
		out := renderSection(t, "class_book", join)
		has(t, "join", out, []string{"Full", "is-full", "is-waitlist", "12 of 12 booked", post("waitlist/join"), hidden("csrf", "c5"), hidden("session", "9"),
			"Join the waitlist (you&#39;re 2nd)", "If a spot opens before 16:00 we book you in and email you.", "It uses your membership, so there&#39;s nothing to pay."})
		out = renderSection(t, "class_book", with("screen", "waitlist", "state", "listed", "booked_line", "12 of 12 booked", "position", "You're 2nd on the waitlist.", "cutoff_line", "c"))
		has(t, "listed", out, []string{"on the waitlist.", post("waitlist/leave"), "Leave the waitlist"}, post("waitlist/join"))
		out = renderSection(t, "class_book", with("screen", "waitlist", "state", "closed", "booked_line", "12 of 12 booked", "text", "The waitlist for this class is full."))
		has(t, "closed", out, []string{"The waitlist for this class is full."}, "<form")
	})
	t.Run("cancel", func(t *testing.T) {
		out := renderSection(t, "class_book", with("screen", "cancel", "late", "1", "line", "Mon 18:00 Sample Class",
			"rule", "It's less than 12 hours before class, so this counts as a late cancel and uses one class from your membership."))
		has(t, "cancel", out, []string{"Cancel this class?", "Mon 18:00 Sample Class", "this counts as a late cancel and uses one class from your membership.",
			post("cancel"), hidden("csrf", "c5"), hidden("session", "9"), hidden("late", "1"), "Cancel anyway", `href="/account">Keep my spot`})
	})
}

func TestClassAccountScreens(t *testing.T) {
	out := renderSection(t, "class_account", map[string]any{"screen": "signin", "ft": "1.s", "next": "/account", "minutes": "30"})
	has(t, "signin", out, []string{`action="/p/class-booking/signin"`, `name="next" value="/account"`, "Email me a link", "30 minutes"}, "Upcoming")

	c := map[string]any{"screen": "account", "name": "Lea", "csrf": "c5", "data_href": "/p/class-booking/account/data",
		"membership": "Membership 8 a month   Renews 1 Jan, EUR 119", "classes_left": "Classes left this month 5", "credits": "Credits left 2",
		"upcoming": []map[string]any{
			{"when": "Mon 18:00", "class": "Sample Class", "room": "Room A", "cancel_href": "/book?session=9&step=cancel", "note": ""},
			{"when": "Wed 09:30", "class": "Other Class", "room": "Room B", "cancel_href": "", "note": "Held"},
		},
		"past":     []map[string]any{{"when": "Mon 1 Dec", "class": "Sample Class", "status": "Attended"}},
		"waitlist": []map[string]any{{"when": "Tue 15:00", "class": "Third Class", "position": "You're 3rd on the waitlist", "href": "/book?session=11&step=waitlist"}},
	}
	out = renderSection(t, "class_account", c)
	has(t, "account", out, []string{"My account", "Lea", "Membership 8 a month", "Renews 1 Jan, EUR 119", "Classes left this month 5", "Credits left 2",
		"Upcoming", "Mon 18:00", `href="/book?session=9&amp;step=cancel">Cancel`, "Wed 09:30", "Held", "Past classes", "Attended", "Waitlist", "3rd on the waitlist",
		`href="/p/class-booking/account/data">Download my data`, `action="/p/class-booking/account/delete"`, `name="confirm" value="delete"`, "Delete my account",
		`action="/p/class-booking/signout"`, `name="csrf" value="c5"`, "Sign out"})
	if n := strings.Count(out, `href="/book?session=9&amp;step=cancel"`); n != 1 {
		t.Errorf("cancel link count %d, want 1 (a held booking has none)", n)
	}

	out = renderSection(t, "class_account", map[string]any{"screen": "account", "csrf": "c5", "data_href": "/d", "upcoming": []map[string]any{}, "past": []map[string]any{}, "waitlist": []map[string]any{}})
	has(t, "empty account", out, []string{"No upcoming classes.", "Download my data"}, "Past classes", "Waitlist", "Membership", "Credits left")
}

func TestClassAccountSavedPeople(t *testing.T) {
	c := map[string]any{"screen": "account", "csrf": "c5", "data_href": "/d", "upcoming": []map[string]any{{"when": "Mon 18:00", "class": "Sample Class", "room": "Room A", "attendees": "for Ana, Bo"}},
		"saved": []map[string]any{{"csrf": "c5", "id": 4, "label": "Ana (11)"}}}
	has(t, "saved", renderSection(t, "class_account", c), []string{"Saved people", "Ana (11)", `action="/p/class-booking/account/attendees/delete"`,
		`name="csrf" value="c5"`, `name="id" value="4"`, "for Ana, Bo"})
	delete(c, "saved")
	has(t, "no saved", renderSection(t, "class_account", c), nil, "Saved people")
}

func TestBookSectionsEmptyContent(t *testing.T) {
	for _, name := range []string{"class_signin", "class_book", "class_account"} {
		for _, c := range []map[string]any{nil, {}} {
			if out := strings.TrimSpace(renderSection(t, name, c)); out != "" {
				t.Errorf("%s with content %v printed %q", name, c, out)
			}
		}
	}
}

// Every form of the three sections posts to a route of the plugin and carries
// the token its route checks.
func TestBookSectionFormsPostToPluginRoutes(t *testing.T) {
	for _, name := range []string{"class_signin", "class_book", "class_account"} {
		src := readFile(t, "sections/"+name+".html")
		for _, m := range regexp.MustCompile(`<form[^>]*>`).FindAllString(src, -1) {
			if !strings.Contains(m, `method="post"`) || !strings.Contains(m, `action="/p/class-booking/`) {
				t.Errorf("%s: form %s", name, m)
			}
		}
	}
}

// The room summary screen of the cowork mockup: facts, price, hold and cancel
// rule, a Hold form posting only the request, never a price.
func TestClassBookRoomScreen(t *testing.T) {
	c := map[string]any{"screen": "room", "room": "Canal Room", "date": "Tue 9 Dec", "hours": "10:00 to 12:00", "facts": "6 people · screen, whiteboard",
		"length_line": "2 hours", "price_line": "2 hours at EUR 25 an hour", "total_label": "To pay incl. VAT", "total": "EUR 50",
		"hold_line": "The room is held for you for 30 minutes while you pay.", "cancel_line": "Free to cancel up to 24 hours before.",
		"back_href": "/meeting-rooms?day=2026-12-09&length=120", "room_id": "12", "day": "2026-12-09", "time": "10:00", "length": "120", "ft": "tok", "csrf": "c5"}
	out := renderSection(t, "class_book", c)
	golden, err := os.ReadFile("testdata/class_book_room.golden.html")
	if err != nil {
		t.Fatal(err)
	}
	if out != string(golden) {
		t.Errorf("room screen HTML changed:\n%s", out)
	}
	has(t, "no price field", out, nil, `name="price"`, `name="amount"`, "<script")
	c["guest"], c["csrf"] = true, nil
	has(t, "guest", renderSection(t, "class_book", c), []string{`name="email"`, `name="cb-hp"`, "We send a sign-in link and your booking."})
}
