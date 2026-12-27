package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// priceList is a sample catalogue: every product is synced for its price.
func priceList() []product {
	synced := func(p product) product {
		id := "price_" + p.Name
		p.Currency, p.Active, p.StripePriceID, p.StripePriceKey = "EUR", true, &id, priceKey(product{PriceCents: p.PriceCents, Currency: "EUR", Kind: p.Kind})
		if p.AppliesTo == "" {
			p.AppliesTo = "all"
		}
		return p
	}
	return []product{
		synced(product{ID: 1, Name: "Sample Drop-in", Kind: "drop-in", Credits: ip(1), PriceCents: 2200}),
		synced(product{ID: 2, Name: "Sample Pack", Kind: "pack", Credits: ip(5), ValidityDays: ip(90), PriceCents: 10000}),
		synced(product{ID: 3, Name: "Sample Intro", Kind: "intro", Credits: ip(3), ValidityDays: ip(21), PriceCents: 3900}),
		synced(product{ID: 4, Name: "Sample Plan", Kind: "membership", AllowanceCount: ip(8), AllowancePeriod: sp("month"), PriceCents: 11900}),
		synced(product{ID: 5, Name: "Sample Unlimited", Kind: "membership", PriceCents: 15900}),
	}
}

type pricingRig struct {
	*pageRig
	products  []product
	introUsed bool
	open      string
	dbErr     bool
}

