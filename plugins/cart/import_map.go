package main

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

const (
	maxImportRows   = 2000  // CSV rows of one import
	maxEntryPayload = 56000 // one entry must fit one run batch
	maxSlugLen      = 100
	maxWooAttrs     = 6 // attribute columns read; validateOptions refuses more than maxOptions
)

type importSource string

const (
	sourceShopify     importSource = "shopify"
	sourceWooCommerce importSource = "woocommerce"
)

type importOption struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

// importVariant is one sellable row. Values are its option values in option
// order, empty for a product without options.
type importVariant struct {
	Values    []string `json:"values"`
	Price     *int64   `json:"price,omitempty"`
	CompareAt *int64   `json:"compare_at,omitempty"`
	Cost      *int64   `json:"cost,omitempty"`
	SKU       string   `json:"sku,omitempty"`
	WeightG   *int     `json:"weight_g,omitempty"`
	Tracked   bool     `json:"tracked"`
	Qty       int      `json:"qty"`
}

type importProduct struct {
	Slug     string          `json:"slug"`
	Name     string          `json:"name"`
	Line     int             `json:"line"` // first CSV line
	Entry    map[string]any  `json:"entry"`
	Options  []importOption  `json:"options"`
	Variants []importVariant `json:"variants"`
	Images   int             `json:"images"`
}

type importSkip struct {
	Line   int    `json:"line"`
	Ref    string `json:"ref"`
	Reason string `json:"reason"`
}

// csvRow is one CSV row read through the header.
type csvRow struct {
	cols map[string]int
	cell []string
	line int
}

func (r csvRow) get(name string) string {
	if i, ok := r.cols[strings.ToLower(name)]; ok && i < len(r.cell) {
		return strings.TrimSpace(r.cell[i])
	}
	return ""
}

// rawGet is get without trimming (HTML bodies are kept as they are).
func (r csvRow) rawGet(name string) string {
	if i, ok := r.cols[strings.ToLower(name)]; ok && i < len(r.cell) {
		return r.cell[i]
	}
	return ""
}

// itemError is the reason one product is skipped and the CSV line it is on.
type itemError struct {
	line   int
	reason string
}

// mapImport maps one group of rows (a header, whole product groups and the CSV
// line of each row) into products and skipped rows. It is pure: the dry run
// and the commit use the same call. A slug taken inside the call gets "-2",
// "-3" and so on.
func mapImport(src importSource, header []string, rows [][]string, lines []int, cur string) ([]importProduct, []importSkip) {
	return mapImportTaken(src, header, rows, lines, cur, nil)
}

// mapImportTaken is mapImport with slugs an earlier part of the same import
// already holds.
func mapImportTaken(src importSource, header []string, rows [][]string, lines []int, cur string, taken []string) ([]importProduct, []importSkip) {
	cols := map[string]int{}
	for i, h := range header {
		k := strings.ToLower(strings.TrimSpace(h))
		if _, dup := cols[k]; !dup && k != "" {
			cols[k] = i
		}
	}
	rs := make([]csvRow, len(rows))
	for i, c := range rows {
		line := i + 2
		if i < len(lines) {
			line = lines[i]
		}
		rs[i] = csvRow{cols: cols, cell: c, line: line}
	}
	m := &importMapper{cur: strings.ToUpper(cur), taken: map[string]bool{}}
	for _, s := range taken {
		m.taken[s] = true
	}
	switch src {
	case sourceShopify:
		m.shopify(rs)
	case sourceWooCommerce:
		m.woo(rs)
	default:
		for _, r := range rs {
			m.skips = append(m.skips, importSkip{Line: r.line, Reason: "unknown source"})
		}
	}
	return m.products, m.skips
}

type importMapper struct {
	cur      string
	taken    map[string]bool
	products []importProduct
	skips    []importSkip
}

func (m *importMapper) skip(line int, ref, reason string) {
	m.skips = append(m.skips, importSkip{Line: line, Ref: ref, Reason: reason})
}

// slug returns the slugified base, made unique inside this import.
func (m *importMapper) slug(base string) string {
	s := slugify(base)
	if s == "" {
		s = "product"
	}
	key := s
	for i := 2; m.taken[key]; i++ {
		suffix := "-" + strconv.Itoa(i)
		key = strings.TrimRight(s[:min(len(s), maxSlugLen-len(suffix))], "-") + suffix
	}
	m.taken[key] = true
	return key
}

