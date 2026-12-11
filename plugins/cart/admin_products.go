package main

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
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

// serveProducts answers GET /admin/products: every product entry with its
// variant count and, for a product on the variant table, its option names.
func serveProducts(sdk.HTTPRequest) sdk.HTTPResponse {
	products, err := listAllProducts()
	if err != nil {
		logStep("products list", err)
		return failReply(503, "The product list could not be read; try again.")
	}
	names, err := optionNames(products)
	if err != nil {
		return unavailable()
	}
	out := make([]productListItem, 0, len(products))
	for _, p := range products {
		out = append(out, productListItem{ID: p.ID, Name: p.Name, Status: p.Status, Variants: len(p.Variants),
			Table: p.Table, Options: names[p.ID]})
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
	Key          string `json:"key"`
	Label        string `json:"label"`
	Option1      string `json:"option1"`
	Option2      string `json:"option2"`
	Option3      string `json:"option3"`
	Price        *int64 `json:"price"`
	CompareAt    *int64 `json:"compare_at"`
	Cost         *int64 `json:"cost,omitempty"`
	SKU          string `json:"sku"`
	Barcode      string `json:"barcode"`
	WeightG      *int   `json:"weight_g"`
	ImageID      string `json:"image_id"`
	TaxClass     string `json:"tax_class"`
	Oversell     string `json:"oversell"`
	OversellText string `json:"oversell_text"`
	Position     int    `json:"position"`
	Archived     bool   `json:"archived"`
	OnHand       *int   `json:"on_hand"`
	Reserved     int    `json:"reserved"`
	Tracked      bool   `json:"tracked"`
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
      'tracked', COALESCE(s.tracked, false)) ORDER BY v.position, v.key)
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
// idempotent). Cost is in the answer for the owner only.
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
	if len(rows.Variants) == 0 {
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
	for i := range rows.Variants {
		rows.Variants[i].Label = variantLabel(rows.Variants[i])
	}
	if rows.Variants == nil {
		rows.Variants = []adminVariant{}
	}
	if rows.Options == nil {
		rows.Options = []option{}
	}
	var base *int64
	if p, ok := attrMoney(e.Attributes[kPrice], s.Currency); ok {
		base = &p
	}
	return jsonReply(200, map[string]any{
		"ok": true,
		"product": map[string]any{"id": e.ID, "name": e.Name, "status": e.Status, "price": base,
			"option_label": cutRunes(attrString(e.Attributes[kOptionLabel]), maxOptionLabel)},
		"options": rows.Options, "variants": rows.Variants, "moves": moves,
		"cap": variantsCap, "max_options": maxOptions, "max_values": maxOptionValues,
		"oversell_default": s.OversellDefault,
	})
}

func serveVariantsPost(sdk.HTTPRequest) sdk.HTTPResponse { return unavailable() }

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
// never deleted: order lines and stock moves still point at it.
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
  ON CONFLICT (product_id, key) DO UPDATE SET archived_at = NULL, option1 = EXCLUDED.option1, option2 = EXCLUDED.option2,
    option3 = EXCLUDED.option3, position = EXCLUDED.position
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
	return jsonReply(200, map[string]any{"ok": true, "added": res.Added, "archived": res.Archived, "variants": len(grid)})
}
