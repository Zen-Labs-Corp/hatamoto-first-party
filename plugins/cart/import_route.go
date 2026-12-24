package main

import (
	"encoding/json"
	"errors"
	"strconv"

	"hatamoto.dev/sdk"
)

const (
	maxImportPart  = 900 << 10 // the page sends parts of at most 880 KiB
	maxImportCols  = 64
	partPositions  = 100000 // item positions of one part: part*partPositions + index
	batchSlack     = 256    // room for the payload envelope and the size estimate
	maxImportItems = maxImportRows
)

// importPart is the body of POST /admin/products/import: whole product groups
// of one CSV, as the page cut them.
type importPart struct {
	Import string       `json:"import"` // 32 hex, made by the page
	Part   int          `json:"part"`
	Parts  int          `json:"parts"`
	Source importSource `json:"source"`
	Header []string     `json:"header"`
	Rows   [][]string   `json:"rows"`
	Lines  []int        `json:"lines"`
	Total  int          `json:"total"` // CSV rows of the whole file
}

// problem names what is wrong with the part, "" when it is fine.
func (in importPart) problem() string {
	switch {
	case !importIDRe.MatchString(in.Import):
		return "bad import id"
	case in.Source != sourceShopify && in.Source != sourceWooCommerce:
		return "bad source"
	case in.Parts < 1 || in.Parts > maxImportRows || in.Part < 1 || in.Part > in.Parts:
		return "bad part"
	case in.Total < 1 || in.Total > maxImportRows || len(in.Rows) > in.Total:
		return "Split the file: at most " + strconv.Itoa(maxImportRows) + " rows per import."
	case len(in.Header) == 0 || len(in.Header) > maxImportCols || len(in.Lines) != len(in.Rows):
		return "bad rows"
	}
	for _, r := range in.Rows {
		if len(r) > maxImportCols {
			return "bad rows"
		}
	}
	return ""
}

// errTooManyProducts is returned when the catalogue is longer than the pages
// listProductSlugs reads: a slug that is missing from a cut list would look new.
var errTooManyProducts = errors.New("too many products to list")

const tooManyProducts = "This shop has more products than an import can check against. Import is not available yet."

