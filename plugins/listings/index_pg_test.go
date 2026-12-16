package main

import (
	"testing"
)

// priceCols reads the price columns of one row.
func priceCols(t *testing.T, e *pgEnvT, id string) (price int64, prev, changed, updatedBefore2021 bool, prevVal int64) {
	t.Helper()
	price = count(t, e, `SELECT COALESCE(price_minor, -1) FROM lst_entries WHERE entity_id = $1`, id)
	prev = count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = $1 AND previous_price_minor IS NOT NULL`, id) == 1
	changed = count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = $1 AND price_changed_at IS NOT NULL`, id) == 1
	prevVal = count(t, e, `SELECT COALESCE(previous_price_minor, -1) FROM lst_entries WHERE entity_id = $1`, id)
	updatedBefore2021 = count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = $1 AND updated_at < '2021-01-01'`, id) == 1
	return
}

func upsertOne(t *testing.T, price *int64, name string) {
	t.Helper()
	r := entryRow{EntityID: "e1", SchemaSlug: "listing", Name: name, PriceMinor: price, LocationPrecision: "area",
		Facets: map[string]any{"a": 1}}
	if err := upsertRows([]entryRow{r}); err != nil {
		t.Fatal(err)
	}
}

// TestPGPriceHistoryRule pins the price change rule (A3): previous_price_minor
// and price_changed_at change only when the stored and the new price are both
// set and differ.
func TestPGPriceHistoryRule(t *testing.T) {
	e := openPG(t)

	upsertOne(t, i64(42500000), "One")
	if price, prev, changed, _, _ := priceCols(t, e, "e1"); price != 42500000 || prev || changed {
		t.Fatalf("insert: price %d prev %v changed %v", price, prev, changed)
	}
	upsertOne(t, i64(42500000), "One")
	if _, prev, changed, _, _ := priceCols(t, e, "e1"); prev || changed {
		t.Fatalf("same price re-upsert: prev %v changed %v", prev, changed)
	}
	upsertOne(t, i64(42500000), "Renamed")
	if _, prev, changed, _, _ := priceCols(t, e, "e1"); prev || changed {
		t.Fatalf("name-only edit: prev %v changed %v", prev, changed)
	}

	upsertOne(t, i64(41000000), "Renamed")
	if price, prev, changed, _, pv := priceCols(t, e, "e1"); price != 41000000 || !prev || !changed || pv != 42500000 {
		t.Fatalf("drop: price %d prev %v(%d) changed %v", price, prev, pv, changed)
	}
	// Age the change stamp: a re-upsert of the same price must not touch it.
	seed(t, e, `UPDATE lst_entries SET price_changed_at = '2020-06-01', updated_at = '2020-06-01', listed_at = '2020-01-01' WHERE entity_id = 'e1'`)
	upsertOne(t, i64(41000000), "Renamed")
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE price_changed_at = '2020-06-01'`); n != 1 {
		t.Fatal("same price re-upsert moved price_changed_at")
	}
	if _, _, _, stale, _ := priceCols(t, e, "e1"); stale {
		t.Error("updated_at did not advance on re-upsert")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE listed_at = '2020-01-01'`); n != 1 {
		t.Error("listed_at changed on upsert")
	}

	upsertOne(t, i64(43000000), "Renamed")
	if price, _, _, _, pv := priceCols(t, e, "e1"); price != 43000000 || pv != 41000000 {
		t.Fatalf("rise: price %d previous %d", price, pv)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE price_changed_at > '2021-01-01'`); n != 1 {
		t.Error("price_changed_at not set on a change")
	}

	upsertOne(t, nil, "Renamed")
	if price, prev, _, _, pv := priceCols(t, e, "e1"); price != -1 || !prev || pv != 41000000 {
		t.Fatalf("price removed: price %d prev %v(%d)", price, prev, pv)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'e1' AND price_minor IS NULL`); n != 1 {
		t.Error("price not cleared")
	}
	// Back from NULL to a price: no comparison, history kept.
	upsertOne(t, i64(44000000), "Renamed")
	if _, _, _, _, pv := priceCols(t, e, "e1"); pv != 41000000 {
		t.Fatalf("previous after NULL -> price = %d", pv)
	}
}

func TestPGUpsertBatchAndDelete(t *testing.T) {
	e := openPG(t)
	var rows []entryRow
	for _, id := range []string{"a", "b", "c"} {
		rows = append(rows, rowFor(entityDTO{ID: id, SchemaSlug: "listing", Attributes: map[string]any{"price": 10.0, "area": []any{"x"}}}, defaultSettings()))
	}
	if err := upsertRows(rows); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE published AND price_minor = 1000 AND area_id = 'x'`); n != 3 {
		t.Fatalf("%d rows, want 3", n)
	}
	if err := deleteRow("b"); err != nil {
		t.Fatal(err)
	}
	if err := deleteRow("missing"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries`); n != 2 {
		t.Fatalf("%d rows, want 2", n)
	}
}

// TestPGOlderVersionChangesNothing pins the race rule: a write that carries an
// older entity version (a page read before a newer hook write) changes no
// column, and an equal version still applies (idempotent re-upsert).
func TestPGOlderVersionChangesNothing(t *testing.T) {
	e := openPG(t)
	write := func(version int, price int64, name string) {
		t.Helper()
		r := entryRow{EntityID: "e1", SchemaSlug: "listing", Name: name, PriceMinor: &price, LocationPrecision: "area", Version: version}
		if err := upsertRows([]entryRow{r}); err != nil {
			t.Fatal(err)
		}
	}
	write(2, 42500000, "Old")
	write(3, 40000000, "New")
	write(2, 42500000, "Old") // the stale page lands after the hook write
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE price_minor = 40000000 AND previous_price_minor = 42500000 AND name = 'New' AND version = 3`); n != 1 {
		t.Fatal("an older version overwrote the newer row")
	}
	write(3, 40000000, "New")
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE price_minor = 40000000 AND previous_price_minor = 42500000 AND version = 3`); n != 1 {
		t.Fatal("an equal version re-upsert changed the price history")
	}
}

// TestPGPathAndPhoto: the path and photo columns are written, and an older
// version leaves them alone.
func TestPGPathAndPhoto(t *testing.T) {
	e := openPG(t)
	write := func(version int, path, photo string) {
		t.Helper()
		r := entryRow{EntityID: "e1", SchemaSlug: "listing", Name: "n", LocationPrecision: "area", Version: version, Path: path, Photo: photo}
		if err := upsertRows([]entryRow{r}); err != nil {
			t.Fatal(err)
		}
	}
	write(2, "/entries/orchard-row", "/media/a.jpg")
	write(1, "/old", "")
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE path = '/entries/orchard-row' AND photo = '/media/a.jpg'`); n != 1 {
		t.Fatal("path and photo not stored, or overwritten by an older version")
	}
	write(3, "/entries/new", "")
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE path = '/entries/new' AND photo = ''`); n != 1 {
		t.Fatal("a newer version did not replace path and photo")
	}
}

func TestPGUpsertKeepsAddressHash(t *testing.T) {
	e := openPG(t)
	attrs := map[string]any{"address_line": "1 High St", "town": "Oxford"}
	if err := upsertRows([]entryRow{rowFor(entityDTO{ID: "h1", SchemaSlug: "listing", Version: 1, Attributes: attrs}, defaultSettings())}); err != nil {
		t.Fatal(err)
	}
	want := addressHash("1 high st, oxford")
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'h1' AND address_hash = '`+want+`'`); n != 1 {
		t.Fatalf("address_hash not stored (%d rows)", n)
	}
	attrs["address_line"] = "2 High St"
	if err := upsertRows([]entryRow{rowFor(entityDTO{ID: "h1", SchemaSlug: "listing", Version: 2, Attributes: attrs}, defaultSettings())}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'h1' AND address_hash = '`+addressHash("2 high st, oxford")+`'`); n != 1 {
		t.Fatal("address_hash not updated")
	}
}

// TestPGStatusHistoryRule: a status change records the old status and the
// time; a re-upsert with the same status leaves both alone.
func TestPGStatusHistoryRule(t *testing.T) {
	e := openPG(t)
	up := func(status string) {
		t.Helper()
		r := entryRow{EntityID: "s1", SchemaSlug: "listing", Name: "S", Status: status, LocationPrecision: "area", Facets: map[string]any{}}
		if err := upsertRows([]entryRow{r}); err != nil {
			t.Fatal(err)
		}
	}
	up("for_sale")
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 's1' AND previous_status IS NULL AND status_changed_at IS NULL`); n != 1 {
		t.Fatal("insert set status history")
	}
	up("sold")
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 's1' AND previous_status = 'for_sale' AND status_changed_at IS NOT NULL`); n != 1 {
		t.Fatal("status change not recorded")
	}
	seed(t, e, `UPDATE lst_entries SET status_changed_at = '2020-06-01' WHERE entity_id = 's1'`)
	up("sold")
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 's1' AND previous_status = 'for_sale' AND status_changed_at = '2020-06-01'`); n != 1 {
		t.Fatal("same-status upsert moved the history")
	}
}

