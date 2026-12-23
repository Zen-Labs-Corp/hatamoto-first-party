package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// listSlugs makes entities.list answer the given product slugs on the real-database host.
func (e *pgEnvT) listSlugs(slugs ...string) {
	next := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnEntitiesList {
			return next(fn, args, out)
		}
		var items []string
		for i, s := range slugs {
			items = append(items, fmt.Sprintf(`{"id":"e%d","schema_slug":"product","slug":%q,"name":%q,"status":"draft"}`, i+1, s, s))
		}
		return json.Unmarshal([]byte(`{"items":[`+strings.Join(items, ",")+`]}`), out)
	}
}

func importPost(t *testing.T, in importPart) map[string]any {
	t.Helper()
	resp, err := serve(importRequest("POST", "owner", importBody(t, in), false))
	if err != nil || resp.Status != 200 {
		t.Fatalf("import part %d: %d %v %s", in.Part, resp.Status, err, resp.Body)
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(resp.Body), &m)
	return m
}

func importGet(t *testing.T) map[string]any {
	t.Helper()
	resp, err := serve(importRequest("GET", "owner", "", false))
	if err != nil || resp.Status != 200 {
		t.Fatalf("import state: %d %v %s", resp.Status, err, resp.Body)
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(resp.Body), &m)
	return m
}

func (e *pgEnvT) count(t *testing.T, where string) int {
	t.Helper()
	var n int
	if err := dbJSON("SELECT count(*) FROM import_items WHERE "+where, &n); err != nil {
		t.Fatal(err)
	}
	return n
}

func nextInputs(t *testing.T, m map[string]any) (int, map[string]string) {
	t.Helper()
	next, _ := m["next"].(map[string]any)
	if next == nil {
		t.Fatalf("no next batch: %v", m)
	}
	in := map[string]string{}
	for k, v := range next["inputs"].(map[string]any) {
		in[k] = v.(string)
	}
	return int(next["batch"].(float64)), in
}

func TestPGImportTwoPartsStageAndBatch(t *testing.T) {
	e := openPG(t)
	e.settings = `{"currency":"EUR"}`
	e.listSlugs()
	full := fixturePart(t, "import_shopify.csv", sourceShopify)
	// Cut after the third product group (line 15 starts the fourth).
	cut := 0
	for i, l := range full.Lines {
		if l == 15 {
			cut = i
		}
	}
	p1, p2 := full, full
	p1.Part, p1.Parts, p1.Rows, p1.Lines = 1, 2, full.Rows[:cut], full.Lines[:cut]
	p2.Part, p2.Parts, p2.Rows, p2.Lines = 2, 2, full.Rows[cut:], full.Lines[cut:]

	if m := importGet(t); m["state"] != "none" {
		t.Fatalf("empty state %v", m)
	}
	if m := importPost(t, p1); m["staged"] != float64(2) || m["batches"] != nil {
		t.Fatalf("part 1 %v", m)
	}
	if m := importGet(t); m["state"] != "running" || m["next"] != nil {
		t.Fatalf("before the last part there is nothing to run: %v", m)
	}
	m := importPost(t, p2)
	if m["staged"] != float64(4) || m["batches"] != float64(1) {
		t.Fatalf("part 2 %v", m)
	}
	// Repeating a part stages the same rows.
	if m := importPost(t, p2); m["staged"] != float64(4) {
		t.Fatalf("repeat %v", m)
	}
	if n := e.count(t, "state = 'staged' AND batch = 1"); n != 6 {
		t.Fatalf("%d staged items in batch 1, want 6", n)
	}
	st := importGet(t)
	if st["state"] != "running" || st["total"] != float64(6) || st["applied"] != float64(0) {
		t.Fatalf("state %v", st)
	}
	b, inputs := nextInputs(t, st)
	pl, err := decodeImportPayload(joinPayload(inputs))
	if err != nil || b != 1 || pl.N != 1 || len(pl.E) != 6 || pl.I != testImportID || inputs["status"] != "published" {
		t.Fatalf("inputs: batch %d %v %+v", b, err, pl)
	}
	if pl.E[0].S != "canvas-tote" || pl.E[5].S != "brass-keyring" || pl.E[0].A["price"] != 24.0 {
		t.Fatalf("entries %+v", pl.E[0])
	}
	for k, v := range inputs {
		if k != "status" && len(v) > payloadPartBytes {
			t.Errorf("%s holds %d bytes", k, len(v))
		}
	}
}

