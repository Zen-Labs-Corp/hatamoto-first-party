package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// pickerAt is a Monday morning in the studio zone the strip tests start from.
func pickerAt(t *testing.T) (time.Time, settings) {
	t.Helper()
	s := defaultSettings()
	s.Loc = time.UTC
	s.DayStripDays = 5
	return time.Date(2026, 12, 7, 6, 0, 0, 0, time.UTC), s
}

// pickerRows is a strip of five days: free with 3 left, full, free, shut (no
// session on the 10th) and booked by the visitor.
func pickerRows() []dayStripRow {
	row := func(id int64, day string, left int, mine bool) dayStripRow {
		d, _ := time.Parse(dayLayout, day)
		return dayStripRow{ID: id, On: day, StartsAt: d.Add(8 * time.Hour), EndsAt: d.Add(19 * time.Hour), Left: left, Mine: mine}
	}
	return []dayStripRow{row(1, "2026-12-07", 3, false), row(2, "2026-12-08", 0, false), row(3, "2026-12-09", 5, false),
		row(5, "2026-12-11", 2, true)}
}

var pickerRule = dayRule{Title: "Desk day", Room: "Desk room", Start: "08:00", Minutes: 660, CancelHours: 14}
var pickerPrice = &dayPrice{Name: "Day pass", PriceCents: 2500, Currency: "EUR"}

func pickerHTML(t *testing.T, q map[string]string, sess *customerSession, price *dayPrice) string {
	t.Helper()
	at, s := pickerAt(t)
	return renderSection(t, "day_picker", buildDayPicker(q, sess, s, []byte("k"), at, pickerRule, price, pickerRows()))
}

func TestDayPickerDatesQuery(t *testing.T) {
	sess := &customerSession{CustomerID: 1, CSRF: "c5"}
	out := pickerHTML(t, map[string]string{"dates": "2026-12-07,2026-12-09"}, sess, pickerPrice)
	for _, d := range []string{"2026-12-07", "2026-12-09"} {
		has(t, d, out, []string{`name="dates" value="` + d + `" checked`})
	}
	has(t, "others", out, nil, `value="2026-12-08" checked`, `value="2026-12-10" checked`, `value="2026-12-11" checked`)
	has(t, "total", out, []string{`class="cb-summary">2 days, EUR 50<`, "Free to cancel until 18:00 the day before."})
	// the HTML around the form token is the same on every run
	out = strings.Replace(out, `name="ft" value="`+between(out, `name="ft" value="`, `"`)+`"`, `name="ft" value="TOKEN"`, 1)
	golden, err := os.ReadFile("testdata/day_picker.golden.html")
	if err != nil {
		t.Fatal(err)
	}
	if out != string(golden) {
		t.Errorf("day_picker HTML changed:\n%s", out)
	}
	// bad dates and more than 14 mean nothing ticked
	for _, bad := range []string{"2026-12-07,nope", "2026-13-40", strings.Repeat("2026-12-07,", 30)} {
		has(t, bad, pickerHTML(t, map[string]string{"dates": bad}, sess, pickerPrice), nil, " checked>", "cb-summary")
	}
}

func between(s, a, b string) string {
	_, rest, _ := strings.Cut(s, a)
	v, _, _ := strings.Cut(rest, b)
	return v
}

func TestDayPickerWords(t *testing.T) {
	out := pickerHTML(t, nil, &customerSession{CustomerID: 1, CSRF: "c5"}, pickerPrice)
	has(t, "words", out, []string{"3 left", "Full", "Shut", "Booked", "is-free", "is-full", "is-shut", "is-booked"})
	has(t, "full day is not tickable", out, []string{`value="2026-12-08" disabled`, `value="2026-12-10" disabled`, `value="2026-12-11" disabled`,
		`href="/book?session=2"`})
	has(t, "free day is", out, []string{`name="dates" value="2026-12-07">`})
	has(t, "no ticks", out, nil, "cb-summary")
	has(t, "off sale", pickerHTML(t, nil, nil, nil), []string{"Day passes are not on sale yet."}, "Continue", `value="hold"`)
	has(t, "empty", renderSection(t, "day_picker", map[string]any{"empty": "No desk days are open yet."}), []string{"No desk days are open yet."}, "<form")
	at, s := pickerAt(t)
	c := buildDayPicker(map[string]string{"full": "1", "dates": "2026-12-08,2026-12-09"}, nil, s, []byte("k"), at, pickerRule, pickerPrice, pickerRows())
	if c["notice"] != "Tue 8 is full." {
		t.Errorf("notice %v", c["notice"])
	}
}

func TestDayPickerNoScript(t *testing.T) {
	b, err := os.ReadFile("sections/day_picker.html")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(b)), "<script") {
		t.Error("the section template has a script")
	}
	out := pickerHTML(t, map[string]string{"dates": "2026-12-07"}, nil, pickerPrice)
	has(t, "render", out, nil, "<script", "onclick", "arrival")
}

func TestDayPickerGuestFields(t *testing.T) {
	guest := pickerHTML(t, nil, nil, pickerPrice)
	has(t, "guest", guest, []string{`name="email"`, `name="website"`, `name="ft"`}, `name="csrf"`)
	signed := pickerHTML(t, nil, &customerSession{CustomerID: 1, CSRF: "c5"}, pickerPrice)
	has(t, "signed in", signed, []string{`name="csrf" value="c5"`, `name="ft"`}, `name="email"`, `name="website"`)
	at, s := pickerAt(t)
	s.SigninMode = "site"
	site := renderSection(t, "day_picker", buildDayPicker(nil, nil, s, []byte("k"), at, pickerRule, pickerPrice, pickerRows()))
	has(t, "site mode", site, nil, `name="email"`, `name="website"`)
}
