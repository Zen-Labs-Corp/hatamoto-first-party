package main

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// holdGrace is added to hold_minutes: Stripe refuses a session that expires
// in under 30 minutes, so the hold outlasts the nominal time by a minute.
const holdGrace = time.Minute

// sessionBudget is how long one checkout request may spend on Stripe; the
// route may run 10 s.
const sessionBudget = 7 * time.Second

const (
	methodDelivery   = "delivery"
	methodCollection = "collection"
	methodDigital    = "digital"

	// Form fields of /checkout and /pay (CONTRACT.md § 19).
	fieldDo      = "do"
	fieldCountry = "country"
	fieldMethod  = "method"
	fieldRegion  = "region"
	fieldTerms   = "terms"
	fieldConfirm = "confirm_" // + the index of the statement
	fieldToken   = "t"
)

const sqlStoreSession = `UPDATE orders SET stripe_session_id = $2, stripe_session_url = $3, session_attempt = $4, updated_at = $5::timestamptz
WHERE id = $1 AND status = 'pending' AND hold_state = 'held'`

var errNoOrigin = errors.New("site address unknown")

// digitalOnly reports a cart with nothing to deliver or collect: every line
// is a download or a gift card.
func (b basket) digitalOnly() bool {
	for _, l := range b.Lines {
		if !l.V.digital() && !l.V.giftCard() {
			return false
		}
	}
	return len(b.Lines) > 0
}

// hasDigital reports a cart with at least one download.
func (b basket) hasDigital() bool {
	for _, l := range b.Lines {
		if l.V.digital() {
			return true
		}
	}
	return false
}

// giftSendAt is the send time of a gift card dated on the given day: giftSendHour
// UTC that day. A day that is not set, or whose time has passed, is "": the
// card goes out at payment.
func giftSendAt(day string, at time.Time) string {
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		return ""
	}
	t := d.Add(giftSendHour * time.Hour)
	if !t.After(at) {
		return ""
	}
	return stamp(t)
}

// hasGiftCards reports a cart with at least one gift card line.
func (b basket) hasGiftCards() bool {
	for _, l := range b.Lines {
		if l.V.giftCard() {
			return true
		}
	}
	return false
}

// giftValue is the value of the gift card lines: unit price times quantity.
func (b basket) giftValue() int64 {
	var sum int64
	for _, l := range b.Lines {
		if l.V.giftCard() {
			sum += l.V.Price * int64(l.Line.Qty)
		}
	}
	return sum
}

// basketLine is a cart line priced from its entry.
type basketLine struct {
	Line cartLine
	P    product
	V    variant
}

// basket is a live cart read from the entries: the price and the rules never
// come from the cart row or a form. The one exception is the amount of a pay
// what you want line, which is re-checked against the variant's bounds on
// every read (see linePrice).
type basket struct {
	Lines      []basketLine
	Items      int64
	Discount   int64            // the items discount; set by the caller after discountFor
	Applied    cartmath.Applied // the discount behind Discount
	Confirms   []string         // each distinct confirm_text, in cart order
	PickupOnly bool
}

// ruleLine is one quantity under a product's purchase rules.
type ruleLine struct {
	Product string
	Qty     int
	Rules   cartmath.Rules
}

// ruleRefusal checks step, minimum and maximum per product over all its
// variants together (CONTRACT.md § 17). First failure wins.
func ruleRefusal(ls []ruleLine) cartmath.Refusal {
	total := map[string]int{}
	for _, l := range ls {
		total[l.Product] += l.Qty
	}
	for _, l := range ls {
		if rf := cartmath.Check(l.Rules, total[l.Product]-l.Qty, l.Qty, false, len(ls)); rf.Code != "" {
			return rf
		}
	}
	return cartmath.Refusal{}
}

// pwywBounds is the range of a pay what you want variant in minor units.
func pwywBounds(v variant) (lo, hi int64) {
	return cartmath.PWYWRange(*v.PWYWMin, v.PWYWSuggested, maxMoney)
}

// linePrice is the unit price of a line: the variant's price, or for a pay
// what you want variant the buyer's amount while it is inside the bounds.
func linePrice(v variant, l cartLine) (int64, bool) {
	if !v.pwyw() {
		return v.Price, true
	}
	if l.PWYW == nil {
		return 0, false
	}
	lo, hi := pwywBounds(v)
	return *l.PWYW, *l.PWYW >= lo && *l.PWYW <= hi
}

