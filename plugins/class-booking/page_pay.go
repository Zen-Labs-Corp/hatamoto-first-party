package main

import (
	"strconv"
	"strings"
	"time"
)

// openCheckout is the Checkout a customer already started for a class.
type openCheckout struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expires_at"`
	ProductID int64     `json:"product_id"`
}

// holdCheckoutSQL is the Checkout behind the customer's held card booking of
// a session: $1 customer, $2 session. Null without one.
const holdCheckoutSQL = `SELECT (SELECT jsonb_build_object('url', p.checkout_url, 'expires_at', p.checkout_expires_at, 'product_id', p.product_id)
  FROM cb_bookings b JOIN cb_purchases p ON p.id = b.purchase_id
 WHERE b.customer_id = $1::bigint AND b.session_id = $2::bigint AND b.status = 'held' AND b.source = 'card' AND p.status = 'pending' LIMIT 1)`

const (
	payNote         = "Card details are entered on Stripe's page."
	introRefusedMsg = "The intro offer is for first visits only."
	payHeldMsg      = "Your spot is held while you pay."
	payHoldingMsg   = "We're holding your spot. It is released if payment does not start."
)

// appliesDay is the applies_to of a product for desk days: a day pass is a
// drop-in with it, "10 days" a pack. It never pays a class.
const appliesDay = "kind:day"

// appliesToSession reports that a product may be used for a session of the
// kind ("day" or "class") and, for a class, its category ("" = unknown).
func appliesToSession(p product, sessionKind, category string) bool {
	if sessionKind == "day" {
		return p.AppliesTo == appliesDay
	}
	return appliesToClass(p, category)
}

// appliesToClass reports that a product may be used for a class of the
// category ("" = unknown).
func appliesToClass(p product, category string) bool {
	if p.AppliesTo == "all" {
		return true
	}
	c, ok := strings.CutPrefix(p.AppliesTo, "category:")
	return ok && category != "" && c == category
}

// payStep turns the screen book picked into the pay screen when Stripe can
// take the payment: where the customer would pay at the desk or has no way to
// pay, and where a held card booking is waiting for its payment. It reads the
// Stripe settings, the products and the open Checkout only then, so the
// screens of customers with a credit or a membership cost nothing extra. It
// fails open: any error leaves book's screen.
func payStep(c map[string]any, v *bookView, id int64, q map[string]string, sess *customerSession, s settings) map[string]any {
	if v == nil || sess == nil {
		return c
	}
	screen, _ := c["screen"].(string)
	holding := screen == "booked" && v.BookingStatus != nil && *v.BookingStatus == "held" && v.BookingSource == "card"
	desk := screen == "confirm" && c["expect"] == "desk"
	if screen == "booked" && !holding && q["owing"] != "" {
		return owingLine(c, q["owing"], v.BookingCount)
	}
	if !holding && !desk && screen != "pay" {
		return c
	}
	cfg, err := loadStripeConfig()
	if err != nil {
		logStep("page stripe", err)
		return c
	}
	if !cfg.ready() {
		// book's screen: the desk or the studio. The desk only when a product fits.
		if desk {
			if products, err := loadProducts(); err != nil {
				logStep("page products", err)
			} else if category, used := payCatalog(v, sess, products); deskProduct(products, 0, category, used) == nil {
				return noDeskScreen(c)
			}
		}
		return c
	}
	ensureStripeMode(cfg)
	sid := strconv.FormatInt(id, 10)
	if holding {
		var open *openCheckout
		if err := dbJSON(holdCheckoutSQL, &open, sess.CustomerID, id); err != nil {
			logStep("page checkout", err)
			return c
		}
		if open == nil || open.URL == "" || !checkoutURLOK(open.URL) || !open.ExpiresAt.After(now()) {
			c["screen"], c["text"] = "pay", payHoldingMsg
			return c
		}
		c["screen"], c["text"], c["open_url"] = "pay", payHeldMsg, open.URL
		c["abandon"] = map[string]any{"csrf": sess.CSRF, "session": sid, "product": strconv.FormatInt(open.ProductID, 10)}
		return c
	}
	products, err := loadProducts()
	if err != nil {
		logStep("page products", err)
		return c
	}
	category, used := payCatalog(v, sess, products)
	var focus int64
	if n, err := strconv.ParseInt(q["product"], 10, 64); err == nil && n >= 1 && n <= maxID && strconv.FormatInt(n, 10) == q["product"] {
		focus = n
	}
	deskOK := deskProduct(products, 0, category, used) != nil
	if v.MinAge != nil || v.MaxAge != nil {
		// A card booking names nobody, so the age rule is checked at the
		// desk booking only: keep book's confirm screen (its picker and notice).
		if desk && !deskOK {
			return noDeskScreen(c)
		}
		return c
	}
	var offered []product
	for _, p := range products {
		if p.sellable() && appliesToSession(p, v.Kind, category) && !(p.Kind == "intro" && used) {
			offered = append(offered, p)
		}
	}
	if len(offered) == 0 {
		if desk && !deskOK {
			return noDeskScreen(c)
		}
		return c
	}
	for k, val := range payContent(id, sess, offered, products, s, used, focus, s.PayAtDesk && deskOK) {
		c[k] = val
	}
	c["screen"] = "pay"
	return c
}