func TestPGImportBatchesStayUnderTheCap(t *testing.T) {
	e := openPG(t)
	e.settings = `{"currency":"EUR"}`
	e.listSlugs()
	h := []string{"Handle", "Title", "Body (HTML)", "Variant Price"}
	var rows [][]string
	var lines []int
	body := "<p>" + strings.Repeat("caf\u00e9 <b>&</b> ", 150) + "</p>" // about 2.6 KB, with HTML characters
	for i := 0; i < 90; i++ {
		rows = append(rows, []string{fmt.Sprintf("item-%02d", i), fmt.Sprintf("Item %d", i), body, "3.00"})
		lines = append(lines, i+2)
	}
	m := importPost(t, importPart{Import: testImportID, Part: 1, Parts: 1, Source: sourceShopify, Header: h, Rows: rows, Lines: lines, Total: len(rows)})
	batches := int(m["batches"].(float64))
	if m["staged"] != float64(90) || batches < 4 {
		t.Fatalf("%v", m)
	}
	seen := 0
	for n := 1; n <= batches; n++ {
		var entries []payloadEntry
		if err := dbJSON(sqlImportBatchEntries, &entries, testImportID, n); err != nil {
			t.Fatal(err)
		}
		if _, ok := encodePayloadParts(importPayload{I: testImportID, B: n, N: batches, E: entries}); !ok || len(entries) == 0 {
			t.Errorf("batch %d with %d entries does not fit the run inputs", n, len(entries))
		}
		seen += len(entries)
	}
	if seen != 90 {
		t.Errorf("batches hold %d items, want 90", seen)
	}
}

func TestPGImportNewImportDropsStagedKeepsApplied(t *testing.T) {
	e := openPG(t)
	e.settings = `{"currency":"EUR"}`
	e.listSlugs()
	importPost(t, fixturePart(t, "import_shopify.csv", sourceShopify))
	if _, err := e.pool.Exec(context.Background(), "UPDATE "+e.schema+".import_items SET state = 'applied', product_id = 'e1', applied_at = now() WHERE slug IN ('canvas-tote', 'wool-socks')"); err != nil {
		t.Fatal(err)
	}
	// A second import, a minute later, holds one product, a new one.
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return orig().Add(time.Minute) }
	h := []string{"Handle", "Title", "Variant Price"}
	second := "fedcba9876543210fedcba9876543210"
	importPost(t, importPart{Import: second, Part: 1, Parts: 1, Source: sourceShopify, Header: h,
		Rows: [][]string{{"fresh-item", "Fresh Item", "1.50"}}, Lines: []int{2}, Total: 1})
	if n := e.count(t, "import_id = '"+testImportID+"' AND state = 'staged'"); n != 0 {
		t.Errorf("%d staged rows of the old import remain", n)
	}
	if n := e.count(t, "import_id = '"+testImportID+"' AND state = 'applied'"); n != 2 {
		t.Errorf("%d applied rows kept, want 2", n)
	}
	st := importGet(t)
	if st["state"] != "running" || st["total"] != float64(1) {
		t.Fatalf("the newest import is the state: %v", st)
	}
}

func TestPGImportSlugsStayUniqueAcrossParts(t *testing.T) {
	e := openPG(t)
	e.settings = `{"currency":"EUR"}`
	e.listSlugs()
	h := []string{"ID", "Type", "Name", "Regular price"}
	part := func(n int, id string) importPart {
		return importPart{Import: testImportID, Part: n, Parts: 2, Source: sourceWooCommerce, Header: h,
			Rows: [][]string{{id, "simple", "Wildflower Honey", "8.00"}}, Lines: []int{2}, Total: 2}
	}
	importPost(t, part(1, "1"))
	importPost(t, part(2, "2"))
	if n := e.count(t, "slug IN ('wildflower-honey', 'wildflower-honey-2')"); n != 2 {
		t.Errorf("%d rows, want both slugs staged", n)
	}
}

func TestPGImportRefusesMoreThanTheRowCap(t *testing.T) {
	e := openPG(t)
	e.settings = `{"currency":"EUR"}`
	e.listSlugs()
	h := []string{"Handle", "Title", "Variant Price"}
	mk := func(n, from int) [][]string {
		var rows [][]string
		for i := 0; i < n; i++ {
			rows = append(rows, []string{fmt.Sprintf("h-%d", from+i), "T", "1.00"})
		}
		return rows
	}
	lines := func(n int) []int {
		l := make([]int, n)
		for i := range l {
			l[i] = i + 2
		}
		return l
	}
	importPost(t, importPart{Import: testImportID, Part: 1, Parts: 2, Source: sourceShopify, Header: h, Rows: mk(1500, 0), Lines: lines(1500), Total: 1500})
	resp, _ := serve(importRequest("POST", "owner", importBody(t, importPart{Import: testImportID, Part: 2, Parts: 2, Source: sourceShopify, Header: h,
		Rows: mk(600, 1500), Lines: lines(600), Total: 600}), false))
	if resp.Status != 400 || !strings.Contains(resp.Body, "2000") {
		t.Fatalf("%d %s", resp.Status, resp.Body)
	}
	if n := e.count(t, "true"); n != 1500 {
		t.Errorf("%d rows staged, want 1500", n)
	}
}
