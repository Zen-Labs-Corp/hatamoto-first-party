package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// entry is the part of an entity this plugin reads.
type entry struct {
	ID         string           `json:"id"`
	SchemaSlug string           `json:"schema_slug"`
	Slug       string           `json:"slug"`
	Name       string           `json:"name"`
	Status     string           `json:"status"`
	Path       string           `json:"path"`
	URL        string           `json:"url"`
	Attributes map[string]any   `json:"attributes"`
	Terms      []sdk.EntityTerm `json:"terms"`
	// PublishedAt is RFC 3339, empty when the host sends none.
	PublishedAt string `json:"published_at"`
}

// variant is one choice of a product. Price is in minor units.
type variant struct {
	Key, Label string
	Price      int64

	// Set for variants read from the variant table, zero for entry variants.
	Opts                   [3]string // option values by position
	CompareAt              int64     // 0 is none
	Oversell, OversellText string    // "" is deny
	Position               int
	Kind                   string // "" is physical
	PWYWMin                *int64 // nil: fixed price
	PWYWSuggested          int64  // 0 is none
}

// digital reports a variant whose product is a download.
func (v variant) digital() bool { return v.Kind == kindDigital }

// giftCard reports a variant that sells a gift card.
func (v variant) giftCard() bool { return v.Kind == kindGiftCard }

// pwyw reports a pay what you want variant: the buyer picks the price.
func (v variant) pwyw() bool { return v.PWYWMin != nil }

// option is one product option (Size, Colour) with its values.
type option struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

// spec is one row of the product facts table.
type spec struct{ Label, Value string }

// product is a published product entry as the cart needs it.
type product struct {
	ID, Name, Path, OptionLabel, Confirm string
	PickupOnly                           bool
	Price                                int64
	Variants                             []variant
	Specs                                []spec
	Rules                                cartmath.Rules
	SKU, TaxCode                         string
	WeightG                              int
	VarExtra                             map[string]varExtra // per variant key

	// From the variant table (Table is true): the options, and the facts of
	// the row without a key (compare-at price, oversell) that apply to a
	// product without options.
	Options []option
	Table   bool
	Base    variant

	// Discovery facts: the absolute entity url, brand, gtin, first image, summary, terms.
	URL, Brand, GTIN, Image, Summary string
	Terms                            []sdk.EntityTerm
	NoWithdrawal                     bool      // the product has no right of withdrawal
	PublishedAt                      time.Time // zero when the entry carries none
}

// varExtra is what a variant overrides of its product for the order lines.
type varExtra struct {
	SKU, GTIN, Image string
	WeightG          int
	TaxClass         string
}

// lineFacts are the sku and weight an order line stores: the variant's own
// value, else the product's.
func (p product) lineFacts(key string) (sku string, weightG int) {
	sku, weightG = p.SKU, p.WeightG
	if x, ok := p.VarExtra[key]; ok {
		if x.SKU != "" {
			sku = x.SKU
		}
		if x.WeightG > 0 {
			weightG = x.WeightG
		}
	}
	return sku, weightG
}

// taxClass is the tax class of a line: the variant's, else standard
// (an empty or unknown class reads as standard).
func (p product) taxClass(key string) string { return cartmath.Class(p.VarExtra[key].TaxClass) }

const (
	maxSKU     = 64
	maxTaxCode = 64
	maxWeightG = 100000000
)

func attrWeight(v any) int {
	if n, ok := v.(float64); ok && n >= 0 && n <= maxWeightG && n == float64(int(n)) {
		return int(n)
	}
	return 0
}

const (
	maxBrand   = 120
	maxSummary = 5000
	maxImage   = 2000
)

var gtinRe = regexp.MustCompile(`^([0-9]{8}|[0-9]{12,14})$`)

// validGTIN is a GTIN-8, -12, -13 or -14 as digits, else "".
func validGTIN(v any) string {
	s := strings.TrimSpace(attrString(v))
	if gtinRe.MatchString(s) {
		return s
	}
	return ""
}

// imageRef is an image reference: a string, or the first item of a list. It
// is kept only as an https URL or a path on this site.
func imageRef(v any) string {
	if list, ok := v.([]any); ok {
		if len(list) == 0 {
			return ""
		}
		v = list[0]
	}
	u, _ := v.(string)
	switch {
	case len(u) > maxImage || strings.ContainsAny(u, " \"'<>\\\r\n"):
		return ""
	case strings.HasPrefix(u, "https://") && len(u) > len("https://"):
		return u
	case strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//"):
		return u
	}
	return ""
}

