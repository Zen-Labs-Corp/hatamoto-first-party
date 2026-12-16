package main

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// builderFixture indexes twelve entries. Names are the entity ids.
//
//	id  schema   status       market price   area contact type   featured
//	l1  listing  available    sale   400000  A1   C1      house  yes
//	l2  listing  available    sale   380000  A1   C1      house
//	l3  listing  under_offer  sale   450000  A2   C2      house
//	l4  listing  available    sale   410000  A2   C2      flat   yes
//	l5  listing  available    rent   2000    A1   C1      flat
//	l6  listing  sold         sale   400000  A1   C1      house
//	l7  listing  let          rent   1800    A2   C2      flat
//	l8  listing  withdrawn    sale   400000  -    -       house
//	l9  listing  available    sale   600000  A1   -       house
//	l10 listing  available    sale   none    -    -       house
//	l11 article  available    sale   400000  A1   C1      house  yes
//	l12 listing  sold         rent   2100    A1   C2      flat
func builderFixture(t *testing.T) *pgEnvT {
	t.Helper()
	e := openPG(t)
	type row struct {
		id, schema, status, market string
		price                      int64 // whole units, 0 = none
		area, contact, kind        string
		featured                   bool
	}
	rows := []row{
		{"l1", "listing", "available", "sale", 400000, "A1", "C1", "house", true},
		{"l2", "listing", "available", "sale", 380000, "A1", "C1", "house", false},
		{"l3", "listing", "under_offer", "sale", 450000, "A2", "C2", "house", false},
		{"l4", "listing", "available", "sale", 410000, "A2", "C2", "flat", true},
		{"l5", "listing", "available", "rent", 2000, "A1", "C1", "flat", false},
		{"l6", "listing", "sold", "sale", 400000, "A1", "C1", "house", false},
		{"l7", "listing", "let", "rent", 1800, "A2", "C2", "flat", false},
		{"l8", "listing", "withdrawn", "sale", 400000, "", "", "house", false},
		{"l9", "listing", "available", "sale", 600000, "A1", "", "house", false},
		{"l10", "listing", "available", "sale", 0, "", "", "house", false},
		{"l11", "article", "available", "sale", 400000, "A1", "C1", "house", true},
		{"l12", "listing", "sold", "rent", 2100, "A1", "C2", "flat", false},
	}
	for i, r := range rows {
		var price any
		if r.price > 0 {
			price = r.price * 100
		}
		seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status, market, price_minor, currency, featured, area_id, contact_id,
 facets, name, path, listed_at) VALUES ($1, $2, $3, $4, $5, 'GBP', $6, NULLIF($7, ''), NULLIF($8, ''), jsonb_build_object('property_type', $9::text),
 $1, '/x/' || $1, now() - ($10 || ' hours')::interval)`,
			r.id, r.schema, r.status, r.market, price, r.featured, r.area, r.contact, r.kind, fmt.Sprint(i+1))
	}
	seed(t, e, `UPDATE lst_entries SET status_changed_at = now() - interval '2 days' WHERE entity_id = 'l6'`)
	seed(t, e, `UPDATE lst_entries SET status_changed_at = now() - interval '1 day' WHERE entity_id = 'l7'`)
	return e
}

// builderIDs asks one source and returns the item titles (the entity ids).
func builderIDs(t *testing.T, entityID, source string, params map[string]any) []string {
	t.Helper()
	got := askBuilder(t, sdk.BuilderDataRequest{EntityID: entityID,
		Requests: []sdk.BuilderDataQuery{{ID: "q", Source: "ext.listings." + source, Params: params}}})
	if len(got.Results) != 1 {
		t.Fatalf("%s: results = %+v", source, got.Results)
	}
	ids := []string{}
	for _, it := range got.Results[0].Items {
		ids = append(ids, it.Title)
	}
	return ids
}

func wantIDs(t *testing.T, label string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: ids = %v, want %v", label, got, want)
	}
}

func TestPGBuilderLatest(t *testing.T) {
	builderFixture(t)
	wantIDs(t, "all", builderIDs(t, "", "latest", map[string]any{"limit": 48.0}), "l1", "l2", "l3", "l4", "l5", "l9", "l10")
	wantIDs(t, "limit 3", builderIDs(t, "", "latest", map[string]any{"limit": "3"}), "l1", "l2", "l3")
	wantIDs(t, "default limit 6", builderIDs(t, "", "latest", nil), "l1", "l2", "l3", "l4", "l5", "l9")
	wantIDs(t, "market", builderIDs(t, "", "latest", map[string]any{"market": "rent"}), "l5")
}

func TestPGBuilderFilterAttr(t *testing.T) {
	builderFixture(t)
	wantIDs(t, "flats", builderIDs(t, "", "latest", map[string]any{"filter_attr": "property_type", "filter_value": "flat"}), "l4", "l5")
	wantIDs(t, "no value", builderIDs(t, "", "featured", map[string]any{"filter_attr": "property_type"}), "l1", "l4")
}

func TestPGBuilderFeatured(t *testing.T) {
	builderFixture(t)
	wantIDs(t, "featured", builderIDs(t, "", "featured", nil), "l1", "l4")
	wantIDs(t, "featured flats", builderIDs(t, "", "featured", map[string]any{"filter_attr": "property_type", "filter_value": "flat"}), "l4")
}

func TestPGBuilderByContact(t *testing.T) {
	builderFixture(t)
	wantIDs(t, "C1 from the entity id", builderIDs(t, "C1", "by_contact", nil), "l1", "l2", "l5")
	wantIDs(t, "C2", builderIDs(t, "", "by_contact", map[string]any{"entry": "C2"}), "l3", "l4")
	wantIDs(t, "no entry", builderIDs(t, "", "by_contact", nil))
}

func TestPGBuilderByArea(t *testing.T) {
	builderFixture(t)
	wantIDs(t, "A2 param wins", builderIDs(t, "A1", "by_area", map[string]any{"entry": "A2"}), "l3", "l4")
	wantIDs(t, "A1 from the entity id", builderIDs(t, "A1", "by_area", nil), "l1", "l2", "l5", "l9")
}

func TestPGBuilderArchived(t *testing.T) {
	builderFixture(t)
	wantIDs(t, "archived", builderIDs(t, "", "archived", nil), "l12", "l7", "l6")
	wantIDs(t, "rent", builderIDs(t, "", "archived", map[string]any{"market": "rent"}), "l12", "l7")
	wantIDs(t, "limit 1", builderIDs(t, "", "archived", map[string]any{"limit": 1.0}), "l12")
}

func TestPGBuilderSimilar(t *testing.T) {
	builderFixture(t)
	wantIDs(t, "same type", builderIDs(t, "l1", "similar", map[string]any{"type_attr": "property_type"}), "l2", "l3")
	wantIDs(t, "any type, same area first", builderIDs(t, "", "similar", map[string]any{"entry": "l1"}), "l2", "l4", "l3")
	wantIDs(t, "no price", builderIDs(t, "l10", "similar", nil))
	wantIDs(t, "unknown entry", builderIDs(t, "nope", "similar", nil))
	wantIDs(t, "rent market", builderIDs(t, "l5", "similar", nil))
	wantIDs(t, "market param narrows", builderIDs(t, "l1", "similar", map[string]any{"market": "rent"}))
}

// payRow runs against the real table: it reads the price qualifier of a
// visible entry and nothing for a hidden or unknown one.
func TestPGPayRow(t *testing.T) {
	builderFixture(t)
	s := defaultSettings()
	e, ok := payRow("l1", s)
	if !ok || e.PriceMinor == nil || *e.PriceMinor != 40000000 || e.onRequest() {
		t.Errorf("l1 = %+v %v", e, ok)
	}
	if _, ok := payRow("l8", s); ok {
		t.Error("a withdrawn entry must not be read")
	}
	if _, ok := payRow("zz", s); ok {
		t.Error("an unknown entry must not be read")
	}
}

func TestPGBuilderByRef(t *testing.T) {
	e := builderFixture(t)
	// l1 is in category c1 (child of c0) and area A1; l2 in c1; l3 in c2 (child of c0); l4 in c0.
	seed(t, e, `UPDATE lst_entries SET refs = '{A1,c1}', ancestors = '{c0}' WHERE entity_id = 'l1'`)
	seed(t, e, `UPDATE lst_entries SET refs = '{A1,c1}', ancestors = '{c0}' WHERE entity_id = 'l2'`)
	seed(t, e, `UPDATE lst_entries SET refs = '{A2,c2}', ancestors = '{c0}' WHERE entity_id = 'l3'`)
	seed(t, e, `UPDATE lst_entries SET refs = '{A2,c0}' WHERE entity_id = 'l4'`)
	seed(t, e, `UPDATE lst_entries SET refs = '{c1}' WHERE entity_id = 'l6'`) // archived: never listed
	wantIDs(t, "descendants", builderIDs(t, "", "by_ref", map[string]any{"entry": "c0"}), "l1", "l2", "l3", "l4")
	wantIDs(t, "no descendants", builderIDs(t, "", "by_ref", map[string]any{"entry": "c0", "descendants": "0"}), "l4")
	wantIDs(t, "leaf", builderIDs(t, "", "by_ref", map[string]any{"entry": "c1", "attr": "categories"}), "l1", "l2")
	wantIDs(t, "entry from the page", builderIDs(t, "c2", "by_ref", nil), "l3")
	wantIDs(t, "limit", builderIDs(t, "", "by_ref", map[string]any{"entry": "c0", "limit": 2.0}), "l1", "l2")
	wantIDs(t, "market", builderIDs(t, "", "by_ref", map[string]any{"entry": "A1", "market": "rent"}))
	wantIDs(t, "area attr", builderIDs(t, "", "by_ref", map[string]any{"entry": "A2", "attr": "area"}), "l3", "l4")
	wantIDs(t, "wrong attr", builderIDs(t, "", "by_ref", map[string]any{"entry": "c0", "attr": "price"}))
	wantIDs(t, "no entry", builderIDs(t, "", "by_ref", nil))
	wantIDs(t, "placed_first without placements changes nothing", builderIDs(t, "", "by_ref", map[string]any{"entry": "c0", "placed_first": "1"}), "l1", "l2", "l3", "l4")
	for _, it := range askBuilder(t, sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "q", Source: "ext.listings.by_ref", Params: map[string]any{"entry": "c0", "placed_first": true}}}}).Results[0].Items {
		if _, ok := it.Attrs["placement"]; ok {
			t.Error("placement attr without a placement source")
		}
	}
}

func TestPGBuilderByRefPlacedFirst(t *testing.T) {
	e := builderFixture(t)
	seed(t, e, `UPDATE lst_entries SET refs = '{A1,c1}', ancestors = '{c0}' WHERE entity_id IN ('l1', 'l2')`)
	seed(t, e, `UPDATE lst_entries SET refs = '{A2,c2}', ancestors = '{c0}' WHERE entity_id = 'l3'`)
	seed(t, e, `UPDATE lst_entries SET refs = '{c1}' WHERE entity_id = 'l8'`) // withdrawn: paused
	cat := pgPlan(t, e, 3)
	site := int64(0)
	if err := e.pool.QueryRow(t.Context(), "INSERT INTO "+e.schema+".lst_plans (title, scope_kind, scope_ids, days, price_minor, currency, spots) VALUES ('Front', 'site', '{}', 7, 9900, 'GBP', 2) RETURNING id").Scan(&site); err != nil {
		t.Fatal(err)
	}
	at := now().Add(-time.Hour)
	for _, p := range []struct {
		plan          int64
		scope, entity string
	}{{cat, "c1", "l2"}, {cat, "c1", "l8"}, {cat, "c1", "gone"}, {cat, "c0", "l3"}, {site, "c1", "l1"}} {
		if _, err := takeSlot(p.plan, p.scope, p.entity, nil, true, at, at); err != nil {
			t.Fatal(err)
		}
	}
	// l2 is placed in c1: it comes first, l1 keeps its place after it. The
	// withdrawn l8 and the entry that is not indexed are skipped; the site plan
	// never counts for a by_ref scope.
	wantIDs(t, "placed first", builderIDs(t, "", "by_ref", map[string]any{"entry": "c1"}), "l2", "l1")
	wantIDs(t, "off", builderIDs(t, "", "by_ref", map[string]any{"entry": "c1", "placed_first": "0"}), "l1", "l2")
	// c0 is an ancestor of c1: its own placement does not reach c1, and the
	// c1 placements do not reach c0.
	wantIDs(t, "ancestor scope", builderIDs(t, "", "by_ref", map[string]any{"entry": "c0"}), "l3", "l1", "l2")
	wantIDs(t, "limit", builderIDs(t, "", "by_ref", map[string]any{"entry": "c1", "limit": 1.0}), "l2")
	items := askBuilder(t, sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{{ID: "q", Source: "ext.listings.by_ref", Params: map[string]any{"entry": "c1"}}}}).Results[0].Items
	if items[0].Attrs["placement"] != featuredLabel || items[1].Attrs["placement"] != "" {
		t.Errorf("attrs = %v / %v", items[0].Attrs, items[1].Attrs)
	}
}
