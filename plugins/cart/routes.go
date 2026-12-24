package main

import (
	"math"
	"mime"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnHTTP(serve) }

// maxFormBody caps a form post. The largest real one is a 500 character note.
const maxFormBody = 8192

// settings is the part of the plugin settings the catalogue reads.
type settings struct {
	Currency, NewStock string
	OversellDefault    string // oversell_default: deny or continue
	LowStock           int    // low_stock_threshold, 0-999
	LowStockHour       string // low_stock_hour "HH:MM", UTC
}

var (
	currencyRe = regexp.MustCompile(`^[A-Z]{3}$`)
	hourRe     = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
)

// readSettings reads the settings with the contract defaults for a missing or
// malformed value. It fails only when the host does.
func readSettings() (settings, error) {
	s := settings{Currency: "GBP", NewStock: "sold_out", OversellDefault: oversellDeny, LowStock: 3, LowStockHour: "08:00"}
	var raw map[string]any
	if err := callHost(sdk.FnSettingsGet, struct{}{}, &raw); err != nil {
		return s, err
	}
	if c, _ := raw[sCurrency].(string); currencyRe.MatchString(c) {
		s.Currency = c
	}
	if n, _ := raw[sNewStock].(string); n == "untracked" {
		s.NewStock = n
	}
	if n, _ := raw[sOversellDefault].(string); n == oversellContinue {
		s.OversellDefault = n
	}
	if n, ok := raw[sLowStock].(float64); ok && n == math.Trunc(n) && n >= 0 && n <= 999 {
		s.LowStock = int(n)
	}
	if h, _ := raw[sLowStockHour].(string); hourRe.MatchString(h) {
		s.LowStockHour = h
	}
	return s, nil
}

// serve answers the form routes and the signed webhook (which has its own
// rules and comes first). A visitor never sees an error page: a
// refusal or a failure is a 303 with a message cookie. The one exception is a
// cross-site post (CONTRACT.md § 8): 403, no cookie, no host call.
func serve(r sdk.HTTPRequest) (resp sdk.HTTPResponse, err error) {
	if r.Method == "POST" && (r.Pattern == routeWebhook || (r.Pattern == "" && r.Path == routeWebhook)) {
		return webhookRoute(r), nil
	}
	// The feed is a cacheable GET with its own failure answer, so it comes
	// before the POST-only switch and the 303 recover.
	if r.Method == "GET" && (r.Pattern == routeFeed || (r.Pattern == "" && r.Path == routeFeed)) {
		return feedRoute(), nil
	}
	// The summary is a private GET with its own failure answer, for the same reason.
	if r.Method == "GET" && (r.Pattern == routeSummary || (r.Pattern == "" && r.Path == routeSummary)) {
		return summaryRoute(r), nil
	}
	// A download link comes from pages and mail, so it has no cross-site rule.
	if r.Method == "GET" && (r.Pattern == routeDL || (r.Pattern == "" && strings.HasPrefix(r.Path, dlPathPrefix))) {
		return downloadRoute(r), nil
	}
	// The one-click unsubscribe comes from a mail provider: no cookie, a token in the query.
	if r.Method == "POST" && (r.Pattern == routeUnsubscribe || (r.Pattern == "" && r.Path == routeUnsubscribe)) {
		return unsubscribeRoute(r), nil
	}
	if isAdmin(r) {
		return serveAdmin(r), nil
	}
	pattern := r.Pattern
	if pattern == "" {
		pattern = r.Path
	}
	defer func() {
		if rec := recover(); rec != nil {
			if pattern == routeOrders {
				resp, err = lookupDone(), nil
				return
			}
			resp, err = see303(pathCart, msgCookie(cartmath.Refusal{Code: "error"})), nil
		}
	}()
	var handle func(url.Values, map[string]string) sdk.HTTPResponse
	switch {
	case r.Method != "POST":
	case pattern == routeAdd:
		handle = func(f url.Values, c map[string]string) sdk.HTTPResponse { return add(f, c[cookieCart]) }
	case pattern == routeUpdate:
		handle = func(f url.Values, c map[string]string) sdk.HTTPResponse { return update(f, c[cookieCart]) }
	case pattern == routeRemove:
		handle = func(f url.Values, c map[string]string) sdk.HTTPResponse { return remove(f, c[cookieCart]) }
	case pattern == routeNote:
		handle = func(f url.Values, c map[string]string) sdk.HTTPResponse { return note(f, c[cookieCart]) }
	case pattern == routeDiscount:
		handle = func(f url.Values, c map[string]string) sdk.HTTPResponse { return applyDiscount(f, c[cookieCart]) }
	case pattern == routeGiftCard:
		handle = func(f url.Values, c map[string]string) sdk.HTTPResponse { return balanceCheck(f, c[cookieCart]) }
	case pattern == routeGiftCardApply:
		handle = func(f url.Values, c map[string]string) sdk.HTTPResponse { return applyGiftCard(f, c[cookieCart]) }
	case pattern == routeAlert:
		handle = func(f url.Values, _ map[string]string) sdk.HTTPResponse { return alertSignup(f) }
	case pattern == routeAlertConfirm:
		handle = func(f url.Values, _ map[string]string) sdk.HTTPResponse { return alertConfirm(f) }
	case pattern == routeCheckout:
		handle = func(f url.Values, c map[string]string) sdk.HTTPResponse { return checkout(f, c[cookieCart]) }
	case pattern == routePay:
		handle = func(f url.Values, c map[string]string) sdk.HTTPResponse { return pay(f) }
	case pattern == routeWithdraw:
		handle = func(f url.Values, _ map[string]string) sdk.HTTPResponse { return withdraw(f) }
	case pattern == routeReorder:
		handle = func(f url.Values, c map[string]string) sdk.HTTPResponse { return reorder(f, c[cookieCart]) }
	case pattern == routeOrders:
		handle = func(f url.Values, _ map[string]string) sdk.HTTPResponse { return lookupOrders(f) }
	}
	if handle == nil {
		return plain(404, "Not found"), nil
	}
	if headerValue(r.Headers, hdrFetchSite) == "cross-site" {
		return plain(403, "Forbidden"), nil
	}
	form, ok := parseForm(r)
	if !ok {
		if pattern == routeOrders {
			return lookupDone(), nil
		}
		return see303(pathCart), nil
	}
	return handle(form, r.Cookies), nil
}