// isAbsoluteURL reports an http or https URL with a host.
func isAbsoluteURL(s string) bool {
	rest, ok := strings.CutPrefix(s, "https://")
	if !ok {
		rest, ok = strings.CutPrefix(s, "http://")
	}
	return ok && rest != "" && !strings.ContainsAny(s, " \r\n") && rest[0] != '/'
}

// priceRange is the lowest and highest variant price (the product price
// without variants).
func (p product) priceRange() (low, high int64) {
	if len(p.Variants) == 0 {
		return p.Price, p.Price
	}
	low, high = p.Variants[0].Price, p.Variants[0].Price
	for _, v := range p.Variants[1:] {
		low, high = min(low, v.Price), max(high, v.Price)
	}
	return low, high
}

const (
	maxOptionLabel  = 40
	maxVariantLabel = 60
)

var (
	productIDRe  = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
	variantKeyRe = regexp.MustCompile(variantKeyPattern)
)

// validProductID is the shape of an entry id: 1-64 characters, letters,
// digits and dashes. Anything else never reaches the host or the database.
func validProductID(s string) bool { return productIDRe.MatchString(s) }

// getProduct reads a product by entry id. The price and the rules always come
// from the entry. It returns a message code when the product cannot be sold:
// "gone" for a missing, unpublished or non-product entry (entities.get also
// returns drafts), "error" when the host fails.
func getProduct(id, cur string) (product, string) {
	if !validProductID(id) {
		return product{}, "gone"
	}
	var e entry
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err != nil {
		var he *sdk.HostError
		if errors.As(err, &he) && he.Code == sdk.ErrNotFound {
			return product{}, "gone"
		}
		return product{}, "error"
	}
	p, ok := parseProduct(e, cur)
	if !ok {
		return product{}, "gone"
	}
	if err := variantsFor(&p); err != nil {
		// The price authority stays server side: never sell at the entry
		// price because the variant read failed.
		return product{}, "error"
	}
	return p, ""
}

// parseProduct maps an entry to a product. It is false for an entry that is
// not a published product with a path and a valid price.
func parseProduct(e entry, cur string) (product, bool) {
	if e.SchemaSlug != schemaProduct || e.Status != "published" || e.Path == "" || !validProductID(e.ID) {
		return product{}, false
	}
	price, ok := attrMoney(e.Attributes[kPrice], cur)
	if !ok {
		return product{}, false
	}
	p := product{ID: e.ID, Name: e.Name, Path: e.Path, Price: price}
	p.OptionLabel = cutRunes(attrString(e.Attributes[kOptionLabel]), maxOptionLabel)
	p.Confirm = attrString(e.Attributes[kConfirm])
	p.PickupOnly, _ = e.Attributes[kPickupOnly].(bool)
	p.Rules = cartmath.ParseRules(e.Attributes[kStep], e.Attributes[kMin], e.Attributes[kMaxPerOrder])
	p.SKU = cutRunes(strings.TrimSpace(attrString(e.Attributes["sku"])), maxSKU)
	p.TaxCode = cutRunes(strings.TrimSpace(attrString(e.Attributes[kTaxCode])), maxTaxCode)
	p.WeightG = attrWeight(e.Attributes[kWeight])
	p.Variants = parseVariants(e.Attributes[kVariants], cur, price)
	p.VarExtra = variantExtras(e.Attributes[kVariants])
	p.Specs = parseSpecs(e.Attributes[kSpecs])
	p.Brand = cutRunes(strings.TrimSpace(attrString(e.Attributes[kBrand])), maxBrand)
	p.GTIN = validGTIN(e.Attributes[kGTIN])
	p.Image = imageRef(e.Attributes[kGallery])
	p.Summary = cutRunes(stripHTML(attrString(e.Attributes[kSummary])), maxSummary)
	p.NoWithdrawal, _ = e.Attributes[kNoWithdrawal].(bool)
	if isAbsoluteURL(e.URL) {
		p.URL = e.URL
	}
	p.Terms = e.Terms
	p.PublishedAt, _ = time.Parse(time.RFC3339, e.PublishedAt)
	return p, true
}

