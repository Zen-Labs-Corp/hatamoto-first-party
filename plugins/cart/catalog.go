package main

import (
	"encoding/json"
	"errors"

	"hatamoto.dev/sdk"
)

// Catalogue reads for the surfaces that show many products (builder source,
// feed) or none of the visitor's data (JSON-LD, availability func).

const (
	listLimit      = 100 // entities.list page size
	listRetryLimit = 25  // one retry when a page is too large (2 MiB cap)
	stockChunk     = 200 // product ids per stock statement
)

// sqlStockMany reads the sellable units of many products in one statement.
// $1 is a JSON array of product ids; the one cell is {product_id: {variant_key: units}}, -1 for an untracked row
// (as sqlStock).
const sqlStockMany = `SELECT COALESCE(jsonb_object_agg(product_id, m), '{}'::jsonb) FROM (
  SELECT product_id, jsonb_object_agg(variant_key, CASE WHEN tracked THEN on_hand - reserved ELSE -1 END) AS m FROM stock
  WHERE product_id IN (SELECT jsonb_array_elements_text($1::jsonb)) GROUP BY product_id) s`

// sqlStockVersion names the state of the whole stock table in one text: any
// stock write changes a count, a sum or the newest updated_at (every writer
// sets it; nothing deletes stock rows). Views that read stock key their cache
// on it.
const sqlStockVersion = `SELECT to_jsonb(concat_ws(':', count(*), COALESCE(sum(on_hand), 0), COALESCE(sum(reserved), 0),
  count(*) FILTER (WHERE tracked), COALESCE(max(updated_at)::text, ''))) FROM stock`

// stockVersion reads sqlStockVersion.
func stockVersion() (string, error) {
	var v string
	err := dbJSON(sqlStockVersion, &v)
	return v, err
}

// listQuery narrows listProducts to one term.
type listQuery struct{ TermKind, TermSlug string }

// listProducts calls visit for every published product, page by page, until
// visit returns false or next_cursor is null. A short page can still carry a
// cursor, so only the cursor ends the walk. cur is the currency for parseProduct.
func listProducts(q listQuery, cur string, visit func(product) bool) error {
	cursor := ""
	for {
		page, err := listPage(q, cursor, listLimit)
		var he *sdk.HostError
		if errors.As(err, &he) && he.Code == sdk.ErrInvalidArgument {
			page, err = listPage(q, cursor, listRetryLimit)
		}
		if err != nil {
			return err
		}
		var parsed []product
		for _, e := range page.Items {
			if p, ok := parseProduct(e, cur); ok {
				parsed = append(parsed, p)
			}
		}
		// One variant statement per page, never one per product.
		if err := variantsForMany(parsed); err != nil {
			return err
		}
		for _, p := range parsed {
			if !visit(p) {
				return nil
			}
		}
		if page.NextCursor == nil || *page.NextCursor == "" {
			return nil
		}
		cursor = *page.NextCursor
	}
}

type listResult struct {
	Items      []entry `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func listPage(q listQuery, cursor string, limit int) (listResult, error) {
	args := map[string]any{"schema_slug": schemaProduct, "status": "published", "limit": limit}
	if cursor != "" {
		args["cursor"] = cursor
	}
	if q.TermSlug != "" {
		args["term"] = map[string]string{"kind": q.TermKind, "slug": q.TermSlug}
	}
	var res listResult
	err := callHost(sdk.FnEntitiesList, args, &res)
	return res, err
}

// stockFor reads the sellable units per variant key of every product id, one
// statement per stockChunk ids. A product without a row is absent from the map.
func stockFor(ids []string) (map[string]map[string]int, error) {
	out := map[string]map[string]int{}
	for start := 0; start < len(ids); start += stockChunk {
		chunk := ids[start:min(start+stockChunk, len(ids))]
		arg, err := json.Marshal(chunk)
		if err != nil {
			return nil, err
		}
		part := map[string]map[string]int{}
		if err := dbJSON(sqlStockMany, &part, string(arg)); err != nil {
			return nil, err
		}
		for id, m := range part {
			out[id] = m
		}
	}
	return out, nil
}

// Availability states of stockState.
const (
	stockIn        = "in_stock"
	stockLow       = "low"
	stockSoldOut   = "sold_out"
	stockUntracked = "untracked"
)

// stockLevel is the one availability rule every surface uses. Left is the
// sellable total, set for "low".
type stockLevel struct {
	State string
	Left  int
}

// variantKeys are the stock keys of a product: [""] without variants.
func variantKeys(p product) []string {
	if len(p.Variants) == 0 {
		return []string{""}
	}
	keys := make([]string, len(p.Variants))
	for i, v := range p.Variants {
		keys[i] = v.Key
	}
	return keys
}

// stockState: untracked when every variant sells without a limit, in_stock
// when some do, else sold_out at 0 sellable, low at 1..lowAt (low_stock_threshold).
func stockState(p product, stock map[string]int, newStock string, lowAt int) stockLevel {
	sum, unlimited := 0, 0
	keys := variantKeys(p)
	for _, k := range keys {
		n, tracked, _ := availableFor(p, stock, k, newStock)
		if !tracked {
			unlimited++
		} else if n > 0 {
			sum += n
		}
	}
	switch {
	case unlimited == len(keys):
		return stockLevel{State: stockUntracked}
	case unlimited > 0:
		return stockLevel{State: stockIn}
	case sum == 0:
		return stockLevel{State: stockSoldOut}
	case sum <= lowAt:
		return stockLevel{State: stockLow, Left: sum}
	}
	return stockLevel{State: stockIn}
}
