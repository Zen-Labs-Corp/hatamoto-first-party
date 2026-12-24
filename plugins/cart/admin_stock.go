package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// The Stock screen: one row per variant of every product, with the stock row
// and the units sitting in live carts beside it.

const (
	listPageSize = 100
	listMaxPages = 20

	stateUntracked = "untracked"
	stateUnset     = "unset"
	stateSoldOut   = "sold out"
	stateLow       = "low"
	stateOK        = "ok"
)

// listedProduct is a product entry of any status, as the Stock screen needs it.
type listedProduct struct {
	ID, Name, Status, SKU string
	Variants              []variant
	Extra                 map[string]varExtra
	Table                 bool // variants come from the variant table
	Rules                 cartmath.Rules
	WeightG               int
}

// stockRow is one line of the Stock screen.
type stockRow struct {
	ProductID     string `json:"product_id"`
	Product       string `json:"product"`
	Status        string `json:"status"`
	VariantKey    string `json:"variant_key"`
	Variant       string `json:"variant"`
	SKU           string `json:"sku"`
	State         string `json:"state"`
	Tracked       bool   `json:"tracked"`
	OnHand        *int   `json:"on_hand"`
	Reserved      int    `json:"reserved"`
	InCarts       int    `json:"in_carts"`
	RulesConflict bool   `json:"rules_conflict"`
	NoWeight      bool   `json:"no_weight"`
}

// sqlAdminStock reads every stock row and the units in carts changed since $1.
// A cart with a live hold is left out: its units are already in reserved.
const sqlAdminStock = `SELECT jsonb_build_object(
  'stock', COALESCE((SELECT jsonb_agg(jsonb_build_object('p', product_id, 'v', variant_key, 'on_hand', on_hand, 'reserved', reserved, 'tracked', tracked)) FROM stock), '[]'::jsonb),
  'carts', COALESCE((SELECT jsonb_agg(jsonb_build_object('p', l.product_id, 'v', l.variant_key, 'q', l.q)) FROM
     (SELECT cl.product_id, cl.variant_key, sum(cl.qty)::int AS q FROM cart_lines cl JOIN carts c ON c.id = cl.cart_id
      WHERE c.updated_at > $1::timestamptz
        AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.cart_id = c.id AND o.hold_state = 'held')
      GROUP BY 1, 2) l), '[]'::jsonb))`

type stockCell struct {
	Product  string `json:"p"`
	Variant  string `json:"v"`
	OnHand   int    `json:"on_hand"`
	Reserved int    `json:"reserved"`
	Tracked  bool   `json:"tracked"`
}

type stockRead struct {
	Stock []stockCell `json:"stock"`
	Carts []struct {
		Product string `json:"p"`
		Variant string `json:"v"`
		Qty     int    `json:"q"`
	} `json:"carts"`
}