// loadBasket prices the lines of a cart from their entries and re-checks the
// purchase rules. A non-empty refusal says why the cart cannot be bought.
func loadBasket(lines []cartLine, cur string) (basket, cartmath.Refusal) {
	var b basket
	deadline := now().Add(priceBudget)
	products := map[string]product{}
	var rules []ruleLine
	for _, l := range lines {
		p, seen := products[l.ProductID]
		if !seen {
			if now().After(deadline) {
				return b, cartmath.Refusal{Code: "error"}
			}
			var code string
			if p, code = getProduct(l.ProductID, cur); code != "" {
				return b, cartmath.Refusal{Code: code}
			}
			products[l.ProductID] = p
		}
		v, code := resolveVariant(p, l.VariantKey)
		if code != "" {
			return b, cartmath.Refusal{Code: "gone"}
		}
		price, ok := linePrice(v, l)
		if !ok {
			return b, cartmath.Refusal{Code: "pwyw"}
		}
		v.Price = price
		b.Lines = append(b.Lines, basketLine{l, p, v})
		b.Items += v.Price * int64(l.Qty)
		b.PickupOnly = b.PickupOnly || p.PickupOnly
		if p.Confirm != "" && !containsString(b.Confirms, p.Confirm) {
			b.Confirms = append(b.Confirms, p.Confirm)
		}
		rules = append(rules, ruleLine{l.ProductID, l.Qty, p.Rules})
	}
	return b, ruleRefusal(rules)
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// chooseCountry is the cart's stored country when a zone serves it, else the
// shop's country, else the first country of the first zone.
func chooseCountry(f flow, zs []zone, stored string) string {
	for _, c := range []string{stored, f.Country} {
		if _, ok := zoneFor(zs, c); ok && c != "" {
			return c
		}
	}
	if len(zs) > 0 && len(zs[0].Countries) > 0 {
		return zs[0].Countries[0]
	}
	return f.Country
}

// rateIn finds a rate of a zone by key.
func rateIn(z zone, key string) (cartmath.Rate, bool) {
	for _, r := range z.Rates {
		if r.Key == key {
			return r, true
		}
	}
	return cartmath.Rate{}, false
}

// choice is the way of receiving the order a form named.
type choice struct {
	Method string
	Zone   *zone
	Rate   cartmath.Rate
	Pickup *pickup
}

// resolveMethod reads a method value: "rate:<zone id>:<key>" for a rate of
// the zone serving the country, "pickup:<id>" for an active collection point.
// A cart holding a pickup-only product cannot be delivered.
func resolveMethod(v string, b basket, zs []zone, pickups []pickup, country, postcode string) (choice, bool) {
	parts := strings.Split(v, ":")
	switch {
	case len(parts) == 3 && parts[0] == "rate" && !b.PickupOnly:
		zid, err := strconv.ParseInt(parts[1], 10, 64)
		z, ok := zoneFor(zs, country)
		if err != nil || !ok || z.ID != zid {
			return choice{}, false
		}
		r, ok := rateIn(z, parts[2])
		// a rate that is not offered comes back too, so the caller can tell why
		return choice{Method: methodDelivery, Zone: &z, Rate: r}, ok && cartmath.Offered(r, basketBasis(b), postcode, true)
	case len(parts) == 2 && parts[0] == "pickup":
		id, err := strconv.ParseInt(parts[1], 10, 64)
		for i := range pickups {
			if err == nil && pickups[i].ID == id {
				return choice{Method: methodCollection, Pickup: &pickups[i]}, true
			}
		}
	}
	return choice{}, false
}

// regionOptions is the region options of a delivery choice, none when the
// zone has no regions or the country offers no list.
func regionOptions(c choice, country string) []cartmath.Option {
	if c.Zone == nil || len(c.Zone.Regions) == 0 {
		return nil
	}
	return cartmath.RegionOptions(country, c.Zone.Regions)
}

// taxIncluded is the tax part of a total shown when prices include tax and
// Stripe does not compute it; 0 shows no tax part.
func taxIncluded(f flow, total int64) int64 {
	if f.InclTax && !f.AutoTax && f.TaxRate > 0 {
		return cartmath.TaxIncluded(total, f.TaxRate)
	}
	return 0
}

// warnCode logs one warn line: what failed and a fixed code, never a message,
// key, URL or body.
func warnCode(what string, err error) {
	code := "error"
	var he *sdk.HostError
	if errors.As(err, &he) {
		code = he.Code
	}
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "cart checkout " + what + " failed: " + code}, nil)
}