func plain(status int, body string) sdk.HTTPResponse {
	return sdk.HTTPResponse{Status: status, Body: body,
		Headers: map[string]string{"Content-Type": "text/plain", "Cache-Control": "no-store"}}
}

// headerValue looks a request header up whatever the case of its name.
func headerValue(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// parseForm reads a url-encoded form post of up to 8 KiB.
func parseForm(r sdk.HTTPRequest) (url.Values, bool) {
	mt, _, err := mime.ParseMediaType(headerValue(r.Headers, "content-type"))
	if err != nil || mt != "application/x-www-form-urlencoded" || r.BodyB64 != "" || len(r.Body) > maxFormBody {
		return nil, false
	}
	v, err := url.ParseQuery(r.Body)
	return v, err == nil
}

// see303 answers 303 to a same-site path built by the plugin, never taken from
// a form. A path that is not one falls back to the cart page.
func see303(path string, cookies ...sdk.SetCookie) sdk.HTTPResponse {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsFunc(path, func(r rune) bool { return r == '\\' || unicode.IsControl(r) }) {
		path = pathCart
	}
	return sdk.HTTPResponse{Status: 303, Headers: map[string]string{"Location": path, "Cache-Control": "no-store"}, SetCookies: cookies}
}

// stripeHost is the one off-site host a redirect may name (plugin.json redirect_hosts).
const stripeHost = "checkout.stripe.com"

// seeStripe answers 303 to Stripe's hosted payment page. Any other address, or
// one with odd bytes, falls back to the same-site path. It is the only
// redirect that leaves the site; see303 stays same-site.
func seeStripe(raw, fallback string, cookies ...sdk.SetCookie) sdk.HTTPResponse {
	if !stripeLocationOK(raw) {
		return see303(fallback, cookies...)
	}
	return sdk.HTTPResponse{Status: 303, Headers: map[string]string{"Location": raw, "Cache-Control": "no-store"}, SetCookies: cookies}
}

// stripeLocationOK reports an https address on the Stripe checkout host with no
// user info, port, control byte, space or backslash.
func stripeLocationOK(raw string) bool {
	if strings.ContainsFunc(raw, func(r rune) bool { return r <= 0x20 || r == 0x7f || r == '\\' }) {
		return false
	}
	if !strings.HasPrefix(raw, "https://"+stripeHost+"/") {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == stripeHost && u.User == nil && u.Port() == "" && u.Opaque == ""
}

// refuse answers a refused change: 303 with the message code, no cookie for a
// cart, nothing written.
func refuse(path, code string, n int) sdk.HTTPResponse {
	return see303(path, msgCookie(cartmath.Refusal{Code: code, N: n}))
}

// request is what add and update both need: the validated form, the product
// from its entry, the chosen variant and the live cart.
type request struct {
	set    settings
	p      product
	v      variant
	sel    int // the selection number of the option values, 0 for none
	qty    int
	cartID string // the id a write goes to
	live   bool   // that cart exists
	lines  []cartLine
	line   *cartLine      // the line of this product and variant, nil when new
	others int            // quantity of this product's other variants
	pwyw   *int64         // the buyer's amount of a pay what you want line
	gift   *giftLineInput // the recipient of a gift card line, nil to keep the stored one
}

// prepare validates a quantity change. A non-nil response is the refusal; it
// goes back to the product page, or to the cart when toCart is set.
func prepare(form url.Values, cookie string, toCart bool) (*request, *sdk.HTTPResponse) {
	fail := func(path, code string, n int) (*request, *sdk.HTTPResponse) {
		if toCart {
			path = pathCart
		}
		r := refuse(path, code, n)
		return nil, &r
	}
	key := form.Get(fieldVariant)
	if key != "" && !variantKeyRe.MatchString(key) {
		return fail(pathCart, "unknown", 0)
	}
	qty, err := strconv.Atoi(strings.TrimSpace(form.Get(fieldQty)))
	if err != nil {
		return fail(pathCart, "qty", maxLineQty)
	}
	s, err := readSettings()
	if err != nil {
		return fail(pathCart, "error", 0)
	}
	p, code := getProduct(form.Get(fieldEntry), s.Currency)
	if code != "" {
		return fail(pathCart, code, 0)
	}
	if lim := cartmath.LineCap(p.Rules.Step); qty < 1 || qty > lim {
		return fail(p.Path, "qty", lim)
	}
	var v variant
	sel := 0
	if len(p.Options) > 0 && (form.Has(fieldOpt1) || form.Has(fieldOpt2) || form.Has(fieldOpt3)) {
		v, code, sel = resolveOptions(p, [3]string{form.Get(fieldOpt1), form.Get(fieldOpt2), form.Get(fieldOpt3)})
	} else {
		v, code = resolveVariant(p, key)
	}
	if code != "" {
		return fail(p.Path, code, sel)
	}
	rq := &request{set: s, p: p, v: v, qty: qty, sel: sel}
	id, live, err := liveCart(cookie)
	if err != nil {
		return fail(p.Path, "error", 0)
	}
	if live {
		if rq.lines, err = loadLines(id); err != nil {
			return fail(p.Path, "error", 0)
		}
	} else if id, err = newCartID(); err != nil {
		return fail(p.Path, "error", 0)
	}
	rq.cartID, rq.live = id, live
	for i, l := range rq.lines {
		switch {
		case l.ProductID != p.ID:
		case l.VariantKey == v.Key:
			rq.line = &rq.lines[i]
		default:
			rq.others += l.Qty
		}
	}
	return rq, nil
}

// commit checks a proposed line quantity against the rules and the stock and
// stores it. It answers the 303 to path (the product page or the cart).
func (rq *request) commit(newQty int, path string) sdk.HTTPResponse {
	if rf := rq.store(newQty); rf.Code != "" {
		return refuse(path, rf.Code, rf.N)
	}
	return see303(path, cartCookie(rq.cartID))
}

// store is the check half of commit: it checks newQty against the rules and
// the stock and saves the line. A refusal is returned, nothing is written then.
func (rq *request) store(newQty int) cartmath.Refusal {
	if rf := cartmath.Check(rq.p.Rules, rq.others, newQty, rq.line == nil, len(rq.lines)); rf.Code != "" {
		return rf
	}
	stock, err := readStock(rq.p.ID)
	if err != nil {
		return cartmath.Refusal{Code: "error"}
	}
	avail, tracked, _ := availableFor(rq.p, stock, rq.v.Key, rq.set.NewStock)
	if rf := cartmath.Stock(avail, tracked, newQty); rf.Code != "" {
		if rf.Code == cartmath.CodeSoldOut && rq.sel > 0 {
			// The page keeps the choice that sold out.
			rf.N = rq.sel
		}
		return rf
	}
	price := rq.v.Price
	if rq.pwyw != nil {
		price = *rq.pwyw
	}
	if err := saveLine(rq.cartID, rq.p.ID, rq.v.Key, newQty, price, rq.pwyw, rq.gift); err != nil {
		return cartmath.Refusal{Code: "error"}
	}
	return cartmath.Refusal{}
}

// add puts units of a variant into the cart; the price, the rules and the
// redirect come from the entry, never from the form.
func add(form url.Values, cookie string) sdk.HTTPResponse {
	rq, res := prepare(form, cookie, false)
	if res != nil {
		return *res
	}
	if rq.v.pwyw() {
		a, ok := cartmath.PWYWAmount(form.Get(fieldPWYW), rq.set.Currency, *rq.v.PWYWMin, rq.v.PWYWSuggested, maxMoney)
		if !ok {
			return refuse(rq.p.Path, "pwyw", 0)
		}
		rq.pwyw = &a
	}
	if rq.v.giftCard() {
		g, code := readGift(form)
		if code != "" {
			return refuse(rq.p.Path, code, 0)
		}
		rq.gift = &g
	}
	newQty := rq.qty
	if rq.line != nil {
		newQty += rq.line.Qty
	}
	return rq.commit(newQty, rq.p.Path)
}

// readGift reads the recipient fields of a gift card line. An empty recipient
// sends to the buyer, an empty date sends at payment; a message longer than
// its input allows is cut. The refusal code is "" when the fields are fine.
func readGift(form url.Values) (giftLineInput, string) {
	g := giftLineInput{
		To:  strings.TrimSpace(form.Get(fieldGiftTo)),
		Msg: capRunes(plainText(form.Get(fieldGiftMsg), false), maxGiftMessage),
	}
	if g.To != "" && !validEmail(g.To) {
		return g, "email"
	}
	if on := strings.TrimSpace(form.Get(fieldGiftOn)); on != "" {
		d, err := time.Parse("2006-01-02", on)
		today := now().UTC().Truncate(24 * time.Hour)
		if err != nil || d.Before(today) || d.After(today.AddDate(0, 0, giftMaxDays)) {
			return g, "gcdate"
		}
		g.On = d.Format("2006-01-02")
	}
	return g, ""
}

// update sets the quantity of a line that is in the cart.
func update(form url.Values, cookie string) sdk.HTTPResponse {
	rq, res := prepare(form, cookie, true)
	if res != nil {
		return *res
	}
	if rq.line == nil {
		return refuse(pathCart, "gone", 0)
	}
	if rq.v.pwyw() {
		rq.pwyw = rq.line.PWYW
	}
	return rq.commit(rq.qty, pathCart)
}

// remove deletes a line when it is in the cart.
func remove(form url.Values, cookie string) sdk.HTTPResponse {
	key, entry := form.Get(fieldVariant), form.Get(fieldEntry)
	if !validProductID(entry) || key != "" && !variantKeyRe.MatchString(key) {
		return refuse(pathCart, "gone", 0)
	}
	id, live, err := liveCart(cookie)
	if err != nil {
		return refuse(pathCart, "error", 0)
	}
	if !live {
		return see303(pathCart)
	}
	lines, err := loadLines(id)
	if err != nil {
		return refuse(pathCart, "error", 0)
	}
	for _, l := range lines {
		if l.ProductID == entry && l.VariantKey == key {
			if err := deleteLine(id, entry, key); err != nil {
				return refuse(pathCart, "error", 0)
			}
			break
		}
	}
	return see303(pathCart, cartCookie(id))
}

// note stores the cart note: control characters are dropped, more than 500
// characters are refused.
func note(form url.Values, cookie string) sdk.HTTPResponse {
	text := strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, form.Get(fieldNote)))
	if utf8.RuneCountInString(text) > maxNote {
		return refuse(pathCart, "note", 0)
	}
	id, live, err := liveCart(cookie)
	if err != nil {
		return refuse(pathCart, "error", 0)
	}
	if !live {
		// A note alone never makes a cart: the form only shows on a cart with lines.
		return see303(pathCart)
	}
	if err := saveNote(id, text); err != nil {
		return refuse(pathCart, "error", 0)
	}
	return see303(pathCart, cartCookie(id))
}
