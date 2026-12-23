package main

import (
	"time"

	"hatamoto.dev/sdk"
)

// The packing slip is data: the page lays it out and prints it in place (the
// sandboxed frame cannot open a window). With hide_prices the answer holds no
// price at all, so a slip that goes in the parcel can never show one.

type slipLine struct {
	Name    string `json:"name"`
	Variant string `json:"variant"`
	SKU     string `json:"sku"`
	Qty     int    `json:"qty"`
	// Backorder is the back-order text of a line sent without its units.
	Backorder string `json:"backorder,omitempty"`
	Unit      *int64 `json:"unit,omitempty"`
}

type slipShip struct {
	Name       string `json:"name"`
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	City       string `json:"city"`
	State      string `json:"state"`
	PostalCode string `json:"postal_code"`
	Country    string `json:"country"`
	Phone      string `json:"phone"`
}

type slipPickup struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

type slipTotals struct {
	Items    int64  `json:"items"`
	Discount int64  `json:"discount"`
	Shipping int64  `json:"shipping"`
	Total    int64  `json:"total"`
	Currency string `json:"currency"`
}

type slip struct {
	Ref    string      `json:"ref"`
	Date   string      `json:"date"`
	Method string      `json:"method"`
	Ship   *slipShip   `json:"ship,omitempty"`
	Rate   string      `json:"rate_name,omitempty"`
	Pickup *slipPickup `json:"pickup,omitempty"`
	Lines  []slipLine  `json:"lines"`
	Note   string      `json:"note"`
	Totals *slipTotals `json:"totals,omitempty"`
}

// buildSlip is the slip of a paid order.
func buildSlip(o *adminOrder, ref string, hidePrices bool) slip {
	s := slip{Ref: ref, Method: o.Method, Note: o.Note, Lines: []slipLine{}}
	if o.PaidAt != nil {
		s.Date = o.PaidAt.UTC().Format(time.DateOnly)
	}
	if o.Method == methodCollection {
		s.Pickup = &slipPickup{Name: o.Pickup.Name, Address: o.Pickup.Address}
	} else {
		s.Rate = o.RateName
		s.Ship = &slipShip{Name: o.ShipName, Line1: o.ShipLine1, Line2: o.ShipLine2, City: o.ShipCity, State: o.ShipState,
			PostalCode: o.ShipPostal, Country: o.ShipCountry, Phone: o.Phone}
	}
	var back [][2]string
	for _, l := range o.Lines {
		if l.Backordered {
			back = append(back, [2]string{l.ProductID, l.VariantKey})
		}
	}
	texts := backorderTexts(back)
	for _, l := range o.Lines {
		sl := slipLine{Name: l.Name, Variant: l.VariantLabel, SKU: l.SKU, Qty: l.Qty}
		if l.Backordered {
			sl.Backorder = backorderLabel(texts, l.ProductID, l.VariantKey)
		}
		if !hidePrices {
			unit := l.Unit
			sl.Unit = &unit
		}
		s.Lines = append(s.Lines, sl)
	}
	if !hidePrices {
		s.Totals = &slipTotals{Items: o.ItemsTotal, Discount: o.DiscountTotal, Shipping: o.ShippingTotal, Total: o.Total, Currency: o.Currency}
	}
	return s
}

// serveSlip answers GET /admin/orders/{id}/slip?hide_prices=1 for a paid order.
func serveSlip(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return failReply(404, "not found")
	}
	hide := false
	switch firstQuery(r, "hide_prices") {
	case "", "0":
	case "1":
		hide = true
	default:
		return failReply(400, "bad request")
	}
	o, err := loadAdminOrder(id)
	if err != nil {
		return unavailable()
	}
	if o == nil {
		return failReply(404, "not found")
	}
	if o.Number == 0 {
		return failReply(409, "This checkout is not paid, so it has no slip.")
	}
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	return jsonReply(200, map[string]any{"ok": true, "slip": buildSlip(o, orderRef(f.OrderPrefix, o.Number), hide)})
}
