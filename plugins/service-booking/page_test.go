package main

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// pageCtx is a render of path with the page_query values given.
func pageCtx(path string, q map[string]string) sdk.PageContext {
	return sdk.PageContext{Path: path, Query: q, Blocks: []sdk.Block{{ID: "b1", Type: "content", Title: "Book", Fields: map[string]any{"anchor": "service-booking"}}}}
}

// pageHost answers what a page render reads: settings, the site address, and
// the database through answer.
func pageHost(t *testing.T, settingsJSON string, origin bool, answer func(c call) (string, error)) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.settings = settingsJSON
	h.answer = answer
	if origin {
		h.entities = func(string, map[string]any) (string, error) { return `{"url":"` + testOrigin + pathSlots + `"}`, nil }
	}
	return h
}

func blockOf(t *testing.T, p sdk.PageContext) sdk.Block {
	t.Helper()
	if len(p.Blocks) != 1 {
		t.Fatalf("%d blocks, want the placeholder replaced", len(p.Blocks))
	}
	return p.Blocks[0]
}

func TestPageFilterIgnoresOtherPaths(t *testing.T) {
	h := pageHost(t, `{}`, true, nil)
	for _, path := range []string{"/", "/gift-voucher", "/vouchers", "/appointments/other", "/book"} {
		in := pageCtx(path, nil)
		out, err := pageFilter(in)
		if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Type != "content" {
			t.Errorf("%s changed the page: %+v %v", path, out.Blocks, err)
		}
	}
	if n := len(h.calls) + len(h.entityCalls); n != 0 {
		t.Errorf("%d host calls for pages that are not ours", n)
	}
}

func TestPageSlotsCallToBook(t *testing.T) {
	pageHost(t, `{"phone":"07700 900123"}`, true, func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM sbk_services s") || strings.Contains(c.sql, "ids AS") {
			return `{"services":[{"id":"colour","name":"Colour","minutes":60,"payment_mode":"deposit","bookable_online":true,"active":true,"staff":[],"overrides":[],"resources":[]}],"people":[],"busy":[],"catalog":[]}`, nil
		}
		return `null`, nil
	})
	out, err := pageFilter(pageCtx(pathSlots, map[string]string{"service": "colour", "step": "call"}))
	if err != nil {
		t.Fatal(err)
	}
	b := blockOf(t, out)
	if b.Type != "sbk_notice" || b.ID != "b1" || b.Content["title"] != "Call to book" || b.Content["tel"] != "07700900123" || b.Content["phone"] != "07700 900123" {
		t.Errorf("block = %+v", b)
	}
}

func TestPageSlotsBadServiceShowsTheList(t *testing.T) {
	var sawCatalog bool
	pageHost(t, `{}`, true, func(c call) (string, error) {
		if strings.Contains(c.sql, "'catalog'") {
			sawCatalog = true
			return `{"catalog":[{"id":"cut","name":"Cut","minutes":60},{"id":"colour","name":"Root colour","minutes":90,"price_cents":4500}]}`, nil
		}
		return `null`, nil
	})
	for _, bad := range []string{"cut'; drop", "a,b,c,d,e", "../x", strings.Repeat("a", 65), ","} {
		sawCatalog = false
		out, _ := pageFilter(pageCtx(pathSlots, map[string]string{"service": bad}))
		b := blockOf(t, out)
		if b.Type != "sbk_slots" || !sawCatalog {
			t.Errorf("%q: block %s, catalog read %v", bad, b.Type, sawCatalog)
			continue
		}
		list, _ := b.Content["choose"].([]map[string]any)
		if len(list) != 2 || list[1]["href"] != "/appointments?service=colour" || list[1]["minutes_text"] != "1 h 30" || list[1]["meta"] != "1 h 30 · €45" || list[1]["id"] != "colour" || b.Content["ask_postcode"] != false || b.Content["problem"] == nil {
			t.Errorf("%q: content = %+v", bad, b.Content)
		}
	}
	// No service at all is the same list, with no complaint.
	out, _ := pageFilter(pageCtx(pathSlots, nil))
	if b := blockOf(t, out); b.Content["problem"] != nil || b.Content["choose"] == nil {
		t.Errorf("no service: %+v", b.Content)
	}
}