func parseVariants(v any, cur string, productPrice int64) []variant {
	rows, _ := v.([]any)
	var out []variant
	seen := map[string]bool{}
	for _, r := range rows {
		m, _ := r.(map[string]any)
		key, _ := m["key"].(string)
		label := cutRunes(strings.TrimSpace(attrString(m["label"])), maxVariantLabel)
		if m == nil || !variantKeyRe.MatchString(key) || seen[key] || label == "" || len(out) >= maxVariants {
			continue
		}
		price := productPrice
		if raw, has := m[kPrice]; has && raw != nil {
			p, ok := attrMoney(raw, cur)
			if !ok {
				continue
			}
			price = p
		}
		seen[key] = true
		out = append(out, variant{Key: key, Label: label, Price: price})
	}
	return out
}

// variantExtras reads the sku and weight of each variant that sets one.
func variantExtras(v any) map[string]varExtra {
	rows, _ := v.([]any)
	out := map[string]varExtra{}
	for _, r := range rows {
		m, _ := r.(map[string]any)
		key, _ := m["key"].(string)
		x := varExtra{
			SKU: cutRunes(strings.TrimSpace(attrString(m["sku"])), maxSKU), WeightG: attrWeight(m[kWeight]),
			GTIN: validGTIN(m[kGTIN]), Image: imageRef(m["image"]),
		}
		if key != "" && (x.SKU != "" || x.WeightG > 0 || x.GTIN != "" || x.Image != "") {
			out[key] = x
		}
	}
	return out
}

func parseSpecs(v any) []spec {
	rows, _ := v.([]any)
	var out []spec
	for _, r := range rows {
		m, _ := r.(map[string]any)
		label, lok := m["label"].(string)
		value, vok := m["value"].(string)
		label, value = strings.TrimSpace(label), strings.TrimSpace(value)
		if !lok || !vok || label == "" || value == "" {
			continue
		}
		if len(out) == maxSpecs {
			break
		}
		out = append(out, spec{cutRunes(label, maxSpecLabel), cutRunes(value, maxSpecValue)})
	}
	return out
}

// attrMoney reads a price attribute as minor units (CONTRACT.md § 18).
func attrMoney(v any, cur string) (int64, bool) {
	text, ok := cartmath.AmountText(v)
	if !ok {
		return 0, false
	}
	return cartmath.MinorUnits(text, cur)
}

func attrString(v any) string {
	s, _ := v.(string)
	return s
}

// cutRunes cuts s to at most n runes.
func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// resolveVariant finds the variant a form names. A product without variants
// takes the empty key only; otherwise the key must equal one of the entry's
// keys. The code is "unknown" for anything else.
func resolveVariant(p product, key string) (variant, string) {
	if len(p.Variants) == 0 {
		if key != "" {
			return variant{}, "unknown"
		}
		v := p.Base
		v.Price = p.Price
		return v, ""
	}
	if !variantKeyRe.MatchString(key) {
		return variant{}, "unknown"
	}
	for _, v := range p.Variants {
		if v.Key == key {
			return v, ""
		}
	}
	return variant{}, "unknown"
}

// resolveOptions finds the variant the option values name (o1 to o3 of the
// form). Every option of the product needs a value ("option"); a value the
// option does not have, or a longer one, is "unknown" without a selection; a
// pair no live variant carries is "unknown" with its selection. sel is the
// selection number (see selectionOf), 0 when none can be named.
func resolveOptions(p product, vals [3]string) (variant, string, int) {
	if !p.Table || len(p.Options) == 0 {
		return variant{}, "unknown", 0
	}
	var idx [3]int
	var tuple [3]string
	missing := false
	for i := range vals {
		v := strings.TrimSpace(vals[i])
		switch {
		case i >= len(p.Options):
			if v != "" {
				return variant{}, "unknown", 0
			}
			idx[i] = 1
		case v == "":
			missing = true
			idx[i] = 1
		default:
			at := -1
			if utf8.RuneCountInString(v) <= maxOptionLabel {
				at = slices.Index(p.Options[i].Values, v)
			}
			if at < 0 {
				return variant{}, "unknown", 0
			}
			idx[i], tuple[i] = at+1, v
		}
	}
	sel := 0
	if idx[0] <= maxOptionValues && idx[1] <= maxOptionValues && idx[2] <= maxOptionValues {
		sel = (idx[0]-1)*maxOptionValues*maxOptionValues + (idx[1]-1)*maxOptionValues + idx[2]
	}
	if missing {
		return variant{}, "option", sel
	}
	for _, v := range p.Variants {
		if v.Opts == tuple {
			return v, "", sel
		}
	}
	return variant{}, "unknown", sel
}

