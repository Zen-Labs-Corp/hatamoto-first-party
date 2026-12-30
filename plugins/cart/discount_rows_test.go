package main

import (
	"encoding/csv"
	"encoding/json"
	"strings"
	"testing"
)

// discounted is an order of 2900 in lines with SPRING10 taking 290 off.
func discounted(t *testing.T) *orderView {
	t.Helper()
	var o orderView
	if err := json.Unmarshal([]byte(orderJSON(map[string]any{"discount_code": "SPRING10", "discount_total": 290, "total": 3005, "paid_amount": 3005})), &o); err != nil {
		t.Fatal(err)
	}
	return &o
}

func TestOrderRowsShowTheDiscount(t *testing.T) {
	var got []string
	for _, r := range orderRows(discounted(t)) {
		got = append(got, r[0]+" "+r[1])
	}
	want := "Waffle tea towel, Moss £14.00|Smoked sea salt × 2 £15.00|SPRING10 -£2.90|Tracked 48 £3.95|Paid £30.05"
	if strings.Join(got, "|") != want {
		t.Errorf("rows = %q, want %q", strings.Join(got, "|"), want)
	}
}

func TestWithdrawnRowsAreNet(t *testing.T) {
	o := discounted(t)
	o.Lines[0].Discount = 140
	rows := withdrawnRows(o, &withdrawal{Lines: []withdrawnLine{{Pos: 1, Qty: 1}}})
	if len(rows) != 1 || rows[0][1] != "£12.60" {
		t.Errorf("rows = %v, want the net £12.60", rows)
	}
}

func TestPageOrderShowsTheDiscount(t *testing.T) {
	orderHost(t, orderJSON(map[string]any{"discount_code": "SPRING10", "discount_total": 290, "total": 3005, "paid_amount": 3005}))
	wantAll(t, orderHTML(t, orderIn(testToken)), "SPRING10</dt><dd>-£2.90", `Paid £30.05`)
}

func TestPagePayShowsTheDiscount(t *testing.T) {
	h := newCoHost(t)
	noStripe(t, h)
	var doc map[string]any
	_ = json.Unmarshal([]byte(coOrder("pending", "held", "2027-01-01T12:31:00Z", 1)), &doc)
	doc["discount_code"], doc["discount_total"], doc["total"] = "SPRING10", 140, 1655
	raw, _ := json.Marshal(doc)
	h.order = string(raw)
	html := renderSection(t, "cart_pay", runFilter(t, payIn(testToken)).Blocks[0].Content)
	wantAll(t, html, "SPRING10</dt><dd>-£1.40", "Total</dt><dd>£16.55")
}

func TestOrdersCSVHasTheDiscount(t *testing.T) {
	o := sampleCSVOrder()
	o.Discount, o.Total = 290, 3005
	out, _, err := ordersCSV("HL-", []csvOrder{o}, noLimit)
	if err != nil {
		t.Fatal(err)
	}
	recs, _ := csv.NewReader(strings.NewReader(strings.TrimPrefix(out, csvBOM))).ReadAll()
	for i, h := range recs[0] {
		if h == "discount" && recs[1][i] == "2.90" {
			return
		}
	}
	t.Errorf("no discount column of 2.90: %v", recs)
}

func TestPGSlipAndCSVCarryTheDiscount(t *testing.T) {
	e, _ := adminShop(t, nil)
	id, _ := seedOrder(t, e, seedOrd{})
	seed(t, e, `UPDATE orders SET discount_code = 'SPRING10', discount_total = 290 WHERE id = $1`, id)
	_, m, body := adminCall(t, "GET", "/admin/orders/{id}/slip", "owner", id, nil, "")
	if tot, _ := m["slip"].(map[string]any)["totals"].(map[string]any); tot["discount"] != 290.0 {
		t.Errorf("slip totals = %s", body)
	}
	var rows []csvOrder
	if err := dbJSON(sqlOrdersCSV, &rows, int64(0), nil, nil, nil, nil, nil, nil, nil); err != nil || len(rows) != 1 || rows[0].Discount != 290 {
		t.Errorf("csv rows = %+v err %v", rows, err)
	}
}
