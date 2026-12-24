package main

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// The Products screen: options, the variant grid and the stock history.

// productListItem is one line of GET /admin/products.
type productListItem struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Status   string   `json:"status"`
	Variants int      `json:"variants"`
	Table    bool     `json:"table"`
	Options  []string `json:"options"`
}

const (
	// productsListBudget keeps GET /admin/products inside the 10 s http_handle timeout.
	productsListBudget = 8 * time.Second
	// productsListMax keeps the answer far under max_output_bytes (about 150
	// bytes a product).
	productsListMax = 10000
)

// serveProducts answers GET /admin/products: every product entry with its
// variant count and, for a product on the variant table, its option names. It
// reads one page at a time and keeps only the small list items; past the time
// budget or the item cap it answers 503 with a message, never a partial list.
func serveProducts(sdk.HTTPRequest) sdk.HTTPResponse {
	deadline := now().Add(productsListBudget)
	out := []productListItem{}
	cursor := ""
	for {
		args := map[string]any{"schema_slug": schemaProduct, "limit": listPageSize}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items      []entry `json:"items"`
			NextCursor string  `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			logStep("products list", err)
			return failReply(503, "The product list could not be read; try again.")
		}
		page := make([]listedProduct, 0, len(res.Items))
		for _, e := range res.Items {
			if lp, ok := listedFrom(e); ok {
				page = append(page, lp)
			}
		}
		if err := withTableVariants(page); err != nil {
			logStep("products list", err)
			return failReply(503, "The product list could not be read; try again.")
		}
		names, err := optionNames(page)
		if err != nil {
			logStep("products list", err)
			return failReply(503, "The product list could not be read; try again.")
		}
		for _, p := range page {
			out = append(out, productListItem{ID: p.ID, Name: p.Name, Status: p.Status, Variants: len(p.Variants),
				Table: p.Table, Options: names[p.ID]})
		}
		if len(out) > productsListMax {
			return failReply(503, "The shop has more than 10000 products; this list cannot show them all.")
		}
		if res.NextCursor == "" {
			break
		}
		if !now().Before(deadline) {
			return failReply(503, "The product list took too long to read; try again.")
		}
		cursor = res.NextCursor
	}
	return jsonReply(200, map[string]any{"ok": true, "products": out})
}

// sqlOptionNames reads the option names of the products in $1 (a JSON list of
// ids) as {product_id: [name, ...]}.
const sqlOptionNames = `SELECT COALESCE(jsonb_object_agg(product_id, names), '{}'::jsonb) FROM (
  SELECT product_id, jsonb_agg(name ORDER BY position) AS names FROM product_options
  WHERE product_id IN (SELECT jsonb_array_elements_text($1::jsonb)) GROUP BY product_id) o`

// optionNames reads the option names of the products that are on the table.
func optionNames(products []listedProduct) (map[string][]string, error) {
	var ids []string
	for _, p := range products {
		if p.Table {
			ids = append(ids, p.ID)
		}
	}
	out := map[string][]string{}
	for len(ids) > 0 {
		n := min(len(ids), stockChunk)
		arg, err := json.Marshal(ids[:n])
		if err != nil {
			return nil, err
		}
		if err := dbJSON(sqlOptionNames, &out, string(arg)); err != nil {
			return nil, err
		}
		ids = ids[n:]
	}
	return out, nil
}

// adminVariant is one row of the grid as GET /admin/products/{id} gives it.
// Cost is set only for the owner (the statement selects it only then).
type adminVariant struct {
	Key          string   `json:"key"`
	Label        string   `json:"label"`
	Option1      string   `json:"option1"`
	Option2      string   `json:"option2"`
	Option3      string   `json:"option3"`
	Price        *int64   `json:"price"`
	CompareAt    *int64   `json:"compare_at"`
	Cost         *int64   `json:"cost,omitempty"`
	SKU          string   `json:"sku"`
	Barcode      string   `json:"barcode"`
	WeightG      *int     `json:"weight_g"`
	ImageID      string   `json:"image_id"`
	TaxClass     string   `json:"tax_class"`
	Oversell     string   `json:"oversell"`
	OversellText string   `json:"oversell_text"`
	Position     int      `json:"position"`
	Archived     bool     `json:"archived"`
	OnHand       *int     `json:"on_hand"`
	Reserved     int      `json:"reserved"`
	Tracked      bool     `json:"tracked"`
	Kind         string   `json:"kind"`
	PWYWMin      *int64   `json:"pwyw_min"`
	PWYWSuggest  *int64   `json:"pwyw_suggested"`
	Files        []string `json:"files"`
}

// adminProductRows is what sqlAdminProduct returns.
type adminProductRows struct {
	Options  []option       `json:"options"`
	Variants []adminVariant `json:"variants"`
}

// sqlAdminProduct reads the options and every variant row of product $1,
// archived ones too, with the stock row beside each. $2 is true for the
// owner: only then is cost selected.
const sqlAdminProduct = `SELECT jsonb_build_object(
  'options', COALESCE((SELECT jsonb_agg(jsonb_build_object('name', o.name, 'values', o.values) ORDER BY o.position)
    FROM product_options o WHERE o.product_id = $1), '[]'::jsonb),
  'variants', COALESCE((SELECT jsonb_agg(jsonb_build_object('key', v.key, 'option1', v.option1, 'option2', v.option2,
      'option3', v.option3, 'price', v.price, 'compare_at', v.compare_at, 'cost', CASE WHEN $2::boolean THEN v.cost END,
      'sku', v.sku, 'barcode', v.barcode, 'weight_g', v.weight_g, 'image_id', v.image_id, 'tax_class', v.tax_class,
      'oversell', v.oversell, 'oversell_text', v.oversell_text, 'position', v.position,
      'archived', v.archived_at IS NOT NULL, 'on_hand', s.on_hand, 'reserved', COALESCE(s.reserved, 0),
      'tracked', COALESCE(s.tracked, false), 'kind', v.kind, 'pwyw_min', v.pwyw_min,
      'pwyw_suggested', v.pwyw_suggested, 'files', v.files) ORDER BY v.position, v.key)
    FROM variants v LEFT JOIN stock s ON s.product_id = v.product_id AND s.variant_key = v.key
    WHERE v.product_id = $1), '[]'::jsonb))`

// variantLabel names a row by its option values, "Ink / S".
func variantLabel(v adminVariant) string {
	var parts []string
	for _, o := range []string{v.Option1, v.Option2, v.Option3} {
		if o != "" {
			parts = append(parts, o)
		}
	}
	if len(parts) == 0 {
		return "Default"
	}
	return strings.Join(parts, " / ")
}

// readAdminProduct reads the options and rows of one product.
func readAdminProduct(id string, owner bool) (adminProductRows, error) {
	var rows adminProductRows
	err := dbJSON(sqlAdminProduct, &rows, id, owner)
	return rows, err
}

// serveProduct answers GET /admin/products/{id}. The first open of a product
// whose entry lists variants copies them into the variant table (importSQL is
// idempotent), unless the query says moves=1 (the Stock tab reading history).
// Cost is in the answer for the owner only.
func serveProduct(r sdk.HTTPRequest) sdk.HTTPResponse {
	id := r.PathValues["id"]
	if !validProductID(id) {
		return failReply(400, "bad request")
	}
	s, err := readSettings()
	if err != nil {
		return unavailable()
	}
	var e entry
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err != nil {
		var he *sdk.HostError
		if errors.As(err, &he) && he.Code == sdk.ErrNotFound {
			return failReply(404, "not found")
		}
		return unavailable()
	}
	if e.SchemaSlug != schemaProduct || e.ID != id {
		return failReply(404, "not found")
	}
	owner := ownerOnly(r.User)
	rows, err := readAdminProduct(id, owner)
	if err != nil {
		return unavailable()
	}
	// moves=1 is the Stock tab's history read: it never imports.
	if len(rows.Variants) == 0 && firstQuery(r, "moves") != "1" {
		n, err := importVariants(e, s.Currency)
		if err != nil {
			logStep("variants import", err)
			return unavailable()
		}
		if n > 0 {
			if rows, err = readAdminProduct(id, owner); err != nil {
				return unavailable()
			}
		}
	}
	moves, err := readMoves(id)
	if err != nil {
		return unavailable()
	}
	tooMany := len(rows.Variants) == 0 && entryTooBigToImport(e, s.Currency)
	for i := range rows.Variants {
		rows.Variants[i].Label = variantLabel(rows.Variants[i])
	}
	grid, opts := rows.Variants, rows.Options
	if grid == nil {
		grid = []adminVariant{}
	}
	if opts == nil {
		opts = []option{}
	}
	var base *int64
	if p, ok := attrMoney(e.Attributes[kPrice], s.Currency); ok {
		base = &p
	}
	return jsonReply(200, map[string]any{
		"ok": true,
		"product": map[string]any{"id": e.ID, "name": e.Name, "status": e.Status, "price": base, "weight_g": attrWeight(e.Attributes[kWeight]),
			"option_label": cutRunes(attrString(e.Attributes[kOptionLabel]), maxOptionLabel)},
		"options": opts, "variants": grid, "moves": moves,
		"cap": variantsCap, "max_options": maxOptions, "max_values": maxOptionValues,
		"oversell_default": s.OversellDefault, "entry_too_many": tooMany,
	})
}

// tooManyNotice is shown instead of the options editor, and answers a save, for
// a product whose entry has more variants than the table takes.
const tooManyNotice = "This product has more variants in its entry than the grid allows (" +
	"20 values per option). Reduce them in the entry first."

// optionsInput is the body of POST /admin/products/{id}: the options as the
// screen wants them and as it read them (was), so a stale screen is refused.
type optionsInput struct {
	Options []option `json:"options"`
	Was     []option `json:"was"`
}

// validateOptions trims names and values in place and returns a refusal that
// names the limit, or "" when the options build at most variantsCap variants.
func validateOptions(opts []option) string {
	if len(opts) > maxOptions {
		return "At most " + strconv.Itoa(maxOptions) + " options per product"
	}
	names := map[string]bool{}
	total := 1
	for i := range opts {
		o := &opts[i]
		o.Name = strings.TrimSpace(o.Name)
		if n := utf8.RuneCountInString(o.Name); n < 1 || n > maxOptionNameLen {
			return "Option " + strconv.Itoa(i+1) + ": the name takes 1 to " + strconv.Itoa(maxOptionNameLen) + " characters"
		}
		if k := strings.ToLower(o.Name); names[k] {
			return "Option " + strconv.Itoa(i+1) + ": the name " + o.Name + " is used twice"
		} else {
			names[k] = true
		}
		if len(o.Values) < 1 {
			return "Option " + strconv.Itoa(i+1) + " needs at least one value"
		}
		if len(o.Values) > maxOptionValues {
			return "At most " + strconv.Itoa(maxOptionValues) + " values per option"
		}
		seen := map[string]bool{}
		for j, v := range o.Values {
			v = strings.TrimSpace(v)
			o.Values[j] = v
			if n := utf8.RuneCountInString(v); n < 1 || n > maxOptionValueLen {
				return "Option " + strconv.Itoa(i+1) + ": a value takes 1 to " + strconv.Itoa(maxOptionValueLen) + " characters"
			}
			if k := strings.ToLower(v); seen[k] {
				return "Option " + strconv.Itoa(i+1) + ": the value " + v + " is used twice"
			} else {
				seen[k] = true
			}
		}
		total *= len(o.Values)
	}
	if total > variantsCap {
		return "At most " + strconv.Itoa(variantsCap) + " variants per product (these options make " + strconv.Itoa(total) + ")"
	}
	return ""
}

// gridRow is one variant of the grid the options describe.
type gridRow struct {
	Key      string `json:"key"`
	Option1  string `json:"option1"`
	Option2  string `json:"option2"`
	Option3  string `json:"option3"`
	Oversell string `json:"oversell"`
	Position int    `json:"position"`
}

// existingRow is a variant row already in the table, archived or not.
type existingRow struct {
	Key      string `json:"key"`
	Option1  string `json:"option1"`
	Option2  string `json:"option2"`
	Option3  string `json:"option3"`
	Archived bool   `json:"archived"`
}

var slugGap = regexp.MustCompile(`[^a-z0-9]+`)

// variantSlug is the key of a new row: its values joined with "-", cut to the
// key length, with "-2", "-3" added when taken. n is its 1-based position and
// names the row ("v3") when the values leave no usable text.
func variantSlug(values []string, n int, taken map[string]bool) string {
	base := strings.Trim(slugGap.ReplaceAllString(strings.ToLower(strings.Join(values, "-")), "-"), "-")
	if len(base) > 40 {
		base = strings.Trim(base[:40], "-")
	}
	if !variantKeyRe.MatchString(base) {
		base = "v" + strconv.Itoa(n)
	}
	key := base
	for i := 2; taken[key]; i++ {
		suffix := "-" + strconv.Itoa(i)
		key = strings.TrimRight(base[:min(len(base), 40-len(suffix))], "-") + suffix
	}
	taken[key] = true
	return key
}

// buildGrid lists the variants the options make, the first option varying
// slowest. A tuple that has a row keeps its key (a live row wins over an
// archived one, an archived one is brought back); a new tuple gets a new key,
// sold as oversell says. Without options the grid is the one row with key "".
func buildGrid(opts []option, have []existingRow, oversell string) []gridRow {
	type tuple [3]string
	byTuple := map[tuple]existingRow{}
	taken := map[string]bool{}
	for _, r := range have {
		taken[r.Key] = true
		t := tuple{r.Option1, r.Option2, r.Option3}
		if cur, ok := byTuple[t]; !ok || cur.Archived && !r.Archived {
			byTuple[t] = r
		}
	}
	tuples := []tuple{{}}
	for i, o := range opts {
		var next []tuple
		for _, t := range tuples {
			for _, v := range o.Values {
				t[i] = v
				next = append(next, t)
			}
		}
		tuples = next
	}
	var rows []gridRow
	used := map[string]bool{}
	for i, t := range tuples {
		row := gridRow{Option1: t[0], Option2: t[1], Option3: t[2], Oversell: oversell, Position: i + 1}
		if r, ok := byTuple[t]; ok && !used[r.Key] {
			row.Key = r.Key
		} else if len(opts) == 0 {
			row.Key = ""
		} else {
			var vals []string
			for _, v := range t {
				if v != "" {
					vals = append(vals, v)
				}
			}
			row.Key = variantSlug(vals, i+1, taken)
		}
		used[row.Key] = true
		rows = append(rows, row)
	}
	return rows
}

// sqlGridRows reads every variant row of product $1, archived ones too.
const sqlGridRows = `SELECT COALESCE(jsonb_agg(jsonb_build_object('key', key, 'option1', option1, 'option2', option2,
  'option3', option3, 'archived', archived_at IS NOT NULL)), '[]'::jsonb) FROM variants WHERE product_id = $1`

// saveOptionsSQL saves the options and the grid they build, one statement:
// $1 product id, $2 the options the screen read (nothing is written when they
// are no longer the saved ones), $3 how many options there are now, $4 the
// grid rows, $5 now, $6 the option rows. A row that left the grid is archived,
// never deleted: order lines and stock moves still point at it. An archived row
// comes back only when its values were not all in the saved options (it was
// archived because a value left); one archived by hand stays archived.
const saveOptionsSQL = `WITH cur AS (
  SELECT COALESCE(jsonb_agg(jsonb_build_object('name', name, 'values', values) ORDER BY position), '[]'::jsonb) AS o
  FROM product_options WHERE product_id = $1),
ok AS (SELECT (SELECT o FROM cur) = $2::jsonb AS go),
del AS (DELETE FROM product_options WHERE product_id = $1 AND position > $3::int AND (SELECT go FROM ok) RETURNING 1),
up AS (
  INSERT INTO product_options (product_id, position, name, values)
  SELECT $1, x.position, x.name, x.values FROM jsonb_to_recordset($6::jsonb) AS x(position smallint, name text, values jsonb)
  WHERE (SELECT go FROM ok)
  ON CONFLICT (product_id, position) DO UPDATE SET name = EXCLUDED.name, values = EXCLUDED.values RETURNING 1),
ins AS (
  INSERT INTO variants (product_id, key, option1, option2, option3, oversell, position)
  SELECT $1, x.key, x.option1, x.option2, x.option3, x.oversell, x.position
  FROM jsonb_to_recordset($4::jsonb) AS x(key text, option1 text, option2 text, option3 text, oversell text, position integer)
  WHERE (SELECT go FROM ok)
  ON CONFLICT (product_id, key) DO UPDATE SET option1 = EXCLUDED.option1, option2 = EXCLUDED.option2,
    option3 = EXCLUDED.option3, position = EXCLUDED.position,
    archived_at = CASE WHEN variants.archived_at IS NOT NULL AND jsonb_array_length((SELECT o FROM cur)) =
        (variants.option1 <> '')::int + (variants.option2 <> '')::int + (variants.option3 <> '')::int
      AND (variants.option1 = '' OR COALESCE((SELECT o FROM cur) -> 0 -> 'values' @> to_jsonb(variants.option1), false))
      AND (variants.option2 = '' OR COALESCE((SELECT o FROM cur) -> 1 -> 'values' @> to_jsonb(variants.option2), false))
      AND (variants.option3 = '' OR COALESCE((SELECT o FROM cur) -> 2 -> 'values' @> to_jsonb(variants.option3), false))
      THEN variants.archived_at END
  RETURNING (xmax = 0) AS fresh),
arc AS (
  UPDATE variants SET archived_at = $5::timestamptz
  WHERE product_id = $1 AND archived_at IS NULL AND (SELECT go FROM ok)
    AND key NOT IN (SELECT x.key FROM jsonb_to_recordset($4::jsonb) AS x(key text))
  RETURNING 1)
SELECT jsonb_build_object('done', (SELECT go FROM ok), 'added', (SELECT count(*) FROM ins WHERE fresh),
  'archived', (SELECT count(*) FROM arc), 'options', (SELECT count(*) FROM up) + (SELECT count(*) FROM del))`

// serveProductPost answers POST /admin/products/{id}: it saves the options
// and rebuilds the variant grid from them.
func serveProductPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	id := r.PathValues["id"]
	var in optionsInput
	if !validProductID(id) || decodeBody(r, &in) != "" {
		return failReply(400, "bad request")
	}
	if !ownerOnly(r.User) {
		return forbidden()
	}
	if msg := validateOptions(in.Options); msg != "" {
		return failReply(400, msg)
	}
	s, err := readSettings()
	if err != nil {
		return unavailable()
	}
	var e entry
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err != nil {
		var he *sdk.HostError
		if errors.As(err, &he) && he.Code == sdk.ErrNotFound {
			return failReply(404, "not found")
		}
		return unavailable()
	}
	if e.SchemaSlug != schemaProduct || e.ID != id {
		return failReply(404, "not found")
	}
	var have []existingRow
	if err := dbJSON(sqlGridRows, &have, id); err != nil {
		return unavailable()
	}
	if len(have) == 0 && entryTooBigToImport(e, s.Currency) {
		return failReply(409, tooManyNotice)
	}
	grid := buildGrid(in.Options, have, s.OversellDefault)
	if len(grid) == 0 || len(grid) > variantsCap {
		return failReply(400, "At most "+strconv.Itoa(variantsCap)+" variants per product")
	}
	if in.Was == nil {
		in.Was = []option{}
	}
	type optionRow struct {
		Position int      `json:"position"`
		Name     string   `json:"name"`
		Values   []string `json:"values"`
	}
	optRows := make([]optionRow, len(in.Options))
	for i, o := range in.Options {
		optRows[i] = optionRow{i + 1, o.Name, o.Values}
	}
	args := make([]string, 0, 3)
	for _, v := range []any{in.Was, grid, optRows} {
		b, err := json.Marshal(v)
		if err != nil {
			return unavailable()
		}
		args = append(args, string(b))
	}
	var res struct {
		Done     bool `json:"done"`
		Added    int  `json:"added"`
		Archived int  `json:"archived"`
	}
	if err := dbJSON(saveOptionsSQL, &res, id, args[0], len(in.Options), args[1], stamp(now()), args[2]); err != nil {
		logStep("options save", err)
		return unavailable()
	}
	if !res.Done {
		return jsonReply(409, failBody("changed"))
	}
	markStale("options")
	return jsonReply(200, map[string]any{"ok": true, "added": res.Added, "archived": res.Archived, "variants": len(grid)})
}

// maxGridRows is the most rows one POST /admin/products/{id}/variants takes:
// the screen saves in chunks of this size so the 16 KiB body cap holds.
const maxGridRows = 25

// optNum is a number a row may set, clear (null) or leave out (unchanged).
type optNum[T int | int64] struct {
	Set bool
	Val *T
}

func (o *optNum[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Val = nil
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Val = &v
	return nil
}

// variantInput is one grid row of the request. A field left out keeps the
// stored value. A null price, compare-at, cost or weight clears it, so the
// variant inherits the product's again.
type variantInput struct {
	Key          string        `json:"key"`
	Price        optNum[int64] `json:"price"`
	CompareAt    optNum[int64] `json:"compare_at"`
	Cost         optNum[int64] `json:"cost"`
	WeightG      optNum[int]   `json:"weight_g"`
	SKU          *string       `json:"sku"`
	Barcode      *string       `json:"barcode"`
	ImageID      *string       `json:"image_id"`
	TaxClass     *string       `json:"tax_class"`
	Oversell     *string       `json:"oversell"`
	OversellText *string       `json:"oversell_text"`
	Archive      *bool         `json:"archive"`
	Kind         *string       `json:"kind"`
	PWYWMin      optNum[int64] `json:"pwyw_min"`
	PWYWSuggest  optNum[int64] `json:"pwyw_suggested"`
	Files        *[]string     `json:"files"`
}

type variantsInput struct {
	Rows []variantInput `json:"rows"`
}

// saveRow is a variantInput as saveVariantsSQL reads it.
type saveRow struct {
	Key          string    `json:"key"`
	SetPrice     bool      `json:"set_price"`
	Price        *int64    `json:"price"`
	SetCompareAt bool      `json:"set_compare_at"`
	CompareAt    *int64    `json:"compare_at"`
	SetCost      bool      `json:"set_cost"`
	Cost         *int64    `json:"cost"`
	SetWeight    bool      `json:"set_weight"`
	WeightG      *int      `json:"weight_g"`
	SKU          *string   `json:"sku"`
	Barcode      *string   `json:"barcode"`
	ImageID      *string   `json:"image_id"`
	TaxClass     *string   `json:"tax_class"`
	Oversell     *string   `json:"oversell"`
	OversellText *string   `json:"oversell_text"`
	Archive      *bool     `json:"archive"`
	Kind         *string   `json:"kind"`
	SetPWYWMin   bool      `json:"set_pwyw_min"`
	PWYWMin      *int64    `json:"pwyw_min"`
	SetPWYWSugg  bool      `json:"set_pwyw_suggested"`
	PWYWSuggest  *int64    `json:"pwyw_suggested"`
	Files        *[]string `json:"files"`
}

var imageIDRe = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// fileIDRe is a media id as core writes it: a lower-case UUID.
var fileIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

const maxOversellText = 80

// checkMoney is false for a negative amount or one above the money cap.
func checkMoney(o optNum[int64]) bool { return o.Val == nil || *o.Val >= 0 && *o.Val <= maxMoney }

// validFileIDs is true when every id is a lower-case UUID and none repeats.
func validFileIDs(ids []string) bool {
	seen := map[string]bool{}
	for _, id := range ids {
		if !fileIDRe.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// checkFiles re-reads every file the rows name from the media library: it must
// exist and be private, whatever the screen said. A refusal is "" when all pass.
func checkFiles(rows []variantInput) (msg string, hostErr error) {
	checked := map[string]bool{}
	for _, v := range rows {
		if v.Files == nil {
			continue
		}
		label := v.Key
		if label == "" {
			label = "the product"
		}
		for _, id := range *v.Files {
			if checked[id] {
				continue
			}
			checked[id] = true
			var item mediaItem
			if err := callHost(sdk.FnMediaGet, map[string]any{"id": id}, &item); err != nil {
				var he *sdk.HostError
				if errors.As(err, &he) && he.Code == sdk.ErrNotFound {
					return label + ": file " + id + " was not found.", nil
				}
				return "", err
			}
			if !item.private() {
				name := item.Filename
				if name == "" {
					name = id
				}
				return label + ": " + name + " is not in a private folder.", nil
			}
		}
	}
	return "", nil
}

// checkRow returns a refusal for one row, "" when it is fine.
func checkRow(in variantInput) string {
	label := in.Key
	if label == "" {
		label = "the product"
	}
	switch {
	case in.Key != "" && !variantKeyRe.MatchString(in.Key):
		return "Unknown variant."
	case !checkMoney(in.Price) || !checkMoney(in.CompareAt) || !checkMoney(in.Cost) || !checkMoney(in.PWYWMin) || !checkMoney(in.PWYWSuggest):
		return label + ": a price takes a whole amount from 0 to " + strconv.Itoa(maxMoney) + "."
	case in.Kind != nil && *in.Kind != kindPhysical && *in.Kind != kindDigital && *in.Kind != kindGiftCard:
		return label + ": the kind is physical, digital or gift card."
	case in.Kind != nil && *in.Kind == kindGiftCard && in.Files != nil && len(*in.Files) > 0:
		return label + ": A gift card has no files."
	case in.PWYWMin.Val != nil && in.PWYWSuggest.Val != nil && *in.PWYWSuggest.Val < *in.PWYWMin.Val:
		return label + ": the suggested amount is not below the minimum."
	case in.Files != nil && len(*in.Files) > maxFilesPerVariant:
		return label + ": a variant takes at most " + strconv.Itoa(maxFilesPerVariant) + " files."
	case in.Files != nil && !validFileIDs(*in.Files):
		return label + ": the files are lower-case ids, each once."
	case in.WeightG.Val != nil && (*in.WeightG.Val < 0 || *in.WeightG.Val > maxWeightG):
		return label + ": the weight is out of range."
	case in.SKU != nil && utf8.RuneCountInString(strings.TrimSpace(*in.SKU)) > maxSKU:
		return label + ": the SKU takes at most " + strconv.Itoa(maxSKU) + " characters."
	case in.Barcode != nil && *in.Barcode != "" && !gtinRe.MatchString(*in.Barcode):
		return label + ": a barcode is 8, 12, 13 or 14 digits."
	case in.ImageID != nil && *in.ImageID != "" && !imageIDRe.MatchString(*in.ImageID):
		return label + ": the image id is not valid."
	case in.TaxClass != nil && !slices.Contains([]string{"", "standard", "reduced", "zero"}, *in.TaxClass):
		return label + ": the tax class is not valid."
	case in.Oversell != nil && *in.Oversell != oversellDeny && *in.Oversell != oversellContinue:
		return label + ": at zero stock is stop or keep selling."
	case in.OversellText != nil && (utf8.RuneCountInString(*in.OversellText) > maxOversellText || strings.ContainsFunc(*in.OversellText,
		func(r rune) bool { return r < ' ' || r == 0x7f || r == '<' || r == '>' })):
		return label + ": the back-order note is plain text of at most " + strconv.Itoa(maxOversellText) + " characters."
	}
	return ""
}

// saveVariantsSQL applies the rows of $2 to the variants of product $1 in one
// statement, or to none of them: nothing is written when a key is unknown or
// when the rows would archive every variant (the product would fall back to
// its entry) or restore one whose option values are no longer in the options
// or whose combination a live row has. A row sets a column only when it carries the field.
// A variant saved as digital or gift card gets an untracked stock row when it
// has none, so a download or a gift card is never sold out. $3 is now.
const saveVariantsSQL = `WITH r AS (
  SELECT * FROM jsonb_to_recordset($2::jsonb) AS x(key text, set_price boolean, price bigint, set_compare_at boolean,
    compare_at bigint, set_cost boolean, cost bigint, set_weight boolean, weight_g integer, sku text, barcode text,
    image_id text, tax_class text, oversell text, oversell_text text, archive boolean, kind text,
    set_pwyw_min boolean, pwyw_min bigint, set_pwyw_suggested boolean, pwyw_suggested bigint, files jsonb)),
cur AS (
  SELECT COALESCE(jsonb_agg(values ORDER BY position), '[]'::jsonb) AS o FROM product_options WHERE product_id = $1),
chk AS (
  SELECT (SELECT count(*) FROM r) = (SELECT count(*) FROM variants v JOIN r ON r.key = v.key WHERE v.product_id = $1) AS known,
    EXISTS (SELECT 1 FROM variants v LEFT JOIN r ON r.key = v.key
      WHERE v.product_id = $1 AND NOT COALESCE(r.archive, v.archived_at IS NOT NULL)) AS keeps,
    NOT EXISTS (SELECT 1 FROM variants v JOIN r ON r.key = v.key
      WHERE v.product_id = $1 AND v.archived_at IS NOT NULL AND NOT r.archive
        AND (jsonb_array_length((SELECT o FROM cur)) <> (v.option1 <> '')::int + (v.option2 <> '')::int + (v.option3 <> '')::int
          OR (v.option1 <> '' AND NOT COALESCE((SELECT o FROM cur) -> 0 @> to_jsonb(v.option1), false))
          OR (v.option2 <> '' AND NOT COALESCE((SELECT o FROM cur) -> 1 @> to_jsonb(v.option2), false))
          OR (v.option3 <> '' AND NOT COALESCE((SELECT o FROM cur) -> 2 @> to_jsonb(v.option3), false))
          OR EXISTS (SELECT 1 FROM variants w WHERE w.product_id = $1 AND w.archived_at IS NULL AND w.key <> v.key
            AND w.option1 = v.option1 AND w.option2 = v.option2 AND w.option3 = v.option3))) AS restorable),
up AS (
  UPDATE variants v SET
    price = CASE WHEN r.set_price THEN r.price ELSE v.price END,
    compare_at = CASE WHEN r.set_compare_at THEN r.compare_at ELSE v.compare_at END,
    cost = CASE WHEN r.set_cost THEN r.cost ELSE v.cost END,
    weight_g = CASE WHEN r.set_weight THEN r.weight_g ELSE v.weight_g END,
    sku = COALESCE(r.sku, v.sku), barcode = COALESCE(r.barcode, v.barcode), image_id = COALESCE(r.image_id, v.image_id),
    tax_class = COALESCE(r.tax_class, v.tax_class), oversell = COALESCE(r.oversell, v.oversell),
    oversell_text = COALESCE(r.oversell_text, v.oversell_text),
    kind = COALESCE(r.kind, v.kind),
    pwyw_min = CASE WHEN r.set_pwyw_min THEN r.pwyw_min ELSE v.pwyw_min END,
    pwyw_suggested = CASE WHEN r.set_pwyw_suggested THEN r.pwyw_suggested ELSE v.pwyw_suggested END,
    files = COALESCE(r.files, v.files),
    archived_at = CASE WHEN r.archive IS NULL THEN v.archived_at WHEN r.archive THEN COALESCE(v.archived_at, $3::timestamptz) END
  FROM r WHERE v.product_id = $1 AND v.key = r.key AND (SELECT known AND keeps AND restorable FROM chk)
  RETURNING v.key),
` + digitalStockCTE + `
SELECT jsonb_build_object('known', (SELECT known FROM chk), 'keeps', (SELECT keeps FROM chk),
  'restorable', (SELECT restorable FROM chk),
  'saved', COALESCE((SELECT jsonb_agg(key) FROM up), '[]'::jsonb))`

// serveVariantsPost answers POST /admin/products/{id}/variants: price,
// compare-at, cost, codes, weight, image, tax class, the at-zero rule and
// archive for up to 25 rows. Stock is not edited here (POST /admin/stock).
func serveVariantsPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	id := r.PathValues["id"]
	var in variantsInput
	if !validProductID(id) || decodeBody(r, &in) != "" || len(in.Rows) < 1 || len(in.Rows) > maxGridRows {
		return failReply(400, "bad request")
	}
	if !ownerOnly(r.User) {
		return forbidden()
	}
	rows := make([]saveRow, len(in.Rows))
	seen := map[string]bool{}
	for i, v := range in.Rows {
		if msg := checkRow(v); msg != "" {
			return failReply(400, msg)
		}
		if seen[v.Key] {
			return failReply(400, "bad request")
		}
		seen[v.Key] = true
		if v.SKU != nil {
			sku := strings.TrimSpace(*v.SKU)
			v.SKU = &sku
		}
		rows[i] = saveRow{Key: v.Key, SetPrice: v.Price.Set, Price: v.Price.Val, SetCompareAt: v.CompareAt.Set, CompareAt: v.CompareAt.Val,
			SetCost: v.Cost.Set, Cost: v.Cost.Val, SetWeight: v.WeightG.Set, WeightG: v.WeightG.Val, SKU: v.SKU, Barcode: v.Barcode,
			ImageID: v.ImageID, TaxClass: v.TaxClass, Oversell: v.Oversell, OversellText: v.OversellText, Archive: v.Archive,
			Kind: v.Kind, SetPWYWMin: v.PWYWMin.Set, PWYWMin: v.PWYWMin.Val, SetPWYWSugg: v.PWYWSuggest.Set,
			PWYWSuggest: v.PWYWSuggest.Val, Files: v.Files}
	}
	if msg, err := checkFiles(in.Rows); err != nil {
		logStep("variants files", err)
		return unavailable()
	} else if msg != "" {
		return failReply(400, msg)
	}
	arg, err := json.Marshal(rows)
	if err != nil {
		return unavailable()
	}
	var res struct {
		Known      bool     `json:"known"`
		Keeps      bool     `json:"keeps"`
		Restorable bool     `json:"restorable"`
		Saved      []string `json:"saved"`
	}
	if err := dbJSON(saveVariantsSQL, &res, id, string(arg), stamp(now())); err != nil {
		logStep("variants save", err)
		return unavailable()
	}
	switch {
	case !res.Known:
		return failReply(400, "Unknown variant.")
	case !res.Keeps:
		return failReply(409, "A product keeps at least one variant.")
	case !res.Restorable:
		return failReply(409, "Add the value back in the options first: this variant's option value is gone or in use.")
	}
	markStale("variants")
	return jsonReply(200, map[string]any{"ok": true, "saved": res.Saved})
}