// checkout answers POST /checkout: do=country stores the country, do=pay
// holds the stock and opens the Stripe session. A visitor always gets a 303.
func checkout(form url.Values, cookie string) sdk.HTTPResponse {
	switch form.Get(fieldDo) {
	case "country":
		return setCountry(form.Get(fieldCountry), cookie)
	case "pay":
		return startPayment(form, cookie)
	}
	return see303(pathCheckout)
}

// setCountry stores the country chosen with "Update" when a zone serves it.
func setCountry(cc, cookie string) sdk.HTTPResponse {
	id, live, err := liveCart(cookie)
	if err != nil {
		return refuse(pathCart, "error", 0)
	}
	if !live {
		return see303(pathCart)
	}
	if !countryRe.MatchString(cc) {
		return refuse(pathCheckout, "region", 0)
	}
	zs, err := loadZones()
	if err != nil {
		return refuse(pathCheckout, "error", 0)
	}
	if _, ok := zoneFor(zs, cc); !ok {
		return refuse(pathCheckout, "region", 0)
	}
	if err := saveCountry(id, cc); err != nil {
		return refuse(pathCheckout, "error", 0)
	}
	return see303(pathCheckout, cartCookie(id))
}

// startPayment is do=pay: every check first, then one statement holds the
// stock and writes the order, then Stripe is called. Nothing is read from the
// form but the choices; any failure after the hold releases it at once.
func startPayment(form url.Values, cookie string) sdk.HTTPResponse {
	f, err := readFlow()
	if err != nil {
		return refuse(pathCart, "error", 0)
	}
	if !f.ready() {
		return refuse(pathCheckout, "payment", 0)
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
	if len(lines) == 0 {
		return see303(pathCart)
	}
	// The instance may hold collection lists from earlier pages; free them so the
	// order and the payment session never wait on a heap that cannot grow.
	freeInstanceMemory()
	b, rf := loadBasket(lines, f.Currency)
	if rf.Code != "" {
		return refuse(pathCart, rf.Code, rf.N)
	}
	zs, err := loadZones()
	if err != nil {
		return refuse(pathCheckout, "error", 0)
	}
	pickups, err := loadPickups()
	if err != nil {
		return refuse(pathCheckout, "error", 0)
	}
	stored, err := cartCountry(id)
	if err != nil {
		return refuse(pathCheckout, "error", 0)
	}
	country := chooseCountry(f, zs, stored)
	who := lazyVisitor()
	v := who()
	email := strings.TrimSpace(form.Get(fieldEmail))
	if v.identified() && v.Email != "" {
		email = v.Email // the verified address wins over the form
	}
	if !validEmail(email) {
		return refuse(pathCheckout, "email", 0)
	}
	// A discount that cannot be read refuses: charging more than the page showed is worse (plan D16).
	if err := cartDiscount(f, &b, id, who); err != nil {
		return refuse(pathCheckout, "error", 0)
	}
	var c choice
	region := ""
	if b.digitalOnly() {
		c = choice{Method: methodDigital}
	} else {
		postcode := capRunes(form.Get(fieldPostcode), maxPostcodeInput)
		var ok bool
		c, ok = resolveMethod(form.Get(fieldMethod), b, zs, pickups, country, postcode)
		if !ok {
			if postcodeRefused(c, b, postcode) {
				return refuse(pathCheckout, "postcode", 0)
			}
			return refuse(pathCheckout, "method", 0)
		}
		if opts := regionOptions(c, country); len(opts) > 0 {
			region = form.Get(fieldRegion)
			if !hasOption(opts, region) {
				return refuse(pathCheckout, "region", 0)
			}
		}
	}
	if !ticked(form, b) {
		return refuse(pathCheckout, "ticks", 0)
	}
	consent := b.hasDigital() && f.withdrawalOn()
	if consent && form.Get(fieldConsentDigital) != "1" {
		return refuse(pathCheckout, "consent", 0)
	}

	o := newOrder{CartID: id, Method: c.Method, Country: country, Region: region, Currency: f.Currency,
		Items: b.Items, DigitalConsent: consent, RemindConsent: form.Get(fieldRemind) == "1",
		ReviewConsent: f.ReviewRequests == "opt_in" && form.Get(fieldReview) == "1", NewsConsent: f.NewsletterTick && form.Get(fieldNews) == "1", Untracked: f.NewStock == "untracked", HoldUntil: now().Add(time.Duration(f.HoldMinutes)*time.Minute + holdGrace)}
	if o.Token, err = newToken(); err != nil {
		return refuse(pathCheckout, "error", 0)
	}
	switch c.Method {
	case methodDelivery:
		o.ZoneID, o.RateKey, o.RateName = &c.Zone.ID, c.Rate.Key, c.Rate.Name
	case methodCollection:
		o.PickupID = &c.Pickup.ID
		o.Pickup = orderPickup{Name: c.Pickup.Name, Address: c.Pickup.Address, Hours: c.Pickup.Hours, Instructions: c.Pickup.Instructions, ReadyText: c.Pickup.ReadyText}
	}
	var table cartmath.TaxTable
	if f.taxMode() == taxTable {
		if table, _, err = loadTaxTable(f); err != nil {
			return refuse(pathCheckout, "error", 0)
		}
	}
	taxCountry := country
	if c.Method != methodDelivery {
		taxCountry = f.Country
	}
	pr := priceOrder(f, b, c, table, taxCountry, region)
	o.Shipping, o.TaxIncl, o.Total = pr.Shipping, pr.Tax, pr.Total
	o.CheckoutEmail = email
	o.Subject = v.Subject
	// An earlier pending order of this cart gives its units and its card part back first, so the card is priced on its full balance.
	old, err := releaseCartPending(id)
	if err != nil {
		return refuse(pathCheckout, "error", 0)
	}
	dl := newDeadline(sessionBudget)
	defer func() {
		for _, s := range old {
			_ = stripeExpireSessionBy(f, s, dl)
		}
	}()

	card, applied, err := loadCartCard(id, f.Currency)
	if err != nil {
		return refuse(pathCheckout, "error", 0)
	}
	if applied && card == nil {
		// The applied card is no longer live: the cart page shows the total without it.
		if err := clearCartCard(id); err != nil {
			return refuse(pathCheckout, "error", 0)
		}
		return refuse(pathCart, "gcnone", 0)
	}
	if card != nil {
		part, rf := cartmath.GiftPart(o.Total, card.Balance, stripeMinCharge, f.taxMode() == taxStripe)
		if rf.Code != "" {
			return refuse(pathCart, rf.Code, 0)
		}
		if part > 0 {
			o.GiftcardID, o.GiftcardTotal = &card.ID, part
		}
	}
	if ap := b.Applied; !ap.None() {
		o.DiscountID, o.DiscountCode, o.DiscountTotal = &ap.Discount.ID, ap.Discount.Code, ap.Off
		if ap.Discount.OncePerEmail {
			o.EmailHash = emailHash(email)
		}
	}
	for _, text := range b.Confirms {
		o.Confirms = append(o.Confirms, confirm{Text: text})
	}
	for i, l := range b.Lines {
		sku, weight := l.P.lineFacts(l.Line.VariantKey)
		var share int64
		if len(b.Applied.Alloc) == len(b.Lines) {
			share = b.Applied.Alloc[i]
		}
		taxCode := l.P.TaxCode
		if l.V.giftCard() {
			weight, taxCode = 0, taxCodeNontaxable
		}
		o.Lines = append(o.Lines, holdLine{Discount: share, ProductID: l.Line.ProductID, VariantKey: l.Line.VariantKey, Name: l.P.Name, VariantLabel: l.V.Label,
			SKU: sku, TaxCode: taxCode, Unit: l.V.Price, Qty: l.Line.Qty, WeightG: weight, NoWithdrawal: l.P.NoWithdrawal,
			Oversell: oversellOf(l.P, l.Line.VariantKey)})
		if l.V.giftCard() {
			g := &o.Lines[len(o.Lines)-1]
			g.Gift, g.GiftTo, g.GiftMsg, g.GiftSendAt = true, l.Line.GiftTo, l.Line.GiftMsg, giftSendAt(l.Line.GiftOn, now())
		}
	}

	orderID, err := reserveOrder(o)
	if errors.Is(err, errShort) || errors.Is(err, errCartHeld) {
		// A submit that ran at the same time may hold this cart's stock now: the
		// buyer goes on to its pay step, not to "Sold out" over their own hold.
		if tok, terr := cartHoldToken(id); terr == nil && tok != "" {
			return see303(payStepPath(tok), cartCookie(id))
		}
		if errors.Is(err, errCartHeld) {
			return refuse(pathCheckout, "error", 0)
		}
		code, n := shortRefusal(b, f.NewStock)
		return refuse(pathCart, code, n)
	}
	if errors.Is(err, errDiscountUsed) {
		return discountUsedAnswer(o.DiscountCode)
	}
	if errors.Is(err, errGiftUsed) {
		_ = clearCartCard(id)
		return refuse(pathCart, "gcnone", 0)
	}
	if err != nil {
		return refuse(pathCheckout, "error", 0)
	}
	order, err := loadOrder(orderID)
	if err != nil || order == nil {
		releaseHold(orderID, "")
		return refuse(pathCheckout, "error", 0)
	}
	if paidWhole(order) {
		return bookGiftOnly(f, order, id)
	}
	sessionURL, err := openSession(f, order, c.Rate, 1, dl)
	if err != nil {
		warnCode("session", err)
		_, _ = releaseHold(orderID, "")
		return refuse(pathCheckout, "payment", 0)
	}
	return seeStripe(sessionURL, payStepPath(o.Token), cartCookie(id))
}

// discountUsedAnswer is the answer to a discount the hold refused: a code goes
// back to the cart as refused (no oracle), an automatic offer re-renders
// /checkout without it (plan D15).
func discountUsedAnswer(code string) sdk.HTTPResponse {
	if code != "" {
		return see303(pathCart + "?" + qCode + "=" + codeRefused)
	}
	return see303(pathCheckout)
}

// payStepPath is the pay step of an order.
func payStepPath(token string) string {
	return pathCheckout + "?step=pay&t=" + token
}

func hasOption(opts []cartmath.Option, v string) bool {
	for _, o := range opts {
		if v != "" && o.Value == v {
			return true
		}
	}
	return false
}

// ticked is true when every confirmation statement of the cart and the terms
// box are ticked.
func ticked(form url.Values, b basket) bool {
	for i := range b.Confirms {
		if form.Get(fieldConfirm+strconv.Itoa(i)) != "1" {
			return false
		}
	}
	return form.Get(fieldTerms) == "1"
}

// shortRefusal names the first line the stock cannot cover, for the message
// after a refused hold. "soldout" when none can be named.
func shortRefusal(b basket, newStock string) (string, int) {
	for _, l := range b.Lines {
		stock, err := readStock(l.Line.ProductID)
		if err != nil {
			continue
		}
		avail, tracked, _ := availableFor(l.P, stock, l.Line.VariantKey, newStock)
		if rf := cartmath.Stock(avail, tracked, l.Line.Qty); rf.Code != "" {
			return rf.Code, rf.N
		}
	}
	return "soldout", 0
}

// sqlCouponOpen marks an order whose session carries a Stripe coupon that the
// clean-up has still to delete, and records the attempt that owns the coupon
// (before the session exists) so a failed session create is still cleaned.
const sqlCouponOpen = `UPDATE orders SET coupon_state = 'open', session_attempt = GREATEST(session_attempt, $3), updated_at = $2::timestamptz WHERE id = $1`

// openSession creates the Stripe session of an order's attempt from the stored
// order and records it, and returns the address of its payment page. A session
// that cannot be recorded is closed again.
func openSession(f flow, o *orderView, rate cartmath.Rate, attempt int, dl deadline) (string, error) {
	origin := siteOrigin()
	if origin == "" {
		return "", errNoOrigin
	}
	var coupon string
	if o.DiscountTotal+o.GiftcardTotal > 0 {
		// Marked before it is created: a crash between the two never leaks an unmarked coupon.
		if err := dbExec(sqlCouponOpen, o.ID, stamp(now()), attempt); err != nil {
			return "", err
		}
		var err error
		if coupon, err = stripeCreateCoupon(f, o, attempt, dl); err != nil {
			return "", err
		}
	}
	promo := f.Promo
	if promo && coupon == "" && f.DiscountCodes {
		// Stripe takes a coupon or the promotion box, not both: a live code or
		// offer (or a read that failed) turns the box off.
		if live, err := anyLiveDiscount(now()); err != nil || live {
			promo = false
		}
	}
	customer := stripeCustomerFor(f, o, dl)
	sid, pageURL, err := stripeCreateSession(f, sessionForm(*o, f, origin, rate, coupon, promo, customer), sessionKey(o.Token, attempt), dl)
	if err != nil && customer != "" && errors.Is(err, errProviderRefused) {
		// The customer may be gone at Stripe: forget it, the next attempt makes a new one.
		_ = dbExec(sqlDropStripeCustomer, o.Subject, stripeLive(f), customer)
		// Fail open: this attempt goes on with the customer email.
		sid, pageURL, err = stripeCreateSession(f, sessionForm(*o, f, origin, rate, coupon, promo, ""), sessionKey(o.Token, attempt)+"-e", dl)
	}
	if err != nil {
		return "", err
	}
	if !checkoutURLOK(pageURL) {
		_ = stripeExpireSessionBy(f, sid, dl)
		return "", errProviderBadAnswer
	}
	n, err := dbExecN(sqlStoreSession, o.ID, sid, pageURL, attempt, stamp(now()))
	if err != nil || n != 1 {
		_ = stripeExpireSessionBy(f, sid, dl)
		if err == nil {
			err = errState
		}
		return "", err
	}
	return pageURL, nil
}

// pay answers POST /pay: the restart of a payment whose hold ended. The order
// is priced again from the entries; any change sends the buyer back to
// /checkout. It takes the units again, opens a new session attempt, and closes
// the old session once the new one is stored.
func pay(form url.Values) sdk.HTTPResponse {
	o, err := loadOrderByToken(form.Get(fieldToken))
	if err != nil {
		return refuse(pathCart, "error", 0)
	}
	if o == nil {
		return see303(pathCart)
	}
	switch o.Status {
	case "pending", "expired":
	case "cancelled", "refunded":
		return see303(pathCheckout)
	default:
		return see303(orderPath(o.Token))
	}
	if o.Status == "pending" && o.HoldState == "held" && o.HoldUntil.After(now()) {
		return see303(payStepPath(o.Token))
	}
	freeInstanceMemory()
	f, err := readFlow()
	if err != nil {
		return refuse(pathCart, "error", 0)
	}
	if !f.ready() {
		return refuse(pathCheckout, "payment", 0)
	}
	if o.HoldState == "held" {
		if _, err := releaseHold(o.ID, ""); err != nil {
			return refuse(pathCart, "error", 0)
		}
	}
	rate, rf, ok := repriced(*o, f)
	switch {
	case rf.Code != "":
		return refuse(pathCart, rf.Code, rf.N)
	case !ok:
		return see303(pathCheckout)
	}
	until := now().Add(time.Duration(f.HoldMinutes)*time.Minute + holdGrace)
	var onceHash string
	if o.DiscountOnce {
		onceHash = emailHash(o.CheckoutEmail)
	}
	if o.GiftcardID != nil && o.GiftcardTotal > 0 {
		// A card that was disabled or expired meanwhile is not taken again.
		card, cerr := findCardByID(*o.GiftcardID, o.Currency)
		if cerr != nil {
			return refuse(pathCheckout, "error", 0)
		}
		if card == nil {
			return refuse(pathCart, "gcnone", 0)
		}
	}
	err = reHold(o.ID, until, onceHash)
	if errors.Is(err, errCartHeld) {
		if tok, terr := cartHoldToken(o.CartID); terr == nil && tok != "" {
			return see303(payStepPath(tok))
		}
		// The other hold has lapsed and cron has not released it yet: release it and retry once.
		if _, rerr := releaseCartPending(o.CartID); rerr == nil {
			err = reHold(o.ID, until, onceHash)
		}
	}
	if err != nil {
		switch {
		case errors.Is(err, errShort):
			return refuse(pathCart, "soldout", 0)
		case errors.Is(err, errDiscountUsed):
			return discountUsedAnswer(o.DiscountCode)
		case errors.Is(err, errGiftUsed):
			return refuse(pathCart, "gcnone", 0)
		case errors.Is(err, errState):
			return see303(pathCheckout)
		}
		return refuse(pathCheckout, "error", 0)
	}
	fresh, err := loadOrder(o.ID)
	if err != nil || fresh == nil {
		_, _ = releaseHold(o.ID, "")
		return refuse(pathCheckout, "error", 0)
	}
	if paidWhole(fresh) {
		return bookGiftOnly(f, fresh, o.CartID)
	}
	dl := newDeadline(sessionBudget)
	sessionURL, err := openSession(f, fresh, rate, o.Attempt+1, dl)
	if err != nil {
		warnCode("session", err)
		_, _ = releaseHold(o.ID, "")
		return refuse(pathCheckout, "payment", 0)
	}
	if o.SessionID != "" {
		_ = stripeExpireSessionBy(f, o.SessionID, dl)
	}
	return seeStripe(sessionURL, payStepPath(o.Token))
}

// orderPath is the order page of a token.
func orderPath(token string) string { return pathOrder + "?t=" + token }

// repriced checks that a stored order still matches the entries and the zone:
// the unit prices, the purchase rules, the rate and the way of receiving it.
// A refusal is a rule broken; !ok is any other change. The rate is the zone's
// current one for a delivery order.
func repriced(o orderView, f flow) (rate cartmath.Rate, rf cartmath.Refusal, ok bool) {
	// The tax added on top of the prices only matches the session form while
	// the tax table still adds it: another tax mode, or prices that now
	// include tax, would have Stripe tax the Tax line again.
	if o.exclusiveTax() > 0 && (f.taxMode() != taxTable || f.InclTax) {
		return rate, rf, false
	}
	var rules []ruleLine
	var held basket
	products := map[string]product{}
	for _, l := range o.Lines {
		p, seen := products[l.ProductID]
		if !seen {
			var code string
			if p, code = getProduct(l.ProductID, o.Currency); code != "" {
				return rate, cartmath.Refusal{Code: code}, false
			}
			products[l.ProductID] = p
		}
		v, code := resolveVariant(p, l.VariantKey)
		if code != "" {
			return rate, rf, false
		}
		if v.pwyw() {
			if lo, hi := pwywBounds(v); l.Unit < lo || l.Unit > hi {
				return rate, rf, false
			}
			v.Price = l.Unit
		} else if v.Price != l.Unit {
			return rate, rf, false
		}
		rules = append(rules, ruleLine{l.ProductID, l.Qty, p.Rules})
		held.Lines = append(held.Lines, basketLine{cartLine{ProductID: l.ProductID, VariantKey: l.VariantKey, Qty: l.Qty}, p, v})
	}
	if rf = ruleRefusal(rules); rf.Code != "" {
		return rate, rf, false
	}
	free, same := discountHolds(o, f, held)
	if !same {
		return rate, rf, false
	}
	if o.Method == methodDigital {
		return rate, rf, o.ShippingTotal == 0
	}
	if o.Method == methodCollection {
		pickups, err := loadPickups()
		if err != nil {
			return rate, rf, false
		}
		for _, p := range pickups {
			if p.ID == o.PickupID {
				return rate, rf, true
			}
		}
		return rate, rf, false
	}
	zs, err := loadZones()
	if err != nil {
		return rate, rf, false
	}
	z, found := zoneFor(zs, o.Country)
	if !found || z.ID != o.ZoneID {
		return rate, rf, false
	}
	rate, found = rateIn(z, o.RateKey)
	expected := cartmath.RateAmount(rate, orderBasis(&o))
	if free {
		expected = 0
	}
	if !found || rate.Name != o.RateName || expected != o.ShippingTotal {
		return rate, rf, false
	}
	return rate, rf, true
}
