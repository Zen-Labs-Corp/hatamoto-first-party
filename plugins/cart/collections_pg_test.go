package main

import (
	"testing"
)

// writeMembers stores a finished walk of slug, as refreshMembers does.
func writeMembers(slug, items string) error {
	var gens map[string]int64
	if err := dbJSON(sqlMembersBegin, &gens, `["`+slug+`"]`); err != nil {
		return err
	}
	return dbExec(sqlMembersUpsert, slug, items, stamp(now()), gens[slug])
}

func TestPGCollectionsStore(t *testing.T) {
	e := openPG(t)
	ins := `INSERT INTO collections (slug, title, kind, created_at, updated_at) VALUES ($1, 'T', 'rules', now(), now())`
	seed(t, e, ins, "knit")

	c, ok, err := collectionBySlug("knit")
	if err != nil || !ok || c.Title != "T" || c.Match != matchAll || c.Sort != sortNew || c.Published || c.UpdatedAt == "" {
		t.Fatalf("read back: %+v %v %v", c, ok, err)
	}
	if _, ok, err := collectionBySlug("other"); err != nil || ok {
		t.Errorf("unknown slug: %v %v", ok, err)
	}
	all, err := readCollections(true)
	if err != nil || len(all) != 1 || all[0].Slug != slugAll {
		t.Errorf("published list = %+v %v", all, err)
	}
	if all, _ = readCollections(false); len(all) != 2 {
		t.Errorf("full list = %d", len(all))
	}

	if err := writeMembers("knit", `[{"id":"p1","at":1,"price":5,"name":"a","opts":[null,null,null],"sale":false,"keys":[""],"cont":[]}]`); err != nil {
		t.Fatal(err)
	}
	if err := writeMembers("knit", `[]`); err != nil {
		t.Fatalf("upsert twice: %v", err)
	}
	items, fresh, ok, err := readMembersRaw("knit")
	if err != nil || !ok || len(items) != 0 {
		t.Fatalf("members: %v %v %v", items, ok, err)
	}
	_ = fresh
}

func TestPGCollectionsConstraints(t *testing.T) {
	e := openPG(t)
	ins := `INSERT INTO collections (slug, title, kind, created_at, updated_at) VALUES ($1, 'T', 'rules', now(), now())`
	seed(t, e, ins, "knit")
	for _, slug := range []string{"knit", "all", "Bad Slug"} {
		if err := dbExec(ins, slug); err == nil {
			t.Errorf("slug %q accepted", slug)
		}
	}
	if err := dbExec(`INSERT INTO collections (slug, title, kind, created_at, updated_at) VALUES ('x', 'T', 'odd', now(), now())`); err == nil {
		t.Error("kind odd accepted")
	}
}

func TestPGMembersContaining(t *testing.T) {
	e := openPG(t)
	ins := `INSERT INTO collections (slug, title, kind, published, created_at, updated_at) VALUES ($1, 'T', 'rules', $2, now(), now())`
	for slug, published := range map[string]bool{"one": true, "two": true, "draft": false} {
		seed(t, e, ins, slug, published)
	}
	rows := map[string]string{
		"one":   `[{"id":"p1","at":1,"price":5},{"id":"p2","at":2,"price":6}]`,
		"two":   `[{"id":"p1","at":1},{"id":"p3","at":3}]`,
		"draft": `[{"id":"p1","at":1},{"id":"p4","at":4}]`,
		"all":   `[{"id":"p1","at":1},{"id":"p5","at":5}]`,
		"other": `[{"id":"p9","at":9}]`,
	}
	for slug, items := range rows {
		if err := writeMembers(slug, items); err != nil {
			t.Fatal(err)
		}
	}
	got, err := sharedCollectionMembers("p1")
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int{}
	for _, members := range got {
		for _, m := range members {
			ids[m.ID]++
		}
	}
	// Published saved collections only: not the draft, not "all", not an orphan row.
	if len(got) != 2 || ids["p1"] != 2 || ids["p2"] != 1 || ids["p3"] != 1 || ids["p4"] != 0 || ids["p5"] != 0 {
		t.Errorf("shared = %+v", got)
	}
	if got, err = sharedCollectionMembers("p9"); err != nil || len(got) != 0 {
		t.Errorf("orphan = %+v %v", got, err)
	}
	if got, err = sharedCollectionMembers("nobody"); err != nil || len(got) != 0 {
		t.Errorf("nobody = %+v %v", got, err)
	}
}