// selectionOf decodes a selection number of resolveOptions into the option
// values it names; false when it names none of this product's.
func selectionOf(p product, n int) ([3]string, bool) {
	var out [3]string
	if n < 1 || n > maxOptionValues*maxOptionValues*maxOptionValues || len(p.Options) == 0 {
		return out, false
	}
	n--
	idx := [3]int{n / (maxOptionValues * maxOptionValues), n / maxOptionValues % maxOptionValues, n % maxOptionValues}
	for i, at := range idx {
		if i >= len(p.Options) {
			if at != 0 {
				return [3]string{}, false
			}
			continue
		}
		if at >= len(p.Options[i].Values) {
			return [3]string{}, false
		}
		out[i] = p.Options[i].Values[at]
	}
	return out, true
}

// sqlStock reads the units available per variant key of one product; an
// untracked row reads -1 (also in sqlStockMany: available and stockState map it).
const sqlStock = `SELECT COALESCE(jsonb_object_agg(variant_key, CASE WHEN tracked THEN on_hand - reserved ELSE -1 END), '{}'::jsonb) FROM stock WHERE product_id = $1`

// readStock returns the available units per variant key ("" for a product
// without variants). A key without a row is not tracked yet.
func readStock(productID string) (map[string]int, error) {
	stock := map[string]int{}
	err := dbJSON(sqlStock, &stock, productID)
	return stock, err
}

// available is the number of units of a variant and whether it is tracked.
// An untracked row (-1 from sqlStock) sells without a limit. With no stock row
// the setting new_product_stock decides: "untracked" sells without a limit,
// anything else is sold out.
func available(stock map[string]int, key, newProductStock string) (avail int, tracked bool) {
	if n, ok := stock[key]; ok {
		if n < 0 {
			return 0, false
		}
		return n, true
	}
	return 0, newProductStock != "untracked"
}

// oversellOf is the oversell rule of a variant key: the table row's, the base
// row's for the key "", else deny. "" is deny.
func oversellOf(p product, key string) string {
	if key == "" {
		return p.Base.Oversell
	}
	for _, v := range p.Variants {
		if v.Key == key {
			return v.Oversell
		}
	}
	return ""
}

// availableFor is available with the variant's oversell rule: a continue
// variant never refuses (tracked is false) and reports backorder when its free
// units are used up.
func availableFor(p product, stock map[string]int, key, newStock string) (avail int, tracked, backorder bool) {
	avail, tracked = available(stock, key, newStock)
	if oversellOf(p, key) != oversellContinue {
		return avail, tracked, false
	}
	return avail, false, tracked && avail <= 0
}

// variantRow is one live row of the variant table as the readers select it.
// The json names are the column names; cost is never selected.
type variantRow struct {
	Key          string `json:"key"`
	Option1      string `json:"option1"`
	Option2      string `json:"option2"`
	Option3      string `json:"option3"`
	Price        *int64 `json:"price"`
	CompareAt    *int64 `json:"compare_at"`
	SKU          string `json:"sku"`
	Barcode      string `json:"barcode"`
	ImageID      string `json:"image_id"`
	TaxClass     string `json:"tax_class"`
	Oversell     string `json:"oversell"`
	OversellText string `json:"oversell_text"`
	WeightG      *int   `json:"weight_g"`
	Position     int    `json:"position"`

	Kind          string `json:"kind"`
	PWYWMin       *int64 `json:"pwyw_min"`
	PWYWSuggested *int64 `json:"pwyw_suggested"`
}

// variantRows is the options and live variants of one product.
type variantRows struct {
	Options  []option     `json:"options"`
	Variants []variantRow `json:"variants"`
}

const variantColumns = `jsonb_build_object('key', v.key, 'option1', v.option1, 'option2', v.option2, 'option3', v.option3,
  'price', v.price, 'compare_at', v.compare_at, 'sku', v.sku, 'barcode', v.barcode, 'weight_g', v.weight_g,
  'image_id', v.image_id, 'tax_class', v.tax_class, 'oversell', v.oversell, 'oversell_text', v.oversell_text,
  'position', v.position, 'kind', v.kind, 'pwyw_min', v.pwyw_min, 'pwyw_suggested', v.pwyw_suggested)`

// sqlVariantsFor reads the options and live variants of product $1 as one cell.
const sqlVariantsFor = `SELECT jsonb_build_object(
  'options', COALESCE((SELECT jsonb_agg(jsonb_build_object('name', o.name, 'values', o.values) ORDER BY o.position)
    FROM product_options o WHERE o.product_id = $1), '[]'::jsonb),
  'variants', COALESCE((SELECT jsonb_agg(` + variantColumns + ` ORDER BY v.position, v.key)
    FROM variants v WHERE v.product_id = $1 AND v.archived_at IS NULL), '[]'::jsonb))`

