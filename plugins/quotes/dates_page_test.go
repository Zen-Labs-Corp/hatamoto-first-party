package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestDatesPageOffMakesNoCalls(t *testing.T) {
	typ := func(types ...string) []sdk.Block {
		var bs []sdk.Block
		for _, ty := range types {
			bs = append(bs, sdk.Block{ID: ty, Type: ty})
		}
		return bs
	}
	cases := map[string]struct {
		path   string
		blocks []sdk.Block
		want   []string
	}{
		"plain page":        {"/about", typ("hero"), nil},
		"dates page":        {datesPath, typ("hero"), []string{sdk.FnSettingsGet}},
		"section on a page": {"/prices", typ(priceGridSection), []string{sdk.FnSettingsGet}},
	}
	for name, c := range cases {
		h := newFakeHost(t)
		p := sdk.PageContext{Path: c.path, Blocks: c.blocks, Query: map[string]string{"date": "2030-03-20"}}
		out, err := pageFilter(p)
		if err != nil || len(out.Blocks) != len(c.blocks) {
			t.Fatalf("%s: blocks = %+v, %v", name, out.Blocks, err)
		}
		for i, b := range out.Blocks {
			if b.Content != nil || b.Type != c.blocks[i].Type {
				t.Errorf("%s: block %d changed: %+v", name, i, b)
			}
		}
		if strings.Join(h.other, ",") != strings.Join(c.want, ",") || len(h.calls) != 0 {
			t.Errorf("%s: host calls = %v, db = %d, want %v", name, h.other, len(h.calls), c.want)
		}
	}
}

func TestCleanDatesQuery(t *testing.T) {
	q := cleanDatesQuery(map[string]string{"month": "2030-13", "date": "2030-02-30", "units": "0", "resource": " hall "})
	if q != (datesQuery{Resource: "hall"}) {
		t.Errorf("bad values = %+v", q)
	}
	q = cleanDatesQuery(map[string]string{"month": "2030-03", "date": "2030-03-20", "units": "10000"})
	if q != (datesQuery{Month: "2030-03", Date: "2030-03-20", Units: 10000}) {
		t.Errorf("good values = %+v", q)
	}
	if q := cleanDatesQuery(map[string]string{"date": "2030-06-12"}); q != (datesQuery{Month: "2030-06", Date: "2030-06-12"}) {
		t.Errorf("date without month = %+v", q)
	}
	if q := cleanDatesQuery(map[string]string{"month": "2030-04", "date": "2030-06-12"}); q.Month != "2030-04" {
		t.Errorf("explicit month = %q", q.Month)
	}
	if q := cleanDatesQuery(map[string]string{"units": "10001"}); q.Units != 0 {
		t.Errorf("units = %d", q.Units)
	}
}

func TestSectionsStateAsText(t *testing.T) {
	cal := renderSection(t, calendarSection, map[string]any{"calendars": []any{map[string]any{
		"name": "Hall", "title": "March 2030", "prev": "", "next": "/dates?month=2030-04&resource=hall",
		"weeks": []any{[]any{
			map[string]any{"day": 0}, map[string]any{"day": 5, "date": "2030-03-05", "state": "held", "link": "/enquire?date=2030-03-05"},
			map[string]any{"day": 6, "state": "booked"}, map[string]any{"day": 7, "state": "closed"},
			map[string]any{"day": 8, "state": "free", "price": "£1,000"},
		}}}}})
	for _, want := range []string{"hm-quotes-cal-held", "hm-quotes-cal-booked", "hm-quotes-cal-closed", "hm-quotes-cal-free",
		"<small>Held</small>", "<small>Booked</small>", "<small>Closed</small>", "<small>Free</small>", "£1,000", "Later month"} {
		if !strings.Contains(cal, want) {
			t.Errorf("calendar lacks %q", want)
		}
	}
	check := renderSection(t, dateCheckSection, map[string]any{"action": "/dates", "date": "2030-03-20", "searched": true, "day_label": "Wednesday",
		"rows": []any{map[string]any{"name": "Hall", "state": "free", "fits": true, "price": "£1,000", "note": "Up to 120 People.", "enquire_url": "/enquire?date=2030-03-20"}}})
	for _, want := range []string{`action="/dates"`, `method="get"`, "hm-quotes-result--yes", "Free", "Enquire about this date"} {
		if !strings.Contains(check, want) {
			t.Errorf("check lacks %q", want)
		}
	}
	if got := renderSection(t, priceGridSection, map[string]any{"hidden": true}); strings.Contains(got, "<section") {
		t.Errorf("hidden grid renders: %q", got)
	}
	if got := renderSection(t, priceGridSection, map[string]any{"empty": true, "groups": []any{}, "resources": []any{}}); !strings.Contains(got, "Prices are not published yet. Ask us for a quote.") {
		t.Errorf("empty grid lacks the message: %q", got)
	}
}

