package main

import (
	"bytes"
	"encoding/csv"
	"strconv"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

var stockCSVHeader = []string{"product", "variant", "sku", "on_hand", "reserved", "available", "cost", "value"}

// sqlStockCosts is the unit cost of every variant that has one.
const sqlStockCosts = `SELECT COALESCE(jsonb_agg(jsonb_build_object('p', product_id, 'v', key, 'cost', cost)), '[]'::jsonb)
FROM variants WHERE cost IS NOT NULL AND archived_at IS NULL`

// stockCSV renders the BOM, the header and one row per variant. Cost and value are decimals of
// cur and empty when the cost is unset; an untracked variant shows "untracked" as its count and
// no value.
func stockCSV(rows []stockRow, costs map[[2]string]int64, cur string) (string, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(stockCSVHeader); err != nil {
		return "", err
	}
	for _, r := range rows {
		onHand, reserved, available, cost, value := "untracked", "", "", "", ""
		c, hasCost := costs[[2]string{r.ProductID, r.VariantKey}]
		if hasCost {
			cost = cartmath.Decimal(c, cur)
		}
		if r.Tracked {
			n := 0
			if r.OnHand != nil {
				n = *r.OnHand
			}
			onHand, reserved, available = strconv.Itoa(n), strconv.Itoa(r.Reserved), strconv.Itoa(n-r.Reserved)
			if hasCost {
				value = cartmath.Decimal(int64(n)*c, cur)
			}
		}
		if err := w.Write([]string{csvCell(r.Product), csvCell(r.Variant), csvCell(r.SKU), onHand, reserved, available, cost, value}); err != nil {
			return "", err
		}
	}
	w.Flush()
	return buf.String(), w.Error()
}

// serveStockCSV answers GET /admin/stock.csv (owner) as a file the download bridge can save.
func serveStockCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	products, err := listAllProducts()
	if err != nil {
		logStep("stock csv list", err)
		return unavailable()
	}
	var rd stockRead
	if err := dbJSON(sqlAdminStock, &rd, cutoff()); err != nil {
		return unavailable()
	}
	var cs []struct {
		Product string `json:"p"`
		Variant string `json:"v"`
		Cost    int64  `json:"cost"`
	}
	if err := dbJSON(sqlStockCosts, &cs); err != nil {
		return unavailable()
	}
	costs := make(map[[2]string]int64, len(cs))
	for _, c := range cs {
		costs[[2]string{c.Product, c.Variant}] = c.Cost
	}
	rows, _ := buildStock(products, rd, f.settings)
	body, err := stockCSV(rows, costs, f.Currency)
	if err != nil {
		logStep("stock csv", err)
		return unavailable()
	}
	return csvAnswer("stock.csv", body, "Too many products for one file.")
}
