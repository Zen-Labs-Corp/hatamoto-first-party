package main

import (
	"fmt"
	"html/template"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// upcomingHost answers the upcoming query with two sessions of "Reformer
// Foundations" on Mon 14 Dec 2026 (07:00 and 18:00 Berlin).
func upcomingHost(t *testing.T) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Berlin"}`
	noEntities(t, h)
	loc := berlin(t)
	at := func(hour int) time.Time { return time.Date(2026, 12, 14, hour, 0, 0, 0, loc) }
	answerRows(t, h, []sessionRow{
		{ID: 1, ClassID: "c1", ClassName: "Reformer Foundations", RoomName: "Studio 1", StartsAt: at(7), EndsAt: at(8)},
		{ID: 2, ClassID: "c1", ClassName: "Reformer Strength", RoomName: "Studio 1", StartsAt: at(18), EndsAt: at(19)},
	})
	return h
}

func runFunc(t *testing.T, name, args string) string {
	t.Helper()
	out, err := guest.Handle(guest.FuncExport(name), []byte(args))
	if err != nil {
		t.Fatalf("%s returned an error: %v", name, err)
	}
	return string(out)
}

func TestNextSessionsFunc(t *testing.T) {
	h := upcomingHost(t)
	if got := runFunc(t, "next_sessions", `["c1"]`); got != "Mon 07:00, Mon 18:00" {
		t.Errorf("got %q", got)
	}
	if len(h.calls) != 1 || len(h.calls[0].args) != 2 || h.calls[0].args[0] != "c1" || fmt.Sprint(h.calls[0].args[1]) != "5" {
		t.Fatalf("calls: %+v", h.calls)
	}
	if !strings.Contains(h.calls[0].sql, "s.class_id = $1") || !strings.Contains(h.calls[0].sql, "status = 'scheduled'") {
		t.Errorf("SQL: %s", h.calls[0].sql)
	}
	assertGuardWords(t, h.calls[0].sql)
}

func TestTeachesFunc(t *testing.T) {
	h := upcomingHost(t)
	if got := runFunc(t, "teaches", `["i1"]`); got != "Reformer Foundations Mon 07:00, Reformer Strength Mon 18:00" {
		t.Errorf("got %q", got)
	}
	if !strings.Contains(h.calls[0].sql, "s.instructor_id = $1") {
		t.Errorf("SQL: %s", h.calls[0].sql)
	}
	assertGuardWords(t, h.calls[0].sql)
}

func TestFuncsFailEmpty(t *testing.T) {
	cases := map[string]struct {
		args  string
		setup func(h *fakeHost)
	}{
		"no args":      {`[]`, nil},
		"two args":     {`["c1","c2"]`, nil},
		"not a string": {`[7]`, nil},
		"path":         {`["/classes/x"]`, nil},
		"long id":      {`["` + strings.Repeat("a", 65) + `"]`, nil},
		"empty id":     {`[""]`, nil},
		"panic":        {`["c1"]`, func(h *fakeHost) { h.answer = func(call) (string, error) { panic("boom") } }},
		"no rows": {`["c1"]`, func(h *fakeHost) {
			h.answer = func(call) (string, error) { return `[]`, nil }
		}},
	}
	for name, c := range cases {
		for _, fn := range []string{"next_sessions", "teaches"} {
			h := upcomingHost(t)
			if c.setup != nil {
				c.setup(h)
			}
			out, err := guest.Handle(guest.FuncExport(fn), []byte(c.args))
			if err != nil || len(out) != 0 {
				t.Errorf("%s %s: out %q err %v", fn, name, out, err)
			}
		}
	}
	// A bad argument makes no host call at all.
	h := upcomingHost(t)
	runFunc(t, "next_sessions", `["../x"]`)
	if len(h.calls) != 0 {
		t.Errorf("host called for a bad id: %+v", h.calls)
	}
}

func TestFuncsReportHostFailure(t *testing.T) {
	cases := map[string]func(h *fakeHost){
		"settings error": func(h *fakeHost) { h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable} },
		"db error": func(h *fakeHost) {
			h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
		},
	}
	for name, setup := range cases {
		for _, fn := range []string{"next_sessions", "teaches"} {
			h := upcomingHost(t)
			setup(h)
			out, err := guest.Handle(guest.FuncExport(fn), []byte(`["c1"]`))
			if err == nil || len(out) != 0 {
				t.Errorf("%s %s: out %q err %v, want an error", fn, name, out, err)
			}
			if len(h.logs) != 1 {
				t.Errorf("%s %s: logs %v", fn, name, h.logs)
			}
		}
	}
}

