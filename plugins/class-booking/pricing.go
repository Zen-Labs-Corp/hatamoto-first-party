package main

import (
	"encoding/json/jsontext"
	"net/url"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	pathPricing = "/pricing"
	pathNewHere = "/new-here"

	typePricing = "class_pricing"

	checkoutHref = "/p/class-booking/checkout"
)

// pricingOpts is what the pricing content needs besides the products.
type pricingOpts struct {
	Path        string // /pricing or /new-here
	Focus       int64  // product query: the product the visitor came for
	IntroUsed   bool   // the signed-in customer may not buy an intro offer
	ContinueURL string // an open Checkout link of this customer for Focus, already checked
	Thanks      bool   // the visitor came back from Stripe's success page for Focus
}

// pricingPageFilter fills the class_pricing section of /pricing and
// /new-here. It fails open: a settings or database error leaves the page as it
// was.
func pricingPageFilter(p sdk.PageContext) sdk.PageContext {
	s, err := loadSettings()
	if err != nil {
		logStep("page settings", err)
		return p
	}
	cfg, err := loadStripeConfig()
	if err != nil {
		logStep("page stripe", err)
		return p
	}
	ensureStripeMode(cfg)
	ps, err := loadProducts()
	if err != nil {
		logStep("page products", err)
		return p
	}
	var sess *customerSession
	var cookies []sdk.SetCookie
	if cfg.ready() {
		if sess, cookies, err = currentCustomer(p.Cookies[sessionCookieName], lazyVisitor(), s); err != nil {
			logStep("page session", err)
			return p
		}
	}
	o := pricingOpts{Path: p.Path}
	if id, err := strconv.ParseInt(p.Query["product"], 10, 64); err == nil && id >= 1 && id <= maxID && p.Query["product"] == strconv.FormatInt(id, 10) {
		o.Focus = id
		o.Thanks = p.Query["step"] == "paid"
	}
	if sess != nil {
		if o.IntroUsed, err = introUsed(sess.CustomerID); err != nil {
			logStep("page intro", err)
			o.IntroUsed = true // when unsure, do not offer the intro
		}
		if o.Focus > 0 {
			var raw *string
			if err := dbJSON(openCheckoutSQL, &raw, sess.CustomerID, o.Focus); err != nil {
				logStep("page checkout", err)
			} else if raw != nil && checkoutURLOK(*raw) {
				o.ContinueURL = *raw
			}
		}
	}
	out := placeSection(p, typePricing, pricingContent(ps, s, cfg, sess, o))
	if len(cookies) > 0 {
		out.SetCookies = append(append([]sdk.SetCookie(nil), p.SetCookies...), cookies...)
	}
	return out
}

// openCheckoutSQL is the Checkout link of the customer ($1) for a product
// ($2) that is still open, null when there is none.
const openCheckoutSQL = `SELECT to_jsonb((SELECT pu.checkout_url FROM cb_purchases pu WHERE pu.customer_id = $1::bigint AND pu.product_id = $2::bigint
  AND pu.status = 'pending' AND pu.checkout_url IS NOT NULL AND pu.checkout_expires_at > now() ORDER BY pu.id DESC LIMIT 1))`

// pricingContent is the content of the class_pricing section (the contract
// with sections/class_pricing.html). /new-here lists the intro offers only;
// /pricing lists every active product. A Buy form only appears when Stripe is
// ready and the product is synced; a visitor who is not signed in gets a
// sign-in link that returns here.
func pricingContent(products []product, s settings, cfg stripeConfig, sess *customerSession, o pricingOpts) map[string]any {
	items := []map[string]any{}
	thanks := false
	for _, p := range products {
		if !p.Active || strings.HasPrefix(p.AppliesTo, "room:") {
			continue
		}
		if o.Path == pathNewHere && p.Kind != "intro" {
			continue
		}
		if p.Kind == "intro" && sess != nil && o.IntroUsed {
			continue
		}
		it := map[string]any{
			"id": strconv.FormatInt(p.ID, 10), "name": p.Name, "kind": p.Kind,
			"price": shortMoney(p.PriceCents, p.Currency), "terms": planTerms(p), "renewal": renewalTerms(p, s),
			"cls": "cb-product",
		}
		if p.ID == o.Focus {
			it["cls"] = "cb-product is-focus"
			thanks = o.Thanks
		}
		if cfg.ready() && p.sellable() {
			if sess != nil {
				it["buy"], it["action"], it["csrf"] = "form", checkoutHref, sess.CSRF
				if p.ID == o.Focus && o.ContinueURL != "" {
					it["continue_url"] = o.ContinueURL
				}
			} else {
				it["buy"] = "signin"
				it["href"] = "/signin?next=" + url.QueryEscape(pathPricing+"?product="+strconv.FormatInt(p.ID, 10))
			}
		}
		items = append(items, it)
	}
	c := map[string]any{"items": items, "empty": "Nothing to buy online yet. Please contact us."}
	if thanks {
		c["thanks"] = "Thanks. Your purchase shows in My account once Stripe confirms it."
	}
	switch {
	case !cfg.ready():
		c["note"] = "Buy in person."
	case s.PayAtDesk:
		c["desk_note"] = "Or pay in person."
	}
	return c
}

// fromPriceFunc is the template func `plugin_class_booking_from_price`: the
// lowest price of an active drop-in as text ("EUR 22"), "" when there is none.
// A host failure is logged and returned so the host does not cache an empty
// answer; a panic gives "".
func fromPriceFunc(args []jsontext.Value) (out string, err error) {
	defer func() {
		if recover() != nil {
			out, err = "", nil
		}
	}()
	ps, err := loadProducts()
	if err != nil {
		logStep("func products", err)
		return "", err
	}
	var low *product
	for i, p := range ps {
		if p.Kind == "drop-in" && p.Active && !strings.HasPrefix(p.AppliesTo, "room:") && p.AppliesTo != appliesDay && (low == nil || p.PriceCents < low.PriceCents) {
			low = &ps[i]
		}
	}
	if low == nil {
		return "", nil
	}
	return shortMoney(low.PriceCents, low.Currency), nil
}