// listProductSlugs maps the slug of every product entry, whatever its status,
// to its id. It is one host call per page and reads no table. It fails with
// errTooManyProducts rather than return a list that stops short.
func listProductSlugs() (map[string]string, error) {
	out := map[string]string{}
	cursor := ""
	for page := 0; page < listMaxPages; page++ {
		args := map[string]any{"schema_slug": schemaProduct, "limit": listPageSize}
		if cursor != "" {
			args["cursor"] = cursor
		}
		// Only the id and slug are needed: decoding whole entries (attributes,
		// terms) for every product cost the dry run most of its memory.
		var res struct {
			Items []struct {
				ID         string `json:"id"`
				SchemaSlug string `json:"schema_slug"`
				Slug       string `json:"slug"`
			} `json:"items"`
			NextCursor string `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			return nil, err
		}
		for _, e := range res.Items {
			if (e.SchemaSlug == "" || e.SchemaSlug == schemaProduct) && e.Slug != "" && validProductID(e.ID) {
				out[e.Slug] = e.ID
			}
		}
		if res.NextCursor == "" {
			return out, nil
		}
		cursor = res.NextCursor
	}
	return nil, errTooManyProducts
}

// dryProduct is one product of the dry-run list.
type dryProduct struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Line     int    `json:"line"`
	Options  int    `json:"options"`
	Variants int    `json:"variants"`
	Stock    int    `json:"stock"` // units of the tracked variants
	Price    string `json:"price"`
	Exists   bool   `json:"exists"`
}

func dryList(ps []importProduct, existing map[string]string, cur string) []dryProduct {
	out := make([]dryProduct, len(ps))
	for i, p := range ps {
		d := dryProduct{Slug: p.Slug, Name: p.Name, Line: p.Line, Options: len(p.Options), Variants: len(p.Variants)}
		_, d.Exists = existing[p.Slug]
		for _, v := range p.Variants {
			if v.Tracked {
				d.Stock += v.Qty
			}
		}
		if n, ok := p.Entry["price"].(json.Number); ok {
			d.Price = n.String()
		}
		out[i] = d
	}
	return out
}

const sqlImportTaken = `SELECT COALESCE(jsonb_agg(slug), '[]'::jsonb) FROM import_items
WHERE import_id = $1 AND position / 100000 <> $2::int`

// sqlImportStage stages one part. Part 1 first drops the staged rows of any
// earlier import that this part does not replace; a slug that exists is
// replaced (state staged again), so a repeated part stages the same rows.
const sqlImportStage = `WITH inc AS (
  SELECT * FROM jsonb_to_recordset($4::jsonb) AS x(slug text, name text, entry jsonb, options jsonb, variants jsonb, position int)
), room AS (
  SELECT (SELECT count(*) FROM import_items WHERE import_id = $1 AND slug NOT IN (SELECT slug FROM inc))
       + (SELECT count(*) FROM inc) <= $6::int AS ok
), purge AS (
  DELETE FROM import_items WHERE $2::int = 1 AND state = 'staged' AND import_id <> $1
    AND slug NOT IN (SELECT slug FROM inc) AND (SELECT ok FROM room) RETURNING 1
), ins AS (
  INSERT INTO import_items (slug, import_id, source, batch, position, name, entry, options, variants, state, product_id, created_at, queued_at, applied_at)
  SELECT slug, $1, $3, 0, position, name, entry, options, variants, 'staged', NULL, $5::timestamptz, NULL, NULL FROM inc
  WHERE (SELECT ok FROM room)
  ON CONFLICT (slug) DO UPDATE SET import_id = EXCLUDED.import_id, source = EXCLUDED.source, batch = 0,
    position = EXCLUDED.position, name = EXCLUDED.name, entry = EXCLUDED.entry, options = EXCLUDED.options,
    variants = EXCLUDED.variants, state = 'staged', product_id = NULL, created_at = EXCLUDED.created_at, queued_at = NULL, applied_at = NULL
  RETURNING 1
)
SELECT jsonb_build_object('ok', (SELECT ok FROM room), 'staged', (SELECT count(*) FROM ins), 'purged', (SELECT count(*) FROM purge))`

// sqlImportBatches packs the staged items of the import in position order
// into batches whose encoded size stays under $2 bytes. Size is the compact
// JSON of the payload entry (the text of jsonb adds a space after each
// separator, so it can only overestimate).
const sqlImportBatches = `WITH RECURSIVE items AS (
  SELECT slug, row_number() OVER (ORDER BY position, slug) AS n,
         octet_length(jsonb_build_object('s', slug, 'n', name, 'a', entry)::text) + 1 AS size
  FROM import_items WHERE import_id = $1 AND state = 'staged'
), pack AS (
  SELECT n, slug, 1 AS batch, size AS used FROM items WHERE n = 1
  UNION ALL
  SELECT i.n, i.slug, CASE WHEN p.used + i.size > $2::int THEN p.batch + 1 ELSE p.batch END,
         CASE WHEN p.used + i.size > $2::int THEN i.size ELSE p.used + i.size END
  FROM pack p JOIN items i ON i.n = p.n + 1
), upd AS (
  UPDATE import_items t SET batch = pack.batch FROM pack
  WHERE t.slug = pack.slug AND t.import_id = $1 AND t.state = 'staged' RETURNING 1
)
SELECT jsonb_build_object('items', (SELECT count(*) FROM upd), 'batches', COALESCE((SELECT max(batch) FROM pack), 0))`

// serveImportPost answers POST /admin/products/import (owner). With dry=1 it
// maps the part and lists the products and the skipped rows, and writes
// nothing. Without it the products are staged in import_items; the last part
// also assigns the batches.
func serveImportPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in importPart
	if decodeBodyMax(r, &in, maxImportPart) != "" {
		return failReply(400, "bad request")
	}
	if msg := in.problem(); msg != "" {
		return failReply(400, msg)
	}
	s, err := readSettings()
	if err != nil {
		logStep("import settings", err)
		return unavailable()
	}
	if len(r.Query["dry"]) > 0 && r.Query["dry"][0] == "1" {
		return importDry(in, s.Currency)
	}
	return importCommit(in, s.Currency)
}

// listFailed answers a failed slug listing: 413 when the catalogue is too long.
func listFailed(err error) sdk.HTTPResponse {
	if errors.Is(err, errTooManyProducts) {
		return failReply(413, tooManyProducts)
	}
	logStep("import list", err)
	return unavailable()
}

func importDry(in importPart, cur string) sdk.HTTPResponse {
	freeInstanceMemory()
	ps, skips := mapImport(in.Source, in.Header, in.Rows, in.Lines, cur)
	existing, err := listProductSlugs()
	if err != nil {
		return listFailed(err)
	}
	images := 0
	for _, p := range ps {
		images += p.Images
	}
	if skips == nil {
		skips = []importSkip{}
	}
	return jsonReply(200, map[string]any{"ok": true, "products": dryList(ps, existing, cur), "skipped": skips, "images": images})
}

func importCommit(in importPart, cur string) sdk.HTTPResponse {
	var taken []string
	if err := dbJSON(sqlImportTaken, &taken, in.Import, in.Part); err != nil {
		logStep("import taken", err)
		return unavailable()
	}
	ps, skips := mapImportTaken(in.Source, in.Header, in.Rows, in.Lines, cur, taken)
	type staged struct {
		Slug     string          `json:"slug"`
		Name     string          `json:"name"`
		Entry    map[string]any  `json:"entry"`
		Options  []importOption  `json:"options"`
		Variants []importVariant `json:"variants"`
		Position int             `json:"position"`
	}
	items := make([]staged, len(ps))
	for i, p := range ps {
		items[i] = staged{p.Slug, p.Name, p.Entry, p.Options, p.Variants, in.Part*partPositions + i}
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return unavailable()
	}
	var res struct {
		OK     bool `json:"ok"`
		Staged int  `json:"staged"`
	}
	if err := dbJSON(sqlImportStage, &res, in.Import, in.Part, string(in.Source), string(raw), stamp(now()), maxImportItems); err != nil {
		logStep("import stage", err)
		return unavailable()
	}
	if !res.OK {
		return failReply(400, "Split the file: at most "+strconv.Itoa(maxImportRows)+" rows per import.")
	}
	out := map[string]any{"ok": true, "staged": res.Staged, "skipped": skippedOrEmpty(skips)}
	if in.Part == in.Parts {
		var b struct {
			Items   int `json:"items"`
			Batches int `json:"batches"`
		}
		if err := dbJSON(sqlImportBatches, &b, in.Import, maxBatchPayload-batchSlack); err != nil {
			logStep("import batches", err)
			return unavailable()
		}
		out["batches"] = b.Batches
	}
	return jsonReply(200, out)
}

func skippedOrEmpty(s []importSkip) []importSkip {
	if s == nil {
		return []importSkip{}
	}
	return s
}

// sqlImportState reads the newest import: its counts and its batches. $1 is
// the oldest queued_at that still counts. An item is settled once it is applied,
// dropped, or queued longer ago than that (the owner skipped or dropped it, or
// never published), so one such item does not block the later batches.
const sqlImportState = `WITH cur AS (
  SELECT import_id FROM import_items ORDER BY created_at DESC, position LIMIT 1
), per AS (
  SELECT batch, count(*) AS items, count(*) FILTER (WHERE state IN ('applied', 'dropped') OR (state = 'queued' AND queued_at < $1::timestamptz)) AS applied
  FROM import_items WHERE import_id = (SELECT import_id FROM cur) GROUP BY batch
)
SELECT jsonb_build_object(
  'import', (SELECT import_id FROM cur),
  'total', COALESCE((SELECT sum(items) FROM per), 0),
  'applied', COALESCE((SELECT sum(applied) FROM per), 0),
  'batches', COALESCE((SELECT jsonb_agg(jsonb_build_object('n', batch, 'items', items, 'applied', applied) ORDER BY batch) FROM per WHERE batch > 0), '[]'::jsonb),
  'unbatched', COALESCE((SELECT items FROM per WHERE batch = 0), 0))`

// sqlImportBatchEntries is the payload entries of the staged items of a batch.
const sqlImportBatchEntries = `SELECT COALESCE(jsonb_agg(jsonb_build_object('s', slug, 'n', name, 'a', entry) ORDER BY position), '[]'::jsonb)
FROM import_items WHERE import_id = $1 AND batch = $2::int AND state IN ('staged', 'queued')`

// serveImportGet answers GET /admin/products/import (owner): the progress of
// the newest import and the inputs of the next batch of the run.
func serveImportGet(r sdk.HTTPRequest) sdk.HTTPResponse {
	var st struct {
		Import    *string `json:"import"`
		Total     int     `json:"total"`
		Applied   int     `json:"applied"`
		Unbatched int     `json:"unbatched"`
		Batches   []struct {
			N       int `json:"n"`
			Items   int `json:"items"`
			Applied int `json:"applied"`
		} `json:"batches"`
	}
	if err := dbJSON(sqlImportState, &st, queueCutoff()); err != nil {
		logStep("import state", err)
		return unavailable()
	}
	out := map[string]any{"ok": true, "state": "none", "total": st.Total, "applied": st.Applied, "batches": st.Batches}
	if st.Import == nil || st.Total == 0 {
		out["batches"] = []any{}
		return jsonReply(200, out)
	}
	out["state"] = "running"
	if st.Applied >= st.Total {
		out["state"] = "done"
		return jsonReply(200, out)
	}
	if st.Unbatched > 0 {
		return jsonReply(200, out) // the last part has not arrived: nothing to run yet
	}
	next := 0
	for _, b := range st.Batches {
		if b.Applied < b.Items {
			next = b.N
			break
		}
	}
	if next == 0 {
		return jsonReply(200, out)
	}
	existing, err := listProductSlugs()
	if err != nil {
		return listFailed(err)
	}
	if err := queueBatch(*st.Import, next, existing); err != nil {
		logStep("import queue", err)
		return unavailable()
	}
	var entries []payloadEntry
	if err := dbJSON(sqlImportBatchEntries, &entries, *st.Import, next); err != nil {
		logStep("import batch", err)
		return unavailable()
	}
	inputs, ok := encodePayloadParts(importPayload{I: *st.Import, B: next, N: len(st.Batches), E: entries})
	if len(entries) == 0 {
		return jsonReply(200, out) // every item of the batch named an existing product: the next read offers the next batch
	}
	if !ok {
		return failReply(500, "This batch is too large for one run. Split the file and import it again.")
	}
	inputs["status"] = "published"
	out["next"] = map[string]any{"batch": next, "inputs": inputs}
	return jsonReply(200, out)
}