// ISC-10 and ISC-9: the sections built from a database with a named hold show
// the state and the date price, and never the customer.
func TestPGDatesPageSections(t *testing.T) {
	e := openPG(t)
	e.settings = `{"resource_type":"room","currency":"GBP"}`
	seedResources(t, e)
	seedFixtureBook(t, e)
	setSiteNow(t, "2030-03-01")
	reqs := seedRequests(t, e, 1)
	seed(t, e, `UPDATE requests SET message = 'Priya wants the hall for her party', service = 'Birthday' WHERE id = $1`, reqs[0])
	seed(t, e, `INSERT INTO dates (resource, date, state, request_id, expires_at) VALUES ('hall', '2030-03-20', 'held', $1, now() + interval '2 days')`, reqs[0])
	seed(t, e, `INSERT INTO dates (resource, date, state, parent_id) VALUES ('lawn', '2030-03-20', 'covered', (SELECT id FROM dates)), ('bar', '2030-03-20', 'covered', (SELECT id FROM dates))`)

	run := func(path string, query map[string]string, blocks ...sdk.Block) sdk.PageContext {
		out, err := pageFilter(sdk.PageContext{Path: path, Query: query, Blocks: blocks})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	render := func(p sdk.PageContext) string {
		var sb strings.Builder
		for _, b := range p.Blocks {
			if isDateSection(b.Type) {
				sb.WriteString(renderSection(t, b.Type, b.Content))
			}
		}
		return sb.String()
	}

	// /dates without a section: the date check and the calendars are added.
	p := run(datesPath, map[string]string{"date": "2030-03-22", "units": "30", "month": "2030-03"})
	if len(p.Blocks) != 2 || p.Blocks[0].Type != dateCheckSection || p.Blocks[1].Type != calendarSection {
		t.Fatalf("blocks = %+v", p.Blocks)
	}
	out := render(p)
	for _, want := range []string{"Hall", "Lawn", "£2,000", "Enquire about this date", "March 2030", "hm-quotes-cal-held", "Too small"} {
		if !strings.Contains(out, want) {
			t.Errorf("/dates output lacks %q", want)
		}
	}
	// The hold on the 20th: held for the hall and for the two it covers.
	held := run(datesPath, map[string]string{"date": "2030-03-20", "month": "2030-03"})
	if out := render(held); !strings.Contains(out, "Held for someone else") {
		t.Error("held day is not shown as held")
	}
	// A section placed on another page, scoped by its variant.
	grid := run("/prices", nil, sdk.Block{ID: "g", Type: priceGridSection, Fields: map[string]any{"variant": "hall"}})
	gout := render(grid)
	if !strings.Contains(gout, "£1,000") || !strings.Contains(gout, "Peak copy") || strings.Contains(gout, "Lawn") {
		t.Errorf("price grid = %.400s", gout)
	}
	for _, o := range []string{out, render(held), gout} {
		for _, banned := range []string{"Priya", "party", "Birthday", "priya@example.com"} {
			if strings.Contains(o, banned) {
				t.Errorf("public page holds %q", banned)
			}
		}
	}
}

func TestDatesPageNeverRefreshesTheCache(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"resource_type":"room","currency":"GBP"}`
	h.answer = func(c call) (string, error) {
		if c.sql == loadResourcesSQL {
			return `[]`, nil
		}
		return "null", nil
	}
	p := sdk.PageContext{Path: datesPath, Blocks: []sdk.Block{{ID: "h", Type: "hero"}}}
	if _, err := pageFilter(p); err != nil {
		t.Fatal(err)
	}
	for _, fn := range h.other {
		if fn == sdk.FnEntitiesList {
			t.Fatalf("a public render listed entities: %v", h.other)
		}
	}
	for _, c := range h.calls {
		if c.sql == resourcesRefreshedSQL || strings.Contains(c.sql, "INSERT INTO resources_cache") {
			t.Errorf("a public render touched the cache refresh: %s", c.sql)
		}
	}
}
