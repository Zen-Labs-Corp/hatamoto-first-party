package main

import (
	"encoding/json"
	"errors"
	"strings"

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

func serveProductPost(sdk.HTTPRequest) sdk.HTTPResponse  { return unavailable() }
func serveVariantsPost(sdk.HTTPRequest) sdk.HTTPResponse { return unavailable() }