func TestPageSlotsClosed(t *testing.T) {
	pageHost(t, `{}`, false, nil)
	out, _ := pageFilter(pageCtx(pathSlots, map[string]string{"service": "cut"}))
	if b := blockOf(t, out); b.Type != "sbk_notice" || b.Content["title"] != "Online booking is not open" {
		t.Errorf("no site address: %+v", b)
	}
	pageHost(t, `{"timezone":"Mars/Base"}`, true, nil)
	out, _ = pageFilter(pageCtx(pathSlots, map[string]string{"service": "cut"}))
	if b := blockOf(t, out); b.Type != "sbk_notice" || b.Content["title"] != "Online booking is not open" {
		t.Errorf("bad time zone: %+v", b)
	}
}

func TestPageFilterFailsOpen(t *testing.T) {
	h := newFakeHost(t) // settings answer, entities fail: closed notice, never an error
	h.settings = `{}`
	in := pageCtx(pathSlots, nil)
	out, err := pageFilter(in)
	if err != nil || len(out.Blocks) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	callHost = func(string, any, any) error { panic("boom") }
	out, err = pageFilter(in)
	if err != nil || out.Blocks[0].Type != "content" {
		t.Errorf("a panic changed the page: %+v %v", out, err)
	}
}

func TestSlotQueryServices(t *testing.T) {
	cases := map[string]bool{"a": true, "a,b": true, "a,a": true, "a,b,c,d": true, "a,b,c,d,e": false, "": false, "a b": false, "a;": false}
	for in, want := range cases {
		if _, ok := queryServices(in); ok != want {
			t.Errorf("queryServices(%q) ok = %v, want %v", in, ok, want)
		}
	}
	if ids, _ := queryServices("a,,b,a"); strings.Join(ids, ",") != "a,b" {
		t.Errorf("ids = %v", ids)
	}
	if got := slotsHref([]string{"colour", "cut"}, "2", "2027-01-15", "taken"); got != "/appointments?date=2027-01-15&service=colour%2Ccut&staff=2&step=taken" {
		t.Errorf("slotsHref = %s", got)
	}
	if u, _ := url.Parse(slotsHref(nil, "", "", "")); u.RawQuery != "" {
		t.Errorf("empty slotsHref = %s", u)
	}
}

func timeLabels(c map[string]any) []string {
	var out []string
	for _, m := range c["times"].([]map[string]any) {
		out = append(out, m["label"].(string))
	}
	return out
}

