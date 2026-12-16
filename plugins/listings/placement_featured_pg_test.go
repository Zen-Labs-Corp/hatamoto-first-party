package main

import (
	"slices"
	"testing"
	"time"
)

// seedPlacedEntries indexes entries f1..f4 (f4 withdrawn) in scope "cafes" and
// area a1, one site plan and one category plan, and places f1, f2, f4 (cafes)
// and f1 (site).
func seedPlacedEntries(t *testing.T, e *pgEnvT) {
	t.Helper()
	a1 := "a1"
	var rows []entryRow
	for _, id := range []string{"f1", "f2", "f3", "f4"} {
		status := "available"
		if id == "f4" {
			status = "withdrawn"
		}
		rows = append(rows, entryRow{EntityID: id, SchemaSlug: "listing", Status: status, Market: "sale", Currency: "GBP", AreaID: &a1,
			LocationPrecision: "area", Name: "Entry " + id, Version: 1, Path: "/entries/" + id, Refs: []string{"cafes", "a1"},
			Facets: map[string]any{"market": "sale"}})
	}
	if err := upsertRows(rows); err != nil {
		t.Fatal(err)
	}
	cat := pgPlan(t, e, 3)
	var site int64
	if err := e.pool.QueryRow(t.Context(),
		"INSERT INTO "+e.schema+".lst_plans (title, scope_kind, scope_ids, days, price_minor, currency, spots) VALUES ('Front', 'site', '{}', 7, 9900, 'GBP', 2) RETURNING id").Scan(&site); err != nil {
		t.Fatal(err)
	}
	at := now()
	for _, p := range []struct {
		plan          int64
		scope, entity string
	}{{cat, "cafes", "f2"}, {cat, "cafes", "f1"}, {cat, "cafes", "f4"}, {site, "site", "f1"}} {
		if _, err := takeSlot(p.plan, p.scope, p.entity, nil, true, at, at.Add(-time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPGFeaturedCardsAndSiteList(t *testing.T) {
	e := openPG(t)
	seedPlacedEntries(t, e)
	s := loadSettings()
	spec := parseSpec(map[string]any{"fixed": map[string]any{"market": "sale"}}, s)
	q := searchQuery{Vals: map[string]string{}, Page: 1}
	cards := featuredCards("cafes", spec, q, s, false)
	var names []string
	for _, c := range cards {
		names = append(names, c["name"].(string))
		if c["placement"] != featuredLabel {
			t.Errorf("card without label: %v", c)
		}
	}
	// Oldest placement first, the withdrawn entry paused, never more than the cap.
	if !slices.Equal(names, []string{"Entry f2", "Entry f1"}) {
		t.Errorf("cafes cards = %v", names)
	}
	if got := featuredCards("a1", spec, q, s, false); len(got) != 0 {
		t.Errorf("a scope nobody bought shows %d cards", len(got))
	}
	s.Place.FeaturedCap = 1
	if got := featuredCards("cafes", spec, q, s, false); len(got) != 1 {
		t.Errorf("cap 1 gives %d cards", len(got))
	}
	// A placement that ended or has not started shows nothing.
	seed(t, e, `UPDATE lst_placements SET ends_at = $1::timestamptz WHERE scope_id = 'cafes'`, now().Add(-time.Minute))
	if got := featuredCards("cafes", spec, q, loadSettings(), false); len(got) != 0 {
		t.Errorf("ended placements show %d cards", len(got))
	}
	rows, ok := placedSiteRows(loadSettings())
	if !ok || len(rows) != 1 || rows[0].ID != "f1" {
		t.Errorf("site rows = %+v ok=%v", rows, ok)
	}
}

func TestPGPlansDocument(t *testing.T) {
	e := openPG(t)
	seedPlacedEntries(t, e)
	seed(t, e, `INSERT INTO lst_contributors (id, email, email_hash) VALUES (7, 'jo@shop.example.org', 'h7');
INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ('f1', 7, 'manual', 'approved', 1), ('f3', 7, 'manual', 'pending', NULL)`)
	seed(t, e, `UPDATE lst_placements SET contributor_id = 7 WHERE entity_id = 'f1' AND scope_id = 'site'`)
	var held int64
	err := e.pool.QueryRow(t.Context(), "INSERT INTO "+e.schema+".lst_placements (plan_id, scope_id, entity_id, contributor_id, slot, status, hold_until, checkout_url, amount_minor, currency, created_at, updated_at) SELECT id, 'site', 'f2', 7, 2, 'held', $1::timestamptz, 'https://checkout.stripe.com/x', 9900, 'GBP', $2::timestamptz, $2::timestamptz FROM "+e.schema+".lst_plans WHERE scope_kind = 'site' RETURNING id",
		now().Add(10*time.Minute), now()).Scan(&held)
	if err != nil {
		t.Fatal(err)
	}
	var data plansData
	if err := dbJSON(plansSQL, &data, int64(7), stamp(now()), held); err != nil {
		t.Fatal(err)
	}
	if len(data.Plans) != 2 || len(data.Claims) != 1 || data.Claims[0].Entity != "f1" || len(data.Claims[0].Refs) != 2 {
		t.Fatalf("plans=%d claims=%+v", len(data.Plans), data.Claims)
	}
	if len(data.Mine) != 2 || data.Leave == nil || data.Leave.URL != "https://checkout.stripe.com/x" {
		t.Errorf("mine=%d leave=%+v", len(data.Mine), data.Leave)
	}
	for _, pl := range data.Plans {
		if left, _ := pl.scopeLeft(pl.planScopes()[0]); pl.Kind == "site" && left != 0 || pl.Kind == "category" && left != 0 {
			t.Errorf("plan %s left %d, want full (site 2 used, cafes 3 used)", pl.Kind, left)
		}
	}
	// Signed out: no claims, no rows, no leave.
	data = plansData{}
	if err := dbJSON(plansSQL, &data, int64(0), stamp(now()), int64(0)); err != nil {
		t.Fatal(err)
	}
	if len(data.Plans) != 2 || len(data.Claims) != 0 || len(data.Mine) != 0 || data.Leave != nil {
		t.Errorf("signed-out document = %+v", data)
	}
}