// slugify is lower case a-z0-9 and dashes, at most maxSlugLen.
func slugify(s string) string {
	s = strings.Trim(slugGap.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > maxSlugLen {
		s = strings.Trim(s[:maxSlugLen], "-")
	}
	return s
}

// money reads a price cell. ok is false for text that is no amount.
func (m *importMapper) money(text string) (*int64, bool) {
	if text == "" {
		return nil, true
	}
	n, ok := cartmath.MinorUnits(text, m.cur)
	if !ok {
		return nil, false
	}
	return &n, true
}

// Bounds that keep a staged value inside its column: import_items.name is 200
// characters, variants.weight_g tops out at 1e8 and the stock cast is an integer.
const (
	maxImportName    = 200
	maxImportWeightG = 100000000
	maxImportQty     = math.MaxInt32
)

// atoiOr0 reads a quantity: not a number or negative is 0, above maxImportQty is cut to it.
func atoiOr0(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return 0
	}
	return min(n, maxImportQty)
}

// decimal writes minor units as the decimal number of an entry attribute.
func (m *importMapper) decimal(minor int64) json.Number {
	return json.Number(cartmath.Decimal(minor, m.cur))
}

// draft is one product before its checks.
type draft struct {
	ref      string
	name     string
	line     int
	details  string
	summary  string
	names    []string // option names, "" slots dropped by the caller
	variants []draftVariant
	images   int
}

type draftVariant struct {
	line  int
	price string
	cmp   string
	cost  string
	v     importVariant
}

// finish runs the checks in a fixed order and adds the product or a skip.
// slugBase names the slug; valueOrder lists preferred option value order.
func (m *importMapper) finish(d draft, slugBase string, valueOrder [][]string) {
	if d.name == "" {
		m.skip(d.line, d.ref, "no title")
		return
	}
	if r := []rune(d.name); len(r) > maxImportName {
		d.name = strings.TrimSpace(string(r[:maxImportName])) // import_items.name allows 200 characters
	}
	if len(d.variants) > variantsCap {
		m.skip(d.line, d.ref, "more than "+strconv.Itoa(variantsCap)+" variants")
		return
	}
	for i := range d.variants {
		dv := &d.variants[i]
		for _, f := range []struct {
			text string
			dst  **int64
		}{{dv.price, &dv.v.Price}, {dv.cmp, &dv.v.CompareAt}, {dv.cost, &dv.v.Cost}} {
			p, ok := m.money(f.text)
			if !ok {
				m.skip(dv.line, d.ref, "price "+f.text+" is not a number")
				return
			}
			*f.dst = p
		}
		if dv.v.Price == nil {
			m.skip(dv.line, d.ref, "price is missing")
			return
		}
		if c := dv.v.CompareAt; c != nil && *c <= *dv.v.Price {
			dv.v.CompareAt = nil
		}
	}
	opts := buildImportOptions(d, valueOrder)
	checked := make([]option, len(opts))
	for i, o := range opts {
		checked[i] = option{Name: o.Name, Values: append([]string(nil), o.Values...)}
	}
	if msg := validateOptions(checked); msg != "" {
		m.skip(d.line, d.ref, msg)
		return
	}
	seen := map[string]bool{}
	for _, dv := range d.variants {
		k := strings.ToLower(strings.Join(dv.v.Values, "\x00"))
		if seen[k] {
			m.skip(d.line, d.ref, "duplicate option values")
			return
		}
		seen[k] = true
	}

	vs := make([]importVariant, len(d.variants))
	low := 0
	for i, dv := range d.variants {
		vs[i] = dv.v
		if *dv.v.Price < *d.variants[low].v.Price {
			low = i
		}
	}
	p := importProduct{Name: d.name, Line: d.line, Options: opts, Variants: vs, Images: d.images}
	best := vs[low]
	entry := map[string]any{"price": m.decimal(*best.Price)}
	if best.CompareAt != nil {
		entry["compare_at_price"] = m.decimal(*best.CompareAt)
	}
	if d.details != "" {
		entry["details"] = d.details
	}
	if d.summary != "" {
		entry["summary"] = d.summary
	}
	if len(vs) == 1 {
		if best.SKU != "" && utf8.RuneCountInString(best.SKU) <= 64 {
			entry["sku"] = best.SKU
		}
		if best.WeightG != nil {
			entry["weight_g"] = *best.WeightG
		}
	}
	p.Entry = entry
	raw, _ := json.Marshal(entry)
	if len(raw)+len(d.name)+len(slugBase) > maxEntryPayload {
		m.skip(d.line, d.ref, "description too long")
		return
	}
	p.Slug = m.slug(slugBase)
	m.products = append(m.products, p)
}

