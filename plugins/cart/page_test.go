package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const pageProduct = `{"id":"p1","schema_slug":"product","slug":"tee","name":"Tee","status":"published","path":"/products/tee",
 "attributes":{"price":20,"option_label":"Colour","max_per_order":2,"variants":[{"key":"moss","label":"Moss","price":14},{"key":"ink","label":"Ink","price":9}]}}`

// runFilter sends a page through the registered render.page filter.
func runFilter(t *testing.T, p sdk.PageContext) sdk.PageContext {
	t.Helper()
	in, _ := json.Marshal(p)
	out, err := guest.Handle(sdk.RenderPage.Export(), in)
	if err != nil {
		t.Fatal(err)
	}
	var res sdk.PageContext
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatal(err)
	}
	return res
}

func productPage() sdk.PageContext {
	return sdk.PageContext{
		Path:    "/products/tee",
		Entity:  &sdk.EntitySummary{ID: "p1", SchemaSlug: "product", Slug: "tee", Name: "Tee"},
		Blocks:  []sdk.Block{{ID: "b1", Type: "content"}},
		Cookies: map[string]string{},
	}
}

func buyHost(t *testing.T, product string) *routeHost {
	h := newRouteHost(t, product)
	h.stock = `{"moss":5,"ink":0}`
	return h
}

// A1: the buy box is the last block, with the variants and live stock.
func TestPageBuyBox(t *testing.T) {
	h := buyHost(t, pageProduct)
	out := runFilter(t, productPage())
	if len(out.Blocks) != 2 || out.Blocks[0].ID != "b1" {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	b := out.Blocks[1]
	if b.Type != "cart_buy" || b.ID != buyBlockID {
		t.Fatalf("block = %+v", b)
	}
	html := renderSection(t, "cart_buy", b.Content)
	for _, want := range []string{"Moss, £14", `value="ink" disabled`, `value="moss" checked`, `<p class="cart-buy__price">£14</p>`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q:\n%s", want, html)
		}
	}
	if len(out.SetCookies) != 0 {
		t.Errorf("cookies = %+v", out.SetCookies)
	}
	if n := len(h.execs()); n != 0 {
		t.Errorf("%d writes on a page view", n)
	}
	if h.entityCalls != 1 {
		t.Errorf("%d entry reads", h.entityCalls)
	}
}

// The in-cart line shows for a live cart cookie only, and never mints a cart.
func TestPageBuyInCart(t *testing.T) {
	h := buyHost(t, pageProduct)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlStock:
			return h.stock, nil
		case sqlCartCount:
			return "3", nil
		}
		return "null", nil
	}
	p := productPage()
	p.Cookies = map[string]string{"cart": liveID}
	html := renderSection(t, "cart_buy", runFilter(t, p).Blocks[1].Content)
	if !strings.Contains(html, "3 items in your cart") {
		t.Errorf("html = %s", html)
	}
	h.calls = nil
	p.Cookies = map[string]string{"cart": "junk"}
	html = renderSection(t, "cart_buy", runFilter(t, p).Blocks[1].Content)
	if strings.Contains(html, "in your cart") {
		t.Errorf("html = %s", html)
	}
	for _, c := range h.calls {
		if c.sql == sqlCartCount {
			t.Error("a malformed cookie costs no cart query")
		}
	}
}

func TestPageUnchanged(t *testing.T) {
	draft := strings.Replace(pageProduct, `"published"`, `"draft"`, 1)
	h := buyHost(t, draft)
	if out := runFilter(t, productPage()); len(out.Blocks) != 1 {
		t.Errorf("draft: blocks = %+v", out.Blocks)
	}
	h = buyHost(t, pageProduct)
	h.entities = nil // the host cannot read entries
	if out := runFilter(t, productPage()); len(out.Blocks) != 1 {
		t.Errorf("entities.get error: blocks = %+v", out.Blocks)
	}
	h = buyHost(t, pageProduct)
	h.answer = func(call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }
	if out := runFilter(t, productPage()); len(out.Blocks) != 1 {
		t.Errorf("stock error: blocks = %+v", out.Blocks)
	}
}