// payCatalog is what the pay step needs of the catalogue: the category of the
// class (read only when a product is limited to a category) and whether the
// customer has used the intro offer (read only when an intro could apply; when
// unsure it counts as used, so the intro is not offered).
func payCatalog(v *bookView, sess *customerSession, products []product) (category string, used bool) {
	for _, p := range products {
		if strings.HasPrefix(p.AppliesTo, "category:") && v.ClassID != nil {
			category = classCategory(*v.ClassID)
			break
		}
	}
	used, err := introBars(products, sess.CustomerID, category)
	if err != nil {
		logStep("page intro", err)
		used = true
	}
	return category, used
}

// introBars reports whether the customer has used the intro offer while an
// active intro applies to the class (the intro is read only then). The page and
// the booking share it, so what the page offers is what the server accepts.
func introBars(products []product, customer int64, category string) (bool, error) {
	for _, p := range products {
		if p.Kind == "intro" && p.Active && appliesToClass(p, category) {
			return introUsed(customer)
		}
	}
	return false, nil
}

// noDeskScreen replaces a desk confirm when no product fits the desk: the
// customer has to ask the studio.
func noDeskScreen(c map[string]any) map[string]any {
	c["screen"], c["text"] = "pay", "You need a class pack or membership to book this class. Please contact us."
	delete(c, "expect")
	return c
}

// payContent is the content of the pay screen besides the class lines: the
// products to choose from (checked: the one the visitor came for, else the
// intro offer, else the first), the Stripe form and the desk form. Prices come from the product rows
// and are shown only: the server reads the product id and nothing else.
func payContent(sessionID int64, sess *customerSession, offered, all []product, s settings, introUsed bool, focus int64, desk bool) map[string]any {
	sid := strconv.FormatInt(sessionID, 10)
	checked := offered[0].ID
	for _, p := range offered {
		if p.Kind == "intro" {
			checked = p.ID
			break
		}
	}
	for _, p := range offered {
		if p.ID == focus {
			checked = p.ID
		}
	}
	options := make([]map[string]any, 0, len(offered))
	hasIntro := false
	for _, p := range offered {
		hasIntro = hasIntro || p.Kind == "intro"
		options = append(options, map[string]any{
			"id": strconv.FormatInt(p.ID, 10), "label": payLabel(p), "price": shortMoney(p.PriceCents, p.Currency),
			"terms": planTerms(p), "renewal": renewalTerms(p, s), "checked": p.ID == checked,
		})
	}
	greeting := "Pick how you want to pay for this class."
	if hasIntro {
		greeting = "First time with us? " + greeting
	}
	button := "Pay with Stripe"
	if len(offered) == 1 {
		button = "Pay " + shortMoney(offered[0].PriceCents, offered[0].Currency) + " with Stripe"
	}
	c := map[string]any{
		"greeting": greeting, "options": options, "csrf": sess.CSRF, "session": sid, "button": button, "note": payNote,
	}
	for _, p := range all {
		if p.ID == focus && p.Kind == "intro" && p.Active && introUsed {
			c["intro_refused"] = introRefusedMsg
		}
	}
	if desk {
		c["desk"] = "Pay at the desk"
	}
	return c
}

// payLabel is the name of a product on the pay screen.
func payLabel(p product) string {
	if p.Kind == "intro" && p.Credits != nil {
		return "Intro: " + classes(*p.Credits)
	}
	return p.Name
}

// lowestDropIn is the cheapest active drop-in, nil when there is none.
func lowestDropIn(ps []product) *product {
	var low *product
	for i, p := range ps {
		if p.Kind == "drop-in" && p.Active && !strings.HasPrefix(p.AppliesTo, "room:") && p.AppliesTo != appliesDay && (low == nil || p.PriceCents < low.PriceCents) {
			low = &ps[i]
		}
	}
	return low
}

// deskProduct is the product a desk booking owes: the named product when it is
// an active drop-in or an intro the customer may have, that applies to this
// class and is not for one room; else the cheapest drop-in; else an intro the customer may have.
// nil: nothing fits, so the desk is not offered.
func deskProduct(ps []product, named int64, category string, introUsed bool) *product {
	fits := func(p product) bool {
		if !p.Active || strings.HasPrefix(p.AppliesTo, "room:") {
			return false
		}
		return appliesToClass(p, category) && (p.Kind == "drop-in" || (p.Kind == "intro" && !introUsed))
	}
	for i, p := range ps {
		if named > 0 && p.ID == named && fits(p) {
			return &ps[i]
		}
	}
	if low := lowestDropIn(ps); low != nil {
		return low
	}
	for i, p := range ps {
		if p.Kind == "intro" && fits(p) {
			return &ps[i]
		}
	}
	return nil
}

// owingLine adds what a desk booking owes to the booked screen. The price is
// the server's: the query only names a drop-in or an intro, anything else owes
// the cheapest drop-in, once for each attendee of the booking (n). It fails open: no line when the products cannot be read.
func owingLine(c map[string]any, raw string, n int) map[string]any {
	products, err := loadProducts()
	if err != nil {
		logStep("page products", err)
		return c
	}
	id, _ := parseSessionID(raw)
	owing := lowestDropIn(products)
	for i, p := range products {
		if p.ID == id && p.Active && (p.Kind == "drop-in" || p.Kind == "intro") && !strings.HasPrefix(p.AppliesTo, "room:") && p.AppliesTo != appliesDay {
			owing = &products[i]
		}
	}
	if owing != nil {
		c["owing"] = "You pay " + deskTimes(n, shortMoney(owing.PriceCents, owing.Currency)) + " at the desk."
	}
	return c
}