// listAllProducts reads every product entry, whatever its status: one host call
// per page of 100, at most 20 pages.
func listAllProducts() ([]listedProduct, error) {
	var out []listedProduct
	cursor := ""
	for page := 0; page < listMaxPages; page++ {
		args := map[string]any{"schema_slug": schemaProduct, "limit": listPageSize}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items      []entry `json:"items"`
			NextCursor string  `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			return nil, err
		}
		for _, e := range res.Items {
			if lp, ok := listedFrom(e); ok {
				out = append(out, lp)
			}
		}
		if res.NextCursor == "" {
			break
		}
		cursor = res.NextCursor
	}
	if err := withTableVariants(out); err != nil {
		return nil, err
	}
	return out, nil
}

// listedFrom reads one product entry; ok is false for another schema or an id
// the plugin does not accept.
func listedFrom(e entry) (listedProduct, bool) {
	if (e.SchemaSlug != "" && e.SchemaSlug != schemaProduct) || !validProductID(e.ID) {
		return listedProduct{}, false
	}
	return listedProduct{
		ID: e.ID, Name: e.Name, Status: e.Status,
		WeightG:  attrWeight(e.Attributes[kWeight]),
		SKU:      cutRunes(strings.TrimSpace(attrString(e.Attributes["sku"])), maxSKU),
		Variants: looseVariants(e.Attributes[kVariants]),
		Extra:    variantExtras(e.Attributes[kVariants]),
		Rules:    cartmath.ParseRules(e.Attributes[kStep], e.Attributes[kMin], e.Attributes[kMaxPerOrder]),
	}, true
}

// withTableVariants lets the plugin's variant rows override the entry
// variants of products, read once per chunk of products.
func withTableVariants(products []listedProduct) error {
	ps := make([]product, len(products))
	for i, lp := range products {
		ps[i] = product{ID: lp.ID, Variants: lp.Variants}
	}
	if err := variantsForMany(ps); err != nil {
		return err
	}
	for i, p := range ps {
		if p.Table {
			products[i].Variants, products[i].Extra, products[i].Table = p.Variants, p.VarExtra, true
		}
	}
	return nil
}

// looseVariants reads the key and label of each variant and ignores its
// price: a product without a price still lists, and a variant with a bad
// price still gets its stock counted.
func looseVariants(v any) []variant {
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
		seen[key] = true
		out = append(out, variant{Key: key, Label: label})
	}
	return out
}

// variantState is the state word of a variant. have is false for a variant
// without a stock row, where new_product_stock decides.
func variantState(c stockCell, have bool, s settings) string {
	switch {
	case !have && s.NewStock == "untracked":
		return stateUnset
	case !have:
		return stateSoldOut
	case !c.Tracked:
		return stateUntracked
	case c.OnHand-c.Reserved <= 0:
		return stateSoldOut
	case c.OnHand-c.Reserved <= s.LowStock:
		return stateLow
	}
	return stateOK
}

// buildStock joins the product list with the stock rows. Rows of a product or
// variant that is no longer listed come last, named "(removed)".
func buildStock(products []listedProduct, rd stockRead, s settings) ([]stockRow, int) {
	byKey := map[[2]string]stockCell{}
	for _, c := range rd.Stock {
		byKey[[2]string{c.Product, c.Variant}] = c
	}
	inCarts := map[[2]string]int{}
	for _, c := range rd.Carts {
		inCarts[[2]string{c.Product, c.Variant}] += c.Qty
	}
	used := map[[2]string]bool{}
	var rows []stockRow
	low := 0
	add := func(row stockRow, c stockCell, have bool) {
		k := [2]string{row.ProductID, row.VariantKey}
		used[k] = true
		row.State = variantState(c, have, s)
		row.Tracked = !have && s.NewStock != "untracked" || have && c.Tracked
		row.InCarts = inCarts[k]
		if have {
			n := c.OnHand
			row.OnHand, row.Reserved = &n, c.Reserved
			row.InCarts += c.Reserved // units in open checkouts count as in carts (plan D18)
			if c.Tracked && c.OnHand-c.Reserved <= s.LowStock {
				low++
			}
		}
		rows = append(rows, row)
	}
	for _, p := range products {
		conflict := cartmath.RulesConflict(p.Rules)
		keys := p.Variants
		if len(keys) == 0 {
			keys = []variant{{}}
		}
		for _, v := range keys {
			sku := p.SKU
			if x := p.Extra[v.Key]; x.SKU != "" {
				sku = x.SKU
			}
			c, have := byKey[[2]string{p.ID, v.Key}]
			add(stockRow{ProductID: p.ID, Product: p.Name, Status: p.Status, VariantKey: v.Key, Variant: v.Label,
				SKU: sku, RulesConflict: conflict}, c, have)
		}
	}
	for _, c := range rd.Stock {
		if k := [2]string{c.Product, c.Variant}; !used[k] {
			add(stockRow{ProductID: c.Product, Product: "(removed)", VariantKey: c.Variant}, c, true)
		}
	}
	return rows, low
}

// hasWeightRate reports that an active zone prices a rate by weight. A zones
// read error counts as none: the flag is a hint and fails open.
func hasWeightRate() bool {
	zs, err := loadZones()
	if err != nil {
		return false
	}
	for _, z := range zs {
		for _, r := range z.Rates {
			if r.Kind == cartmath.KindWeight {
				return true
			}
		}
	}
	return false
}

// markNoWeight flags the rows whose weight is 0 when a weight rate is active:
// such a line adds nothing to a weight-priced delivery.
func markNoWeight(rows []stockRow, products []listedProduct) {
	if !hasWeightRate() {
		return
	}
	weightless := map[[2]string]bool{}
	for _, p := range products {
		keys := p.Variants
		if len(keys) == 0 {
			keys = []variant{{}}
		}
		for _, v := range keys {
			w := p.WeightG
			if x := p.Extra[v.Key]; x.WeightG > 0 {
				w = x.WeightG
			}
			weightless[[2]string{p.ID, v.Key}] = w == 0
		}
	}
	for i := range rows {
		rows[i].NoWeight = weightless[[2]string{rows[i].ProductID, rows[i].VariantKey}]
	}
}

// serveStock answers GET /admin/stock: one list call per page and one
// database call.
func serveStock(sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := readSettings()
	if err != nil {
		return unavailable()
	}
	products, err := listAllProducts()
	if err != nil {
		logStep("stock list", err)
		return failReply(503, "The product list could not be read; try again.")
	}
	var rd stockRead
	if err := dbJSON(sqlAdminStock, &rd, cutoff()); err != nil {
		return unavailable()
	}
	rows, low := buildStock(products, rd, s)
	markNoWeight(rows, products)
	if rows == nil {
		rows = []stockRow{}
	}
	return jsonReply(200, map[string]any{"ok": true, "rows": rows, "low": low,
		"threshold": s.LowStock, "hour": s.LowStockHour, "new_product_stock": s.NewStock})
}

// maxOnHand is the largest count the screen sets.
const maxOnHand = 99999

type stockInput struct {
	ProductID  string `json:"product_id"`
	VariantKey string `json:"variant_key"`
	OnHand     *int   `json:"on_hand"`
	Was        *int   `json:"was"`
	Track      bool   `json:"track"`
}

// heldMessage tells the owner how many units open checkouts hold.
func heldMessage(n int) string {
	if n == 1 {
		return "1 is held in an open checkout"
	}
	return fmt.Sprintf("%d are held in open checkouts", n)
}

// stockMove is one entry of a variant's stock history.
type stockMove struct {
	Delta  int       `json:"delta"`
	Reason string    `json:"reason"`
	Ref    string    `json:"ref"`
	Actor  string    `json:"actor"`
	At     time.Time `json:"at"`
}

// sqlMoves reads the newest 20 moves of each variant of product $1, newest
// first, as an object keyed by variant key (null when there are none).
const sqlMoves = `SELECT jsonb_object_agg(variant_key, m) FROM (
  SELECT variant_key, jsonb_agg(jsonb_build_object('delta', delta, 'reason', reason, 'ref', ref, 'actor', actor, 'at', at) ORDER BY at DESC, id DESC) AS m
  FROM (SELECT *, row_number() OVER (PARTITION BY variant_key ORDER BY at DESC, id DESC) AS rn FROM stock_moves WHERE product_id = $1) x
  WHERE rn <= 20 GROUP BY variant_key) y`

// readMoves returns the newest 20 stock moves per variant key of a product.
func readMoves(productID string) (map[string][]stockMove, error) {
	var moves map[string][]stockMove
	if err := dbJSON(sqlMoves, &moves, productID); err != nil {
		return nil, err
	}
	if moves == nil {
		moves = map[string][]stockMove{}
	}
	return moves, nil
}

// serveStockPost answers POST /admin/stock: it sets the on-hand count of one
// variant, or stops tracking it. The statement refuses a count below the held
// units, so the database CHECK is never reached from this screen.
func serveStockPost(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in stockInput
	if decodeBody(r, &in) != "" {
		return failReply(400, "bad request")
	}
	if !validProductID(in.ProductID) || (in.VariantKey != "" && !variantKeyRe.MatchString(in.VariantKey)) {
		return failReply(400, "bad request")
	}
	onHand := 0
	if in.OnHand != nil {
		onHand = *in.OnHand
	}
	if (in.Track && in.OnHand == nil) || onHand < 0 || onHand > maxOnHand || (in.Was != nil && *in.Was < 0) {
		return failReply(400, "Enter a whole number from 0 to 99999.")
	}
	res, err := setStock(in.ProductID, in.VariantKey, onHand, in.Track, in.Was, r.User.ID)
	if stockRefused(err) {
		return failReply(409, "Some units are held in open checkouts")
	}
	if err != nil {
		return unavailable()
	}
	if !res.Done {
		sawIt := res.Existed && res.OnHand != nil && in.Was != nil && *in.Was == *res.OnHand
		if sawIt && ((in.Track && onHand < res.Reserved) || (!in.Track && res.Reserved > 0)) {
			m := failBody(heldMessage(res.Reserved))
			m["reserved"] = res.Reserved
			return jsonReply(409, m)
		}
		cur := 0
		if res.OnHand != nil {
			cur = *res.OnHand
		}
		m := failBody(fmt.Sprintf("Stock changed to %d; reload.", cur))
		m["on_hand"] = cur
		return jsonReply(409, m)
	}
	if !in.Track && res.OnHand != nil {
		onHand = *res.OnHand
	}
	return jsonReply(200, map[string]any{"ok": true, "on_hand": onHand, "tracked": in.Track})
}