// TestPGUpsertKeepsRatings: rating_avg, rating_count and claimed belong to
// other writers; a re-upsert replaces refs and search_text and leaves them.
func TestPGUpsertKeepsRatings(t *testing.T) {
	e := openPG(t)
	up := func(version int, refs []string, text string) {
		t.Helper()
		r := entryRow{EntityID: "l1", SchemaSlug: "listing", Name: "L", Version: version, LocationPrecision: "area",
			Facets: map[string]any{}, Refs: refs, Ancestors: []string{"p1"}, SearchText: text,
			LD: &entryLD{Type: "Thing"}}
		if err := upsertRows([]entryRow{r}); err != nil {
			t.Fatal(err)
		}
	}
	up(1, []string{"c1"}, "one")
	seed(t, e, `UPDATE lst_entries SET rating_avg = 4.3, rating_count = 21, claimed = true WHERE entity_id = 'l1'`)
	up(2, []string{"c2", "c3"}, "two")
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'l1' AND rating_avg = 4.3 AND rating_count = 21 AND claimed`); n != 1 {
		t.Fatal("re-upsert reset the rating columns or claimed")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'l1' AND refs = ARRAY['c2','c3'] AND ancestors = ARRAY['p1'] AND search_text = 'two' AND ld->>'type' = 'Thing'`); n != 1 {
		t.Fatal("refs, ancestors, search_text or ld not updated")
	}
	// A nil row (no refs) stores the defaults, not NULL.
	if err := upsertRows([]entryRow{{EntityID: "l2", SchemaSlug: "listing", Name: "L2", Version: 1, LocationPrecision: "area", Facets: map[string]any{}}}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM lst_entries WHERE entity_id = 'l2' AND refs = '{}' AND ancestors = '{}' AND search_text = '' AND ld IS NULL AND rating_avg IS NULL AND rating_count = 0 AND NOT claimed`); n != 1 {
		t.Fatal("defaults not stored for an entry without refs")
	}
}
