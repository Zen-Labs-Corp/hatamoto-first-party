package main

import (
	"testing"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

func testBasket(lines ...basketLine) basket {
	b := basket{Lines: lines}
	for _, l := range lines {
		b.Items += l.V.Price * int64(l.Line.Qty)
	}
	return b
}

func bl(key string, price int64, qty int, p product) basketLine {
	return basketLine{Line: cartLine{ProductID: "p", VariantKey: key, Qty: qty}, P: p, V: variant{Key: key, Price: price}}
}

var shipTable = cartmath.TaxTable{
	{Country: "GB", Class: "standard", BP: 2000, ShippingTaxed: true},
	{Country: "GB", Class: "reduced", BP: 500, ShippingTaxed: true},
	{Country: "ES", Class: "standard", BP: 2100, ShippingTaxed: true},
	{Country: "ES", Region: "CN", Class: "standard", BP: 700},
	{Country: "ES", Region: "CN", Class: "reduced", BP: 300},
}

func deliveryVia(amount int64) choice {
	return choice{Method: methodDelivery, Rate: cartmath.Rate{Key: "r", Amount: amount}}
}

// two standard units of 10.00, one reduced of 5.00, delivery 4.00
func taxBasket() basket {
	return testBasket(
		bl("a", 1000, 2, product{}),
		bl("b", 500, 1, product{VarExtra: map[string]varExtra{"b": {TaxClass: "reduced"}}}),
	)
}

func TestPriceOrderFlatKeepsTheOldNumbers(t *testing.T) {
	f := flow{InclTax: true, TaxRate: 20, TaxMode: taxFlat}
	got := priceOrder(f, taxBasket(), deliveryVia(400), nil, "GB", "")
	if got != (priced{Shipping: 400, Tax: taxIncluded(f, 2900), Total: 2900}) || got.Tax != 483 {
		t.Errorf("flat = %+v", got)
	}
	f.InclTax = false
	if got := priceOrder(f, taxBasket(), deliveryVia(400), nil, "GB", ""); got.Tax != 0 || got.Total != 2900 {
		t.Errorf("flat exclusive = %+v", got)
	}
}

func TestPriceOrderTable(t *testing.T) {
	f := flow{InclTax: true, TaxMode: taxTable}
	// inclusive: 2400 of standard (items 2000 + delivery 400) holds 400, the reduced 500 holds 24
	if got := priceOrder(f, taxBasket(), deliveryVia(400), shipTable, "GB", ""); got != (priced{Shipping: 400, Tax: 424, Total: 2900}) {
		t.Errorf("inclusive = %+v", got)
	}
	// exclusive: 2400 at 20 percent and 500 at 5 percent
	f.InclTax = false
	if got := priceOrder(f, taxBasket(), deliveryVia(400), shipTable, "GB", ""); got != (priced{Shipping: 400, Tax: 505, Total: 2900 + 505}) {
		t.Errorf("exclusive = %+v", got)
	}
	// a region row wins, and its shipping is not taxed: 2000 * 7 percent + 500 * 3 percent
	if got := priceOrder(f, taxBasket(), deliveryVia(400), shipTable, "ES", "CN"); got != (priced{Shipping: 400, Tax: 155, Total: 2900 + 155}) {
		t.Errorf("region = %+v", got)
	}
	// a region without a row falls back to the country row (no reduced row there: 0)
	if got := priceOrder(f, taxBasket(), deliveryVia(400), shipTable, "ES", "TF"); got.Tax != 504 {
		t.Errorf("country fallback = %+v", got)
	}
	// a place missing from the table has no tax
	if got := priceOrder(f, taxBasket(), deliveryVia(400), shipTable, "FR", ""); got != (priced{Shipping: 400, Total: 2900}) {
		t.Errorf("no row = %+v", got)
	}
	// collection has no delivery to tax
	if got := priceOrder(f, taxBasket(), choice{Method: methodCollection}, shipTable, "GB", ""); got != (priced{Tax: 425, Total: 2500 + 425}) {
		t.Errorf("collection = %+v", got)
	}
}

func TestPriceOrderStripeHasNoTax(t *testing.T) {
	f := flow{InclTax: true, AutoTax: true, TaxRate: 20, TaxMode: taxTable}
	if got := priceOrder(f, taxBasket(), deliveryVia(400), shipTable, "GB", ""); got != (priced{Shipping: 400, Total: 2900}) {
		t.Errorf("stripe = %+v", got)
	}
}

func TestPriceOrderZeroDecimalCurrency(t *testing.T) {
	f := flow{InclTax: true, TaxMode: taxTable}
	tbl := cartmath.TaxTable{{Country: "JP", Class: "standard", BP: 1000, ShippingTaxed: true}}
	b := testBasket(bl("a", 1000, 1, product{}))
	if got := priceOrder(f, b, deliveryVia(500), tbl, "JP", ""); got != (priced{Shipping: 500, Tax: 136, Total: 1500}) {
		t.Errorf("JPY = %+v", got)
	}
}

func TestBasketBasisWeight(t *testing.T) {
	b := testBasket(bl("a", 1000, 2, product{WeightG: 100, VarExtra: map[string]varExtra{"a": {WeightG: 150}}}), bl("b", 500, 3, product{}))
	if got := basketBasis(b); got != (cartmath.Basis{Items: 3500, WeightG: 300}) {
		t.Errorf("basis = %+v", got)
	}
	o := &orderView{ItemsTotal: 3500, Lines: []orderLine{{WeightG: 150, Qty: 2}, {Qty: 3}}}
	if got := orderBasis(o); got != (cartmath.Basis{Items: 3500, WeightG: 300}) {
		t.Errorf("order basis = %+v", got)
	}
}

func TestPostcodesText(t *testing.T) {
	if got := postcodesText(cartmath.Rate{Postcodes: []string{"LS1", "LS2"}}); got != "Postcodes LS1, LS2 only" {
		t.Errorf("got %q", got)
	}
	if got := postcodesText(cartmath.Rate{Postcodes: []string{"A", "B", "C", "D", "E", "F"}}); got != "Postcodes A, B, C, D, E... only" {
		t.Errorf("got %q", got)
	}
	if postcodesText(cartmath.Rate{}) != "" {
		t.Error("a rate without postcodes has no text")
	}
}

// giftBasket is a 50.00 gift card and a 60.00 shirt of 300 g.
func giftBasket() basket {
	card := bl("card", 5000, 1, product{})
	card.V.Kind = kindGiftCard
	card.P.VarExtra = map[string]varExtra{"card": {WeightG: 50}}
	shirt := bl("shirt", 6000, 1, product{VarExtra: map[string]varExtra{"shirt": {WeightG: 300}}})
	return testBasket(card, shirt)
}

func TestPriceOrderGiftCardCarriesNoTax(t *testing.T) {
	b := giftBasket()
	f := flow{InclTax: true, TaxRate: 20, TaxMode: taxFlat}
	// 20 percent included in 60.00, not in the 110.00 total.
	if got := priceOrder(f, b, choice{Method: methodCollection}, nil, "GB", ""); got != (priced{Tax: 1000, Total: 11000}) {
		t.Errorf("flat = %+v", got)
	}
	f = flow{InclTax: true, TaxMode: taxTable}
	if got := priceOrder(f, b, choice{Method: methodCollection}, shipTable, "GB", ""); got != (priced{Tax: 1000, Total: 11000}) {
		t.Errorf("table inclusive = %+v", got)
	}
	f.InclTax = false
	if got := priceOrder(f, b, choice{Method: methodCollection}, shipTable, "GB", ""); got != (priced{Tax: 1200, Total: 12200}) {
		t.Errorf("table exclusive = %+v", got)
	}
}

func TestBasketBasisSkipsGiftCards(t *testing.T) {
	b := giftBasket()
	if got := basketBasis(b); got != (cartmath.Basis{Items: 6000, WeightG: 300}) {
		t.Errorf("basis = %+v", got)
	}
	if b.Items != 11000 {
		t.Errorf("the order total keeps the gift card: %d", b.Items)
	}
	b.Discount = 600
	if got := basketBasis(b).Items; got != 5400 {
		t.Errorf("items after discount = %d", got)
	}
}