func TestPGMembersContainingSkipsNonMatchesOfAnyStock(t *testing.T) {
	e := openPG(t)
	ins := `INSERT INTO collections (slug, title, kind, match, rules, published, created_at, updated_at) VALUES ($1, 'T', 'rules', 'any', $2::jsonb, true, now(), now())`
	seed(t, e, ins, "stocked", `[{"field":"in_stock"},{"field":"brand","value":"x"}]`)
	seed(t, e, ins, "plain", `[{"field":"brand","value":"x"}]`)
	for slug, items := range map[string]string{
		"stocked": `[{"id":"p1","at":1,"m":false},{"id":"p2","at":2,"m":true}]`,
		"plain":   `[{"id":"p1","at":1},{"id":"p3","at":3}]`,
	} {
		if err := writeMembers(slug, items); err != nil {
			t.Fatal(err)
		}
	}
	got, err := sharedCollectionMembers("p1")
	if err != nil || len(got) != 1 || len(got[0]) != 2 {
		t.Fatalf("p1 shares only the plain collection: %+v %v", got, err)
	}
	if got, err = sharedCollectionMembers("p2"); err != nil || len(got) != 1 || len(got[0]) != 1 || got[0][0].ID != "p2" {
		t.Errorf("p2 = %+v %v", got, err)
	}
}

func TestPGMembersClaimIsSingleFlight(t *testing.T) {
	openPG(t)
	var res struct {
		Claimed bool `json:"claimed"`
	}
	for i, want := range []bool{true, false, false} {
		if err := dbJSON(sqlMembersClaim, &res, "knit"); err != nil || res.Claimed != want {
			t.Fatalf("claim %d = %v %v, want %v", i, res.Claimed, err, want)
		}
	}
	if _, _, ok, err := readMembersRaw("knit"); err != nil || ok {
		t.Errorf("a placeholder read as a row: %v %v", ok, err)
	}
	if counts, err := memberCounts(); err != nil || len(counts) != 0 {
		t.Errorf("a placeholder was counted: %v %v", counts, err)
	}
	if err := dbJSON(sqlMembersFreshList, &[]string{}, stamp(now().Add(-membersMaxAge))); err != nil {
		t.Fatal(err)
	}
	if err := dbExec(sqlMembersUpsert, "knit", `[]`, stamp(now()), int64(0)); err != nil {
		t.Fatal(err)
	}
	if _, fresh, ok, err := readMembersRaw("knit"); err != nil || !ok || !fresh {
		t.Errorf("walked row: ok %v fresh %v %v", ok, fresh, err)
	}
	var fresh []string
	if err := dbJSON(sqlMembersFreshList, &fresh, stamp(now().Add(-membersMaxAge))); err != nil || len(fresh) != 1 {
		t.Errorf("fresh list = %v %v", fresh, err)
	}
}

func TestPGStaleMarkDuringWalkSurvives(t *testing.T) {
	openPG(t)
	// The walk begins, a product changes, the walk ends.
	arg := `["knit","fresh"]`
	var gens map[string]int64
	if err := dbJSON(sqlMembersBegin, &gens, arg); err != nil {
		t.Fatal(err)
	}
	if err := markCollectionsStale(); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"knit", "fresh"} {
		if err := dbExec(sqlMembersUpsert, slug, `[]`, stamp(now()), gens[slug]); err != nil {
			t.Fatal(err)
		}
		if _, fresh, ok, err := readMembersRaw(slug); err != nil || !ok || fresh {
			t.Errorf("%s: a stale mark made during the walk was cleared (ok %v fresh %v %v)", slug, ok, fresh, err)
		}
	}
	// A walk that begins after the mark clears it.
	if err := dbJSON(sqlMembersBegin, &gens, arg); err != nil {
		t.Fatal(err)
	}
	if err := dbExec(sqlMembersUpsert, "knit", `[]`, stamp(now()), gens["knit"]); err != nil {
		t.Fatal(err)
	}
	if _, fresh, ok, err := readMembersRaw("knit"); err != nil || !ok || !fresh {
		t.Errorf("a walk begun after the mark left the row stale: ok %v fresh %v %v", ok, fresh, err)
	}
	// Marking a row that is stale already still moves its generation on.
	if err := markCollectionsStale(); err != nil {
		t.Fatal(err)
	}
	if err := markCollectionsStale(); err != nil {
		t.Fatal(err)
	}
	if err := dbJSON(sqlMembersBegin, &gens, arg); err != nil || gens["knit"] != 3 {
		t.Errorf("gens = %v %v", gens, err)
	}
}