// sqlVariantsMany is sqlVariantsFor for a JSON array of product ids ($1): the
// one cell is {product_id: {options, variants}}, without the products that
// have no live variant.
const sqlVariantsMany = `SELECT COALESCE(jsonb_object_agg(ids.product_id, jsonb_build_object(
  'options', COALESCE((SELECT jsonb_agg(jsonb_build_object('name', o.name, 'values', o.values) ORDER BY o.position)
    FROM product_options o WHERE o.product_id = ids.product_id), '[]'::jsonb),
  'variants', (SELECT jsonb_agg(` + variantColumns + ` ORDER BY v.position, v.key)
    FROM variants v WHERE v.product_id = ids.product_id AND v.archived_at IS NULL))), '{}'::jsonb)
  FROM (SELECT DISTINCT product_id FROM variants
    WHERE product_id IN (SELECT jsonb_array_elements_text($1::jsonb)) AND archived_at IS NULL) ids`

// variantsFor lets the variant table override the entry's variants of p. A
// product without live rows keeps the entry data.
func variantsFor(p *product) error {
	var rows variantRows
	if err := dbJSON(sqlVariantsFor, &rows, p.ID); err != nil {
		return err
	}
	applyVariantRows(p, rows)
	return nil
}

// variantsForMany is variantsFor for a list, one statement per stockChunk
// products.
func variantsForMany(ps []product) error {
	for start := 0; start < len(ps); start += stockChunk {
		chunk := ps[start:min(start+stockChunk, len(ps))]
		ids := make([]string, len(chunk))
		for i := range chunk {
			ids[i] = chunk[i].ID
		}
		arg, err := json.Marshal(ids)
		if err != nil {
			return err
		}
		part := map[string]variantRows{}
		if err := dbJSON(sqlVariantsMany, &part, string(arg)); err != nil {
			return err
		}
		for i := range chunk {
			if rows, ok := part[chunk[i].ID]; ok {
				applyVariantRows(&chunk[i], rows)
			}
		}
	}
	return nil
}

// applyVariantRows replaces the entry variants of p with the table rows. The
// row without a key carries the facts of a product without options. A NULL
// price, weight or barcode inherits from the product.
func applyVariantRows(p *product, r variantRows) {
	if len(r.Variants) == 0 {
		return
	}
	p.Options, p.Table = r.Options, true
	p.Variants, p.VarExtra = nil, map[string]varExtra{}
	for _, row := range r.Variants {
		v := variant{
			Key: row.Key, Price: p.Price, Opts: [3]string{row.Option1, row.Option2, row.Option3},
			Oversell: row.Oversell, OversellText: row.OversellText, Position: row.Position,
		}
		if row.Price != nil {
			v.Price = *row.Price
		}
		if row.Kind == kindDigital || row.Kind == kindGiftCard {
			v.Kind = row.Kind
		}
		if row.PWYWMin != nil {
			v.PWYWMin = row.PWYWMin
			if row.PWYWSuggested != nil {
				v.PWYWSuggested = *row.PWYWSuggested
			}
		}
		if row.CompareAt != nil {
			v.CompareAt = *row.CompareAt
		}
		x := varExtra{SKU: row.SKU, GTIN: validGTIN(row.Barcode), TaxClass: row.TaxClass}
		if row.WeightG != nil {
			x.WeightG = *row.WeightG
		}
		if row.Key == "" {
			p.Base = v
			p.Price = v.Price
			p.SKU = cmp.Or(x.SKU, p.SKU)
			p.GTIN = cmp.Or(x.GTIN, p.GTIN)
			if row.WeightG != nil {
				p.WeightG = x.WeightG
			}
			if x.TaxClass != "" {
				p.VarExtra[""] = varExtra{TaxClass: x.TaxClass}
			}
			continue
		}
		if len(p.Variants) >= variantsCap {
			break
		}
		var parts []string
		for _, o := range v.Opts {
			if o != "" {
				parts = append(parts, o)
			}
		}
		v.Label = cutRunes(strings.Join(parts, " / "), maxVariantLabel)
		p.Variants = append(p.Variants, v)
		if x.SKU != "" || x.WeightG > 0 || x.GTIN != "" || x.TaxClass != "" {
			p.VarExtra[row.Key] = x
		}
	}
}
