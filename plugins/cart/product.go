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
	ID         string         `json:"id"`
	SchemaSlug string         `json:"schema_slug"`
	Slug       string         `json:"slug"`
	Name       string         `json:"name"`
	Status     string         `json:"status"`
	Path       string         `json:"path"`
	Attributes map[string]any `json:"attributes"`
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
}

// varExtra is what a variant overrides of its product for the order lines.
type varExtra struct {
	SKU     string
	WeightG int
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
		x := varExtra{SKU: cutRunes(strings.TrimSpace(attrString(m["sku"])), maxSKU), WeightG: attrWeight(m[kWeight])}
		if key != "" && (x.SKU != "" || x.WeightG > 0) {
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

// sqlStock reads the units available per variant key of one product. This
// plugin never writes the table.
const sqlStock = `SELECT COALESCE(jsonb_object_agg(variant_key, on_hand - reserved), '{}'::jsonb) FROM stock WHERE product_id = $1`

// readStock returns the available units per variant key ("" for a product
// without variants). A key without a row is not tracked yet.
func readStock(productID string) (map[string]int, error) {
	stock := map[string]int{}
	err := dbJSON(sqlStock, &stock, productID)
	return stock, err
}

// available is the number of units of a variant and whether it is tracked.
// With no stock row the setting new_product_stock decides: "untracked" sells
// without a limit, anything else is sold out.
func available(stock map[string]int, key, newProductStock string) (avail int, tracked bool) {
	if n, ok := stock[key]; ok {
		return n, true
	}
	return 0, newProductStock != "untracked"
}