func TestPGCollectionUpdateMarksItsCacheStale(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO collections (id, slug, title, kind, created_at, updated_at) VALUES (5, 'knit', 'T', 'rules', now(), '2027-01-01T10:00:00Z')`)
	if err := writeMembers("knit", `[{"id":"p1"}]`); err != nil {
		t.Fatal(err)
	}
	if _, fresh, ok, err := readMembersRaw("knit"); err != nil || !ok || !fresh {
		t.Fatalf("seeded row: ok %v fresh %v %v", ok, fresh, err)
	}
	var res struct {
		Done bool `json:"done"`
	}
	// A save with a stale token changes nothing.
	args := func(was string) []any {
		return []any{5, "knit", "T2", "", "rules", "all", `[]`, `[]`, "new", true, "2027-01-02T10:00:00Z", was}
	}
	if err := dbJSON(sqlCollectionUpdate, &res, args("2026-01-01T00:00:00Z")...); err != nil || res.Done {
		t.Fatalf("stale token saved: %v %v", res.Done, err)
	}
	if _, fresh, _, _ := readMembersRaw("knit"); !fresh {
		t.Error("a refused save made the cache stale")
	}
	if err := dbJSON(sqlCollectionUpdate, &res, args("2027-01-01T10:00:00Z")...); err != nil || !res.Done {
		t.Fatalf("save: %v %v", res.Done, err)
	}
	if _, fresh, ok, err := readMembersRaw("knit"); err != nil || !ok || fresh {
		t.Errorf("after the save the old members are still fresh: ok %v fresh %v %v", ok, fresh, err)
	}
}

func TestPGWalkEndingAfterDeleteLeavesNoRow(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO collections (id, slug, title, kind, created_at, updated_at) VALUES (7, 'gone', 'T', 'rules', now(), now())`)
	var gens map[string]int64
	if err := dbJSON(sqlMembersBegin, &gens, `["gone"]`); err != nil {
		t.Fatal(err)
	}
	if err := dbExec(`DELETE FROM collection_members WHERE slug = 'gone'`); err != nil {
		t.Fatal(err)
	}
	if err := dbExec(sqlMembersUpsert, "gone", `[{"id":"p1"}]`, stamp(now()), gens["gone"]); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := readMembersRaw("gone"); err != nil || ok {
		t.Errorf("an orphan row came back: ok %v %v", ok, err)
	}
}

// readMembersRaw reads the row of slug without the instance cache: ok is false
// without a row, fresh false for a stale or old row.
func readMembersRaw(slug string) (items []memberSummary, fresh, ok bool, err error) {
	row, err := readMembersRow(slug)
	if err != nil || row == nil {
		return nil, false, false, err
	}
	return row.Items, row.Fresh, true, nil
}

func TestMembersVersionPG(t *testing.T) {
	openPG(t)
	version := func() *string {
		t.Helper()
		var v *string
		if err := dbJSON(sqlMembersVersion, &v, "knit"); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if err := dbJSON(sqlMembersClaim, &struct{}{}, "knit"); err != nil {
		t.Fatal(err)
	}
	if v := version(); v != nil {
		t.Fatalf("a placeholder has version %q", *v)
	}
	if err := writeMembers("knit", `[]`); err != nil {
		t.Fatal(err)
	}
	first := version()
	if first == nil || *first == "" {
		t.Fatalf("written row version = %v", first)
	}
	if err := writeMembers("knit", `[]`); err != nil {
		t.Fatal(err)
	}
	second := version()
	if second == nil || *second == *first {
		t.Fatalf("an upsert kept version %v", second)
	}
	if err := markCollectionsStale(); err != nil {
		t.Fatal(err)
	}
	if third := version(); third == nil || *third == *second {
		t.Fatalf("a stale mark kept version %v", third)
	}
}

func TestStockVersionPG(t *testing.T) {
	e := openPG(t)
	version := func() string {
		t.Helper()
		v, err := stockVersion()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	empty := version()
	if version() != empty {
		t.Fatal("no write changed the version")
	}
	seed(t, e, `INSERT INTO stock (product_id, variant_key, on_hand, reserved, updated_at) VALUES ('pv', '', 5, 0, now())`)
	inserted := version()
	if inserted == empty {
		t.Fatal("an insert kept the version")
	}
	seed(t, e, `UPDATE stock SET reserved = reserved + 1`)
	reserved := version()
	if reserved == inserted {
		t.Fatal("a reservation kept the version")
	}
	seed(t, e, `UPDATE stock SET tracked = false`)
	if version() == reserved {
		t.Fatal("a tracked flip kept the version")
	}
}