func TestPGPageSlots(t *testing.T) {
	e := holdSalon(t)
	_ = e
	render := func(q map[string]string) sdk.Block {
		t.Helper()
		out, err := pageFilter(pageCtx(pathSlots, q))
		if err != nil {
			t.Fatal(err)
		}
		return blockOf(t, out)
	}
	b := render(map[string]string{"service": "cut", "date": "2027-01-15"})
	if b.Type != "sbk_slots" || b.Content["date"] != "2027-01-15" || b.Content["action"] != "/p/service-booking/book/hold" {
		t.Fatalf("block = %s %+v", b.Type, b.Content)
	}
	labels := timeLabels(b.Content)
	if len(labels) == 0 || labels[0] != "09:00" || labels[len(labels)-1] != "16:00" {
		t.Errorf("times = %v", labels)
	}
	if first := b.Content["times"].([]map[string]any)[0]; first["end"] == nil || first["end"] == "" || first["end"] == first["label"] {
		t.Errorf("first time has no end: %v", first)
	}
	if tot, _ := b.Content["total"].(string); !strings.HasSuffix(tot, " in total") {
		t.Errorf("total = %v", b.Content["total"])
	}
	days := b.Content["days"].([]map[string]any)
	if len(days) != 7 || days[0]["label"] != "Fri 15" || days[0]["current"] != true || days[0]["href"] != "/appointments?date=2027-01-15&service=cut" {
		t.Errorf("days = %+v", days)
	}
	if b.Content["earlier"] != "/appointments?date=2027-01-08&service=cut" || b.Content["later"] == nil {
		t.Errorf("earlier %v later %v", b.Content["earlier"], b.Content["later"])
	}
	key, _ := hmacSecret()
	if ft, _ := b.Content["ft"].(string); !strings.Contains(ft, ".") || ft[strings.Index(ft, ".")+1:] != tokenMAC(key, ft[:strings.Index(ft, ".")]) {
		t.Errorf("ft = %v is not signed with the site key", b.Content["ft"])
	}
	people := b.Content["people"].([]map[string]any)
	if len(people) != 3 || people[0]["name"] != "Anyone" || people[0]["current"] != true || people[1]["name"] != "Mia" {
		t.Errorf("people = %+v", people) // team order: Mia sorts before Priya
	}
	add := b.Content["add"].([]map[string]any)
	if len(add) != 1 || add[0]["name"] != "Colour" || add[0]["href"] != "/appointments?date=2027-01-15&service=cut%2Ccolour" {
		t.Errorf("add = %+v", add)
	}

	// A chosen person who is busy loses the time; Anyone keeps it.
	postHold(t, holdForm([]string{"colour"}, "2", "2027-01-15", holdSlot, raceFormToken(t)))
	mia := render(map[string]string{"service": "colour", "date": "2027-01-15", "staff": "2"})
	if mia.Content["staff"] != "2" || strings.Contains(strings.Join(timeLabels(mia.Content), " "), "10:00") {
		t.Errorf("Mia's times = %v, staff %v", timeLabels(mia.Content), mia.Content["staff"])
	}
	anyone := render(map[string]string{"service": "colour", "date": "2027-01-15", "staff": "nobody"})
	if anyone.Content["staff"] != nil || !strings.Contains(strings.Join(timeLabels(anyone.Content), " "), "10:00") {
		t.Errorf("anyone's times = %v, staff %v", timeLabels(anyone.Content), anyone.Content["staff"])
	}
	// No date: the first day with a time (the notice is two hours, so today).
	if first := render(map[string]string{"service": "cut"}); first.Content["date"] != "2027-01-01" || timeLabels(first.Content)[0] != "14:00" {
		t.Errorf("default day = %v %v", first.Content["date"], timeLabels(first.Content))
	}
	// A past or far date falls back to today's strip; a taken step carries a message.
	if far := render(map[string]string{"service": "cut", "date": "2020-01-01", "step": "taken"}); far.Content["problem"] != slotProblems[stepTaken] || far.Content["date"] != "2027-01-01" {
		t.Errorf("past date: %v %v", far.Content["problem"], far.Content["date"])
	}
	// Two services and a test rule.
	seed(t, e, `INSERT INTO sbk_services (service_id, name, duration_minutes) VALUES ('patch', 'Patch test', 30)`)
	seed(t, e, `UPDATE sbk_services SET requires_service_id = 'patch' WHERE service_id = 'colour'`)
	two := render(map[string]string{"service": "colour,cut", "date": "2027-01-15"})
	lines := two.Content["services"].([]map[string]any)
	if len(lines) != 2 || lines[0]["minutes_text"] != "1 h 30" || lines[1]["remove_href"] != "/appointments?date=2027-01-15&service=colour" ||
		two.Content["rule_note"] == nil {
		t.Errorf("two services = %+v note %v", lines, two.Content["rule_note"])
	}
	if add := two.Content["add"].([]map[string]any); len(add) != 1 || add[0]["name"] != "Patch test" {
		t.Errorf("add = %+v", add)
	}
	// A slug names a service too; the form carries the id.
	seed(t, e, `UPDATE sbk_services SET slug = 'root-colour' WHERE service_id = 'colour'`)
	if bySlug := render(map[string]string{"service": "root-colour"}); bySlug.Type != "sbk_slots" || bySlug.Content["service_ids"].([]string)[0] != "colour" {
		t.Errorf("by slug: %s %+v", bySlug.Type, bySlug.Content["service_ids"])
	}
	// A service that is not in the menu sends the client back to the list.
	if gone := render(map[string]string{"service": "nope"}); gone.Content["choose"] == nil || gone.Content["problem"] == nil {
		t.Errorf("unknown service: %+v", gone.Content)
	}
}