// Other pages cost no host call at all.
func TestPageOtherPathsCostNothing(t *testing.T) {
	h := buyHost(t, pageProduct)
	noEntity := productPage()
	noEntity.Entity = nil
	post := productPage()
	post.Entity.SchemaSlug = "post"
	elsewhere := productPage()
	elsewhere.Path = "/about"
	collections := productPage()
	collections.Path = "/collection"
	shop := productPage()
	shop.Path = "/shop/collections"
	for name, p := range map[string]sdk.PageContext{"about": elsewhere, "no entity": noEntity, "other type": post, "near miss": collections, "nested": shop} {
		if out := runFilter(t, p); len(out.Blocks) != 1 {
			t.Errorf("%s: blocks = %+v", name, out.Blocks)
		}
	}
	if n := h.total(); n != 0 {
		t.Errorf("%d host calls", n)
	}
}

func TestPageMessageCookie(t *testing.T) {
	buyHost(t, pageProduct)
	p := productPage()
	p.Cookies = map[string]string{"msg": "max2"}
	out := runFilter(t, p)
	if c := out.Blocks[1].Content["message"]; c != "Limit 2 per order." {
		t.Errorf("message = %v", c)
	}
	if len(out.SetCookies) != 1 || out.SetCookies[0].Name != "msg" || out.SetCookies[0].Value != "" || out.SetCookies[0].MaxAge != 1 {
		t.Errorf("cookies = %+v", out.SetCookies)
	}
	html := renderSection(t, "cart_buy", out.Blocks[1].Content)
	if !strings.Contains(html, `<p class="cart-notice" role="alert">Limit 2 per order.</p>`) {
		t.Errorf("html = %s", html)
	}
	// An unknown code shows nothing but is still cleared.
	p.Cookies = map[string]string{"msg": "bogus9"}
	out = runFilter(t, p)
	if out.Blocks[1].Content["message"] != "" || len(out.SetCookies) != 1 {
		t.Errorf("bogus: %v %+v", out.Blocks[1].Content["message"], out.SetCookies)
	}
}

func TestPageNewProductStockSetting(t *testing.T) {
	h := buyHost(t, `{"id":"p1","schema_slug":"product","status":"published","path":"/products/tee","attributes":{"price":20}}`)
	h.stock = `{}`
	out := runFilter(t, productPage())
	if out.Blocks[1].Content["sold_out"] != true {
		t.Errorf("no stock row: %v", out.Blocks[1].Content)
	}
	h.settings = `{"new_product_stock":"untracked"}`
	out = runFilter(t, productPage())
	if out.Blocks[1].Content["sold_out"] != false {
		t.Errorf("untracked: %v", out.Blocks[1].Content)
	}
}

func TestPageFilterFailsOpenOnPanic(t *testing.T) {
	h := buyHost(t, pageProduct)
	h.entities = func(map[string]any) (string, error) { panic("boom") }
	if out := runFilter(t, productPage()); len(out.Blocks) != 1 {
		t.Errorf("blocks = %+v", out.Blocks)
	}
}

// A table product reads its variants through getProduct; a refusal that
// carries a selection keeps the choice and names the sold out pair.
func TestPageBuyBoxOptions(t *testing.T) {
	h := buyHost(t, pageProduct)
	h.stock = `{"sand-s":5,"ink-m":5,"ink-xl":0}`
	h.variants = func(call) (string, error) { return optionRows, nil }
	out := runFilter(t, productPage())
	html := renderSection(t, "cart_buy", out.Blocks[1].Content)
	for _, want := range []string{`name="o1" value="Sand" checked`, `name="o2" value="S" checked`, `name="o2" value="XL" disabled`, `<table class="cart-pairs">`, "Ink / XL, sold out"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, `type="radio" name="variant"`) || h.entityCalls != 1 || len(h.variantCalls) != 1 {
		t.Errorf("variant radios or reads: %d entry reads, %d variant reads", h.entityCalls, len(h.variantCalls))
	}

	// Choice kept after a refusal of Ink / XL (selection 441): XL is the only
	// pair of its size and sold out, so only the colour stays checked.
	p := productPage()
	p.Cookies = map[string]string{"msg": "soldout441"}
	out = runFilter(t, p)
	html = renderSection(t, "cart_buy", out.Blocks[1].Content)
	if !strings.Contains(html, `name="o1" value="Ink" checked`) || strings.Contains(html, `value="XL" checked`) {
		t.Errorf("choice not kept:\n%s", html)
	}
	if !strings.Contains(html, "Ink / XL is sold out") {
		t.Errorf("message:\n%s", html)
	}
}