func TestFuncsRegistered(t *testing.T) {
	upcomingHost(t)
	for _, fn := range []string{"next_sessions", "teaches"} {
		if got := runFunc(t, fn, `["c1"]`); got == "" {
			t.Errorf("%s: not registered or empty", fn)
		}
	}
}

// renderUpcoming renders one of the two text sections with dot, using the stub
// funcs, which mirror the real ones: "" for "".
func renderUpcoming(t *testing.T, name, stub string, dot any) string {
	t.Helper()
	tpl, err := template.New(name + ".html").Funcs(template.FuncMap{
		stub: func(id string) string {
			if id == "" || id == "none" {
				return ""
			}
			return "Mon 07:00 (" + id + ")"
		},
	}).ParseFiles("sections/" + name + ".html")
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := tpl.ExecuteTemplate(&sb, "section-"+name, dot); err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(sb.String())
}

func TestUpcomingTeachesSections(t *testing.T) {
	cases := []struct {
		section, stub, key, want string
	}{
		{"class_upcoming", "plugin_class_booking_next_sessions", "class",
			`<p class="cb cb-upcoming">Next sessions: Mon 07:00 (c1) <a href="/schedule">See the schedule</a></p>`},
		{"class_teaches", "plugin_class_booking_teaches", "instructor",
			`<p class="cb cb-teaches">Teaches this week: Mon 07:00 (c1)</p>`},
	}
	for _, c := range cases {
		got := renderUpcoming(t, c.section, c.stub, map[string]any{"Type": c.section, "Content": map[string]any{c.key: "c1"}})
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.section, got, c.want)
		}
		for name, dot := range map[string]any{
			"no content":  map[string]any{"Type": c.section},
			"nil content": map[string]any{"Content": nil},
			"no key":      map[string]any{"Content": map[string]any{}},
			"empty key":   map[string]any{"Content": map[string]any{c.key: ""}},
			"empty text":  map[string]any{"Content": map[string]any{c.key: "none"}},
			"other key":   map[string]any{"Content": map[string]any{"room": "c1"}},
		} {
			if got := renderUpcoming(t, c.section, c.stub, dot); got != "" {
				t.Errorf("%s %s: got %q, want nothing", c.section, name, got)
			}
		}
	}
}

func TestDayPassPriceFunc(t *testing.T) {
	pr := newPricingRig(t, false, false)
	run := func() string {
		t.Helper()
		return runFunc(t, "day_pass_price", `[]`)
	}
	ten, five := 10, 5
	day := func(id int64, kind string, cents int64, credits *int, active bool) product {
		return product{ID: id, Name: "Desk", Kind: kind, Credits: credits, PriceCents: cents, Currency: "EUR", AppliesTo: "kind:day", Active: active}
	}
	// no day product: nothing, whatever class products there are
	if got := run(); got != "" {
		t.Errorf("without day products: %q", got)
	}
	pr.products = append(pr.products, day(20, "drop-in", 2500, nil, true), day(21, "drop-in", 1800, nil, false))
	if got := run(); got != "EUR 25 a day" {
		t.Errorf("day pass only: %q", got)
	}
	pr.products = append(pr.products, day(22, "pack", 21000, &ten, true), day(23, "pack", 12500, &five, true), day(24, "pack", 100, &ten, false))
	if got := run(); got != "EUR 25 a day or 10 days for EUR 210" {
		t.Errorf("with packs: %q", got)
	}
	// the answer is prices only: no count of desks, no arrival text
	if got := run(); strings.Contains(strings.ToLower(got), "left") || strings.Contains(strings.ToLower(got), "arriv") {
		t.Errorf("the func prints more than prices: %q", got)
	}
	pr.dbErr = true
	if _, err := guest.Handle(guest.FuncExport("day_pass_price"), []byte(`[]`)); err == nil {
		t.Error("a host failure must be returned")
	}
}

func TestDayPassPriceTextNeverNamesSpaces(t *testing.T) {
	three := 3
	ps := []product{{Kind: "drop-in", PriceCents: 2550, Currency: "EUR", AppliesTo: "kind:day", Active: true},
		{Kind: "pack", Credits: &three, PriceCents: 6000, Currency: "EUR", AppliesTo: "kind:day", Active: true},
		{Kind: "drop-in", PriceCents: 100, Currency: "EUR", AppliesTo: "all", Active: true}}
	if got := dayPassPriceText(ps); got != "EUR 25.50 a day or 3 days for EUR 60" {
		t.Errorf("got %q", got)
	}
	if got := dayPassPriceText(ps[2:]); got != "" {
		t.Errorf("class product only: %q", got)
	}
}