// buildImportOptions makes the options out of the option names and the values
// the variants use, preferred order first, then order of appearance.
func buildImportOptions(d draft, valueOrder [][]string) []importOption {
	opts := make([]importOption, len(d.names))
	for i, n := range d.names {
		opts[i].Name = n
		seen := map[string]bool{}
		used := map[string]bool{}
		for _, dv := range d.variants {
			if i < len(dv.v.Values) {
				used[strings.ToLower(dv.v.Values[i])] = true
			}
		}
		add := func(v string) {
			k := strings.ToLower(v)
			if !seen[k] {
				seen[k] = true
				opts[i].Values = append(opts[i].Values, v)
			}
		}
		if i < len(valueOrder) {
			for _, v := range valueOrder[i] {
				if used[strings.ToLower(v)] {
					add(v)
				}
			}
		}
		for _, dv := range d.variants {
			if i < len(dv.v.Values) {
				add(dv.v.Values[i])
			}
		}
	}
	return opts
}

// ---- Shopify ----

type shopifyGroup struct {
	handle string
	rows   []csvRow
}

func (m *importMapper) shopify(rows []csvRow) {
	var groups []*shopifyGroup
	byHandle := map[string]*shopifyGroup{}
	for _, r := range rows {
		h := r.get("Handle")
		if h == "" {
			if len(groups) == 0 {
				m.skip(r.line, "", "no handle")
				continue
			}
			g := groups[len(groups)-1]
			g.rows = append(g.rows, r)
			continue
		}
		g := byHandle[h]
		if g == nil {
			g = &shopifyGroup{handle: h}
			byHandle[h] = g
			groups = append(groups, g)
		}
		g.rows = append(g.rows, r)
	}
	for _, g := range groups {
		m.shopifyProduct(g)
	}
}

func (m *importMapper) shopifyProduct(g *shopifyGroup) {
	first := g.rows[0]
	d := draft{ref: g.handle, line: first.line, details: first.rawGet("Body (HTML)")}
	if strings.TrimSpace(d.details) == "" {
		d.details = ""
	}
	for _, r := range g.rows {
		if d.name == "" {
			d.name = r.get("Title")
		}
		if r.get("Image Src") != "" {
			d.images++
		}
	}
	if strings.EqualFold(first.get("Status"), "archived") {
		m.skip(first.line, g.handle, "archived")
		return
	}
	// "Title" with "Default Title" is Shopify's way to say: no options.
	for n := 1; n <= 3; n++ {
		name := first.get("Option" + strconv.Itoa(n) + " Name")
		if name == "" || (n == 1 && strings.EqualFold(name, "Title") && strings.EqualFold(first.get("Option1 Value"), "Default Title")) {
			continue
		}
		d.names = append(d.names, name)
	}
	for i, r := range g.rows {
		if i > 0 && r.get("Option1 Value") == "" && r.get("Variant Price") == "" && r.get("Variant SKU") == "" {
			continue // an image-only row
		}
		dv := draftVariant{
			line:  r.line,
			price: r.get("Variant Price"),
			cmp:   r.get("Variant Compare At Price"),
			cost:  r.get("Cost per item"),
		}
		for n := range d.names {
			dv.v.Values = append(dv.v.Values, r.get("Option"+strconv.Itoa(n+1)+" Value"))
		}
		dv.v.SKU = r.get("Variant SKU")
		if g, err := strconv.Atoi(r.get("Variant Grams")); err == nil && g >= 0 && g <= maxImportWeightG {
			dv.v.WeightG = &g
		}
		dv.v.Tracked = strings.EqualFold(r.get("Variant Inventory Tracker"), "shopify")
		dv.v.Qty = atoiOr0(r.get("Variant Inventory Qty"))
		d.variants = append(d.variants, dv)
	}
	m.finish(d, g.handle, nil)
}

// ---- WooCommerce ----

type wooParent struct {
	row        csvRow
	variations []csvRow
}

func wooType(r csvRow) string {
	for _, t := range strings.Split(strings.ToLower(r.get("Type")), ",") {
		switch t = strings.TrimSpace(t); t {
		case "simple", "variable", "variation":
			return t
		}
	}
	return ""
}