func newPricingRig(t *testing.T, signedIn, stripe bool) *pricingRig {
	t.Helper()
	pr := &pricingRig{pageRig: newPageRig(t, signedIn), products: priceList()}
	if stripe {
		pr.settings = `{"timezone":"Europe/Berlin","pay_at_desk":true,"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	}
	inner := pr.answer
	pr.answer = func(c call) (string, error) {
		switch {
		case pr.dbErr && (c.sql == productsSQL):
			return "", &sdk.HostError{Code: sdk.ErrUnavailable}
		case c.sql == productsSQL:
			b, _ := json.Marshal(pr.products)
			return string(b), nil
		case strings.HasPrefix(c.sql, "SELECT to_jsonb(CASE WHEN $1::bigint = 0"):
			if pr.introUsed {
				return "true", nil
			}
			return "false", nil
		case c.sql == openCheckoutSQL:
			if pr.open == "" {
				return "null", nil
			}
			return `"` + pr.open + `"`, nil
		}
		return inner(c)
	}
	return pr
}

func (pr *pricingRig) page(t *testing.T, path string, q map[string]string) map[string]any {
	t.Helper()
	c, _ := pr.render(t, path, q)
	var viaJSON map[string]any
	b, _ := json.Marshal(c)
	_ = json.Unmarshal(b, &viaJSON)
	return viaJSON
}

func itemsOf(c map[string]any) []map[string]any {
	var out []map[string]any
	b, _ := json.Marshal(c["items"]) // as the host sees it
	_ = json.Unmarshal(b, &out)
	return out
}

func TestPricingOrderAndTerms(t *testing.T) {
	pr := newPricingRig(t, false, true)
	items := itemsOf(pr.page(t, "/pricing", nil))
	var lines []string
	for _, it := range items {
		lines = append(lines, it["name"].(string)+"|"+it["price"].(string)+"|"+it["terms"].(string))
	}
	want := []string{
		"Sample Drop-in|EUR 22|one class",
		"Sample Pack|EUR 100|5 classes, valid 3 months",
		"Sample Intro|EUR 39|3 classes in 21 days, first visit only",
		"Sample Plan|EUR 119|8 a month",
		"Sample Unlimited|EUR 159|unlimited classes",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("lines:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(items[3]["renewal"].(string), "Cancel any time from My account") || items[0]["renewal"] != "" {
		t.Errorf("renewal %v / %v", items[3]["renewal"], items[0]["renewal"])
	}
}

func TestPricingSkipsArchivedAndRooms(t *testing.T) {
	pr := newPricingRig(t, false, true)
	pr.products[0].Active = false
	pr.products[1].AppliesTo = "room:2"
	if n := len(itemsOf(pr.page(t, "/pricing", nil))); n != 3 {
		t.Errorf("%d items, want 3", n)
	}
}

func TestPricingUnconfiguredNoBuy(t *testing.T) {
	pr := newPricingRig(t, true, false)
	c := pr.page(t, "/pricing", nil)
	for _, it := range itemsOf(c) {
		if it["buy"] != nil || it["action"] != nil {
			t.Errorf("a Buy offer without Stripe: %v", it)
		}
	}
	if c["note"] != "Buy in person." || len(itemsOf(c)) != 5 {
		t.Errorf("content %v", c)
	}
	if len(pr.logs) != 0 {
		t.Errorf("logs %v", pr.logs)
	}
	out := renderSection(t, "class_pricing", c)
	if strings.Contains(out, "<form") || !strings.Contains(out, "Buy in person.") {
		t.Errorf("section:\n%s", out)
	}
}

func TestPricingSignedInBuyForm(t *testing.T) {
	pr := newPricingRig(t, true, true)
	c := pr.page(t, "/pricing", nil)
	it := itemsOf(c)[1]
	if it["buy"] != "form" || it["action"] != "/p/class-booking/checkout" || it["csrf"] == "" || it["id"] != "2" {
		t.Errorf("item %v", it)
	}
	if c["desk_note"] != "Or pay in person." || c["note"] != nil {
		t.Errorf("notes %v", c)
	}
	out := renderSection(t, "class_pricing", c)
	for _, w := range []string{`action="/p/class-booking/checkout"`, `name="product" value="2"`, `name="csrf"`, "Buy with Stripe"} {
		if !strings.Contains(out, w) {
			t.Errorf("section lacks %q", w)
		}
	}
}

func TestPricingAnonymousSigninLink(t *testing.T) {
	pr := newPricingRig(t, false, true)
	it := itemsOf(pr.page(t, "/pricing", nil))[1]
	if it["buy"] != "signin" || it["href"] != "/signin?next=%2Fpricing%3Fproduct%3D2" || it["action"] != nil {
		t.Errorf("item %v", it)
	}
}

func TestPricingUnsyncedProductHasNoBuy(t *testing.T) {
	pr := newPricingRig(t, true, true)
	pr.products[1].PriceCents = 11000 // stale Stripe price
	if it := itemsOf(pr.page(t, "/pricing", nil))[1]; it["buy"] != nil {
		t.Errorf("item %v", it)
	}
}

func TestNewHereIntroOnly(t *testing.T) {
	pr := newPricingRig(t, false, true)
	items := itemsOf(pr.page(t, "/new-here", nil))
	if len(items) != 1 || items[0]["kind"] != "intro" {
		t.Errorf("items %v", items)
	}
}

func TestPricingHidesIntroWhenUsed(t *testing.T) {
	pr := newPricingRig(t, true, true)
	pr.introUsed = true
	for _, path := range []string{"/pricing", "/new-here"} {
		for _, it := range itemsOf(pr.page(t, path, nil)) {
			if it["kind"] == "intro" {
				t.Errorf("%s shows the intro to a customer who used it", path)
			}
		}
	}
	pr.introUsed = false
	if n := len(itemsOf(pr.page(t, "/new-here", nil))); n != 1 {
		t.Errorf("an eligible customer sees %d intro offers", n)
	}
}

func TestPricingFocusAndContinue(t *testing.T) {
	pr := newPricingRig(t, true, true)
	pr.open = "https://checkout.stripe.com/c/pay/cs_test_1"
	items := itemsOf(pr.page(t, "/pricing", map[string]string{"product": "2"}))
	if items[1]["cls"] != "cb-product is-focus" || items[1]["continue_url"] != pr.open || items[0]["cls"] != "cb-product" {
		t.Errorf("items %v", items)
	}
	pr.open = "https://evil.example.test/pay"
	if items = itemsOf(pr.page(t, "/pricing", map[string]string{"product": "2"})); items[1]["continue_url"] != nil {
		t.Error("an unchecked URL reached the page")
	}
	pr.open = "https://checkout.stripe.com/c/pay/cs_test_1"
	for _, bad := range []string{"2abc", "-1", "02", "99999999999999999999", "1 OR 1=1", "<b>"} {
		items = itemsOf(pr.page(t, "/pricing", map[string]string{"product": bad}))
		for _, it := range items {
			if it["cls"] != "cb-product" || it["continue_url"] != nil {
				t.Errorf("product=%q: focus %v", bad, it)
			}
		}
	}
}

func TestPricingPageFailsOpen(t *testing.T) {
	in := sdk.PageContext{Path: "/pricing", Blocks: []sdk.Block{{ID: "b1", Type: "hero"}}}
	run := func(t *testing.T, pr *pricingRig) {
		t.Helper()
		out, err := pageFilter(in)
		if err != nil || len(out.Blocks) != 1 || out.Blocks[0].Type != "hero" {
			t.Errorf("out %+v err %v", out.Blocks, err)
		}
	}
	t.Run("settings error", func(t *testing.T) {
		pr := newPricingRig(t, false, true)
		pr.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable}
		run(t, pr)
	})
	t.Run("db error", func(t *testing.T) {
		pr := newPricingRig(t, false, true)
		pr.dbErr = true
		run(t, pr)
	})
	t.Run("panic", func(t *testing.T) {
		pr := newPricingRig(t, false, true)
		pr.products = nil
		orig := callHost
		callHost = func(fn string, args, out any) error {
			if fn == sdk.FnDBQuery {
				panic("boom")
			}
			return orig(fn, args, out)
		}
		t.Cleanup(func() { callHost = orig })
		run(t, pr)
	})
}

func TestFromPrice(t *testing.T) {
	pr := newPricingRig(t, false, false)
	run := func() string {
		t.Helper()
		out, err := guest.Handle(guest.FuncExport("from_price"), []byte(`[]`))
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	pr.products = append(pr.products, product{ID: 9, Name: "Cheaper", Kind: "drop-in", PriceCents: 1500, Currency: "EUR", AppliesTo: "all", Active: true},
		product{ID: 10, Name: "Archived", Kind: "drop-in", PriceCents: 500, Currency: "EUR", AppliesTo: "all", Active: false})
	if got := run(); got != "EUR 15" {
		t.Errorf("from_price = %q", got)
	}
	pr.products = pr.products[1:2]
	if got := run(); got != "" {
		t.Errorf("without a drop-in: %q", got)
	}
	pr.dbErr = true
	if _, err := guest.Handle(guest.FuncExport("from_price"), []byte(`[]`)); err == nil {
		t.Error("a host failure must be returned")
	}
}

func TestPricingSectionMarkup(t *testing.T) {
	pr := newPricingRig(t, true, true)
	out := renderSection(t, "class_pricing", pr.page(t, "/pricing", map[string]string{"product": "4"}))
	for _, w := range []string{`<ul class="cb-products">`, `<li class="cb-product is-focus">`, "Sample Plan", "EUR 119", "Renews every month at EUR 119"} {
		if !strings.Contains(out, w) {
			t.Errorf("section lacks %q:\n%s", w, out)
		}
	}
	empty := renderSection(t, "class_pricing", pricingContent(nil, defaultSettings(), stripeConfig{}, nil, pricingOpts{Path: "/pricing"}))
	if !strings.Contains(empty, "Nothing to buy online yet") {
		t.Errorf("empty:\n%s", empty)
	}
}

func TestPricingThanksAfterStripeSuccess(t *testing.T) {
	pr := newPricingRig(t, true, true)
	paid := map[string]string{"product": "2", "step": "paid"}
	c := pr.page(t, "/pricing", paid)
	if c["thanks"] == nil {
		t.Fatalf("no thanks line: %v", c)
	}
	has(t, "thanks", renderSection(t, "class_pricing", c), []string{"Thanks. Your purchase shows in My account once Stripe confirms it."})
	for name, q := range map[string]map[string]string{
		"cancel return":    {"product": "2"},
		"junk step":        {"product": "2", "step": "junk"},
		"no product":       {"step": "paid"},
		"unknown product":  {"product": "99", "step": "paid"},
		"not-a-product id": {"product": "2x", "step": "paid"},
	} {
		if c := pr.page(t, "/pricing", q); c["thanks"] != nil {
			t.Errorf("%s: thanks %v", name, c["thanks"])
		}
	}
}

func TestPricingPlanTermsAndNoMemberInfo(t *testing.T) {
	pr := newPricingRig(t, false, true)
	plan := pr.products[3]
	plan.AllowanceCount, plan.AllowancePeriod = nil, nil
	plan.Includes = []planGrant{{Kind: "day", Quantity: ip(6)}, {Kind: "hour", Quantity: ip(4)}}
	plan.Discounts = []planDiscount{{AppliesTo: "room", Percent: 30}}
	plan.MemberInfo = "Door code 1234"
	unlimited := pr.products[4]
	unlimited.Includes = []planGrant{{Kind: "day"}, {Kind: "hour"}}
	unlimited.Discounts = []planDiscount{{AppliesTo: "day", Percent: 20}}
	limited := pr.products[3]
	limited.ID, limited.Name = 6, "Sample Limited"
	limited.Includes = []planGrant{{Kind: "hour", Quantity: ip(1)}}
	pr.products[3], pr.products[4] = plan, unlimited
	pr.products = append(pr.products, limited)
	c := pr.page(t, "/pricing", nil)
	items := itemsOf(c)
	got := map[string]string{}
	for _, it := range items {
		got[it["name"].(string)] = it["terms"].(string)
	}
	for name, want := range map[string]string{
		"Sample Plan":      "6 desk days a month · 4 room hours a month · 30% off rooms",
		"Sample Unlimited": "every day · unlimited room hours · 20% off day passes",
		"Sample Limited":   "8 a month · 1 room hour a month",
		"Sample Pack":      "5 classes, valid 3 months",
	} {
		if got[name] != want {
			t.Errorf("%s terms = %q, want %q", name, got[name], want)
		}
	}
	b, _ := json.Marshal(c)
	if strings.Contains(string(b), "Door code") || strings.Contains(string(b), "member_info") {
		t.Errorf("pricing content carries member info: %s", b)
	}
}
