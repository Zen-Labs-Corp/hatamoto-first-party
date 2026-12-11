package main

import (
	"errors"
	"regexp"
	"strings"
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
}

// variant is one choice of a product. Price is in minor units.
type variant struct {
	Key, Label string
	Price      int64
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

	// Discovery facts: the absolute entity url, brand, gtin, first image, summary, terms.
	URL, Brand, GTIN, Image, Summary string
	Terms                            []sdk.EntityTerm
	NoWithdrawal                     bool // the product has no right of withdrawal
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
		return variant{Price: p.Price}, ""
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