func (m *importMapper) woo(rows []csvRow) {
	var order []*wooParent
	byRef := map[string]*wooParent{}
	var variations []csvRow
	for _, r := range rows {
		switch wooType(r) {
		case "simple":
			order = append(order, &wooParent{row: r})
		case "variable":
			p := &wooParent{row: r}
			order = append(order, p)
			if id := r.get("ID"); id != "" {
				byRef["id:"+id] = p
			}
			if sku := r.get("SKU"); sku != "" {
				byRef[sku] = p
			}
		case "variation":
			variations = append(variations, r)
		default:
			m.skip(r.line, wooRef(r), "type "+r.get("Type")+" is not supported")
		}
	}
	// A variation can come before its parent: attach once every parent is known.
	for _, v := range variations {
		parent := v.get("Parent")
		p := byRef[parent]
		if p == nil {
			m.skip(v.line, parent, "unknown parent")
			continue
		}
		p.variations = append(p.variations, v)
	}
	for _, p := range order {
		m.wooProduct(p)
	}
}

func wooRef(r csvRow) string {
	if sku := r.get("SKU"); sku != "" {
		return sku
	}
	if n := r.get("Name"); n != "" {
		return n
	}
	return r.get("ID")
}

// wooVariantPrice sets the price from the row: the sale price when set (the
// regular price then is the compare-at price), else the regular price.
func (m *importMapper) wooVariantPrice(dv draftVariant, r csvRow) draftVariant {
	regular, sale := r.get("Regular price"), r.get("Sale price")
	if sale != "" {
		dv.price, dv.cmp = sale, regular
	} else {
		dv.price, dv.cmp = regular, ""
	}
	return dv
}

func (m *importMapper) wooVariant(r csvRow, values []string) draftVariant {
	dv := m.wooVariantPrice(draftVariant{line: r.line}, r)
	dv.v.Values = values
	dv.v.SKU = r.get("SKU")
	kg := r.get("Weight (kg)")
	if kg == "" {
		kg = r.get("Weight")
	}
	if kg != "" {
		if f, err := strconv.ParseFloat(kg, 64); err == nil && f >= 0 && f <= maxImportWeightG/1000 {
			g := int(math.Round(f * 1000))
			dv.v.WeightG = &g
		}
	}
	if r.get("Manage stock?") == "1" {
		dv.v.Tracked = true
		if f, err := strconv.ParseFloat(r.get("Stock"), 64); err == nil && f > 0 && f < 1e9 {
			dv.v.Qty = int(f)
		}
	}
	return dv
}

func (m *importMapper) wooProduct(p *wooParent) {
	r := p.row
	d := draft{
		ref:     wooRef(r),
		name:    r.get("Name"),
		line:    r.line,
		details: r.rawGet("Description"),
		summary: stripHTML(r.rawGet("Short description")),
	}
	if strings.TrimSpace(d.details) == "" {
		d.details = ""
	}
	d.images = countImages(r.get("Images"))
	if wooType(r) == "simple" {
		d.variants = []draftVariant{m.wooVariant(r, nil)}
		m.finish(d, d.name, nil)
		return
	}
	var order [][]string
	var attrs []int
	for n := 1; n <= maxWooAttrs; n++ {
		name := r.get("Attribute " + strconv.Itoa(n) + " name")
		if name == "" {
			continue
		}
		attrs = append(attrs, n)
		d.names = append(d.names, name)
		var vals []string
		for _, v := range strings.Split(r.get("Attribute "+strconv.Itoa(n)+" value(s)"), ", ") {
			if v = strings.TrimSpace(v); v != "" {
				vals = append(vals, v)
			}
		}
		order = append(order, vals)
	}
	if len(p.variations) == 0 {
		m.skip(r.line, d.ref, "no variations")
		return
	}
	for _, v := range p.variations {
		values := make([]string, len(attrs))
		for i, n := range attrs {
			values[i] = v.get("Attribute " + strconv.Itoa(n) + " value(s)")
		}
		dv := m.wooVariant(v, values)
		if dv.price == "" { // a variation without a price takes its parent's
			dv = m.wooVariantPrice(dv, r)
		}
		d.variants = append(d.variants, dv)
		d.images += countImages(v.get("Images"))
	}
	m.finish(d, d.name, order)
}

func countImages(text string) int {
	n := 0
	for _, u := range strings.Split(text, ",") {
		if strings.TrimSpace(u) != "" {
			n++
		}
	}
	return n
}
