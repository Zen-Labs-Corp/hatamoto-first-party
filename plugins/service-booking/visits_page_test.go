package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// withAreas answers entities.list with the two published areas of areas_test.go
// on top of the database host, and drops the snapshot around the test.
func withAreas(t *testing.T) {
	t.Helper()
	invalidateAreas()
	t.Cleanup(invalidateAreas)
	base := callHost
	t.Cleanup(func() { callHost = base })
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesList {
			return jsonInto(twoAreas, out)
		}
		return base(fn, args, out)
	}
}

func slotsPage(t *testing.T, q map[string]string) sdk.Block {
	t.Helper()
	return renderPath(t, pathSlots, q)
}

// A visit at the customer's address asks for the postcode first, refuses a
// postcode outside every published area with a call-back notice, and shows
// arrival windows (never start times) inside one.
func TestPGSlotsPostcodeStep(t *testing.T) {
	e := holdSalon(t)
	e.settings = berlin
	withAreas(t)
	travelService(t, e)

	b := slotsPage(t, map[string]string{"service": "colour", "date": "2027-01-15"})
	form, _ := b.Content["postcode_form"].(map[string]any)
	if b.Type != "sbk_slots" || form == nil || form["action"] != pathSlots || form["service"] != "colour" || b.Content["windows"] != nil {
		t.Fatalf("no postcode: %s %s", b.Type, contentJSON(b))
	}
	html := renderFlow(t, "sbk_slots", b.Content)
	for _, want := range []string{`<form method="get" action="/appointments">`, `name="postcode"`, `name="service" value="colour"`} {
		if !strings.Contains(html, want) {
			t.Errorf("postcode form lacks %q:\n%s", want, html)
		}
	}

	out := slotsPage(t, map[string]string{"service": "colour", "date": "2027-01-15", "postcode": "kf9 1ab"})
	if out.Type != "sbk_notice" || out.Content["title"] != "Outside the areas we cover" || out.Content["tel"] != "07700900123" ||
		out.Content["text"] != "Sorry, KF9 is outside the areas we cover." || out.Content["callback"] != true {
		t.Errorf("outside: %s %s", out.Type, contentJSON(out))
	}
	if html := renderFlow(t, "sbk_notice", out.Content); !strings.Contains(html, `<a class="sbk-button" href="tel:07700900123">Ask us to call you back</a>`) {
		t.Errorf("no call-back button:\n%s", html)
	}
	if strings.Contains(contentJSON(out), "1AB") {
		t.Error("the notice echoes the inward half of the postcode")
	}
	if back := slotsPage(t, map[string]string{"service": "colour", "step": stepOutside}); back.Type != "sbk_notice" || back.Content["title"] != "Outside the areas we cover" {
		t.Errorf("step outside: %s", contentJSON(back))
	}

	in := slotsPage(t, map[string]string{"service": "colour", "date": "2027-01-15", "postcode": "KF1 4RD"})
	if in.Type != "sbk_slots" || in.Content["coverage"] != "We cover KF1 (Kelford town)." || in.Content["times"] != nil {
		t.Fatalf("inside: %s", contentJSON(in))
	}
	if html := renderFlow(t, "sbk_slots", in.Content); !strings.Contains(html, "<legend>Arrival on Fri 15</legend>") {
		t.Errorf("legend is not the day label:\n%s", html)
	}
	ws, _ := in.Content["windows"].([]map[string]any)
	if len(ws) != 2 || ws[0]["label"] != "8am to 12pm" || ws[0]["full"] != false || ws[1]["label"] != "12pm to 4pm" {
		t.Fatalf("windows = %+v", in.Content["windows"])
	}
	days := in.Content["days"].([]map[string]any)
	if href := days[0]["href"].(string); !strings.Contains(href, "postcode=KF1+4RD") || !strings.Contains(href, "service=colour") {
		t.Errorf("day link lost the postcode: %s", href)
	}
	if _, add := in.Content["add"]; add {
		t.Error("another service is offered next to a visit at the address")
	}
	html = renderFlow(t, "sbk_slots", in.Content)
	for _, want := range []string{`name="window" value="0" required`, `name="window" value="1" required`, `name="postcode" value="KF1 4RD"`,
		`name="address"`, `autocomplete="street-address"`, `maxlength="300"`, `name="access_notes"`, `maxlength="500"`, "We cover KF1 (Kelford town).", "A reminder comes the day before."} {
		if !strings.Contains(html, want) {
			t.Errorf("windows html lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, `name="start"`) || strings.Contains(html, "09:00") || strings.Contains(html, "Add another service") {
		t.Errorf("a start time or an add link is shown:\n%s", html)
	}
}

// A window with no free start is shown disabled.
func TestPGSlotsFullWindow(t *testing.T) {
	e := holdSalon(t)
	withAreas(t)
	travelService(t, e)
	e.settings = berlin
	seed(t, e, `UPDATE sbk_hours SET start_minute = 780`) // nobody works before 13:00
	b := slotsPage(t, map[string]string{"service": "colour", "date": "2027-01-15", "postcode": "KF1 4RD"})
	ws, _ := b.Content["windows"].([]map[string]any)
	if len(ws) != 2 || ws[0]["full"] != true || ws[1]["full"] != false {
		t.Fatalf("windows = %+v", b.Content["windows"])
	}
	if html := renderFlow(t, "sbk_slots", b.Content); !strings.Contains(html, `name="window" value="0" required disabled`) {
		t.Errorf("the full window is not disabled:\n%s", html)
	}
}

// At the business nothing of the visit flow shows, and a visit at the address
// cannot be mixed with another service.
func TestPGSlotsAtBusinessAndBasket(t *testing.T) {
	e := holdSalon(t)
	withAreas(t)
	travelService(t, e)

	b := slotsPage(t, map[string]string{"service": "cut", "date": "2027-01-15", "postcode": "KF1 4RD"})
	for _, k := range []string{"windows", "postcode", "coverage", "postcode_form", "reminder"} {
		if _, ok := b.Content[k]; ok {
			t.Errorf("an at-business page carries %s", k)
		}
	}
	if len(timeLabels(b.Content)) == 0 {
		t.Error("an at-business page has no times")
	}
	html := renderFlow(t, "sbk_slots", b.Content)
	if strings.Contains(html, `name="window"`) || strings.Contains(html, `name="address"`) || !strings.Contains(html, `name="start"`) {
		t.Errorf("at-business html changed:\n%s", html)
	}

	mixed := slotsPage(t, map[string]string{"service": "colour,cut"})
	if mixed.Type != "sbk_slots" || mixed.Content["problem"] != onTheirOwn || mixed.Content["choose"] == nil || mixed.Content["windows"] != nil {
		t.Errorf("basket: %s", contentJSON(mixed))
	}
}
