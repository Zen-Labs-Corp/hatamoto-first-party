package main

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

// Every statement is one call. The order and its lines come back as one jsonb
// document so a read is one statement.
const (
	orderDoc = `SELECT COALESCE((SELECT to_jsonb(o) || jsonb_build_object('discount_once', COALESCE((SELECT once_per_email FROM discounts WHERE id = o.discount_id), false), 'lines', COALESCE((SELECT jsonb_agg(to_jsonb(l) ORDER BY l.pos) FROM order_lines l WHERE l.order_id = o.id), '[]'::jsonb),
  'downloads', COALESCE((SELECT jsonb_agg(jsonb_build_object('pos', d.pos, 'media_id', d.media_id, 'used', d.used, 'started', d.started_at IS NOT NULL, 'max_uses', d.max_uses, 'until', d.until) ORDER BY d.pos, d.id) FROM downloads d WHERE d.order_id = o.id), '[]'::jsonb))
FROM orders o WHERE `

	sqlOrderByToken = orderDoc + `o.token = $1), 'null'::jsonb)`
	sqlOrderByID    = orderDoc + `o.id = $1), 'null'::jsonb)`

	// sqlCartHoldToken is the token of a cart's live hold, '' when it has none.
	sqlCartHoldToken = `SELECT to_jsonb(COALESCE((SELECT token FROM orders WHERE cart_id = $1 AND status = 'pending' AND hold_state = 'held'
  AND hold_until > $2::timestamptz ORDER BY id DESC LIMIT 1), ''))`

	sqlCartCountry = `SELECT to_jsonb(COALESCE((SELECT country FROM carts WHERE id = $1 AND updated_at > $2::timestamptz), ''))`
	sqlSetCountry  = `UPDATE carts SET country = $2, updated_at = $3::timestamptz WHERE id = $1`
)

var tokenRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// validToken is the shape of an order token. Anything else never reaches the
// database.
func validToken(s string) bool { return tokenRe.MatchString(s) }

// newToken returns 128 random bits as 32 lowercase hex characters: the secret
// of the /order link.
func newToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// orderView is an order row with its lines, as the pages, mails and Stripe
// form read it. Totals and lines always come from here, never from an event.
type orderView struct {
	ID            int64       `json:"id"`
	Number        int64       `json:"number"`
	Token         string      `json:"token"`
	CartID        string      `json:"cart_id"`
	Status        string      `json:"status"`
	HoldState     string      `json:"hold_state"`
	HoldUntil     time.Time   `json:"hold_until"`
	Method        string      `json:"method"`
	ZoneID        int64       `json:"zone_id"`
	RateKey       string      `json:"rate_key"`
	RateName      string      `json:"rate_name"`
	PickupID      int64       `json:"pickup_id"`
	Pickup        orderPickup `json:"pickup"`
	Country       string      `json:"country"`
	Region        string      `json:"region"`
	AddressCheck  bool        `json:"address_check"`
	Currency      string      `json:"currency"`
	ItemsTotal    int64       `json:"items_total"`
	ShippingTotal int64       `json:"shipping_total"`
	Total         int64       `json:"total"`
	TaxIncluded   int64       `json:"tax_included"`
	DiscountID    *int64      `json:"discount_id"`
	DiscountCode  string      `json:"discount_code"`
	DiscountTotal int64       `json:"discount_total"`
	DiscountOnce  bool        `json:"discount_once"` // the discount allows one use per email
	GiftcardID    *int64      `json:"giftcard_id"`
	GiftcardTotal int64       `json:"giftcard_total"` // the card's part of the total
	CheckoutEmail string      `json:"checkout_email"`
	CouponState   string      `json:"coupon_state"`
	PaidAmount    *int64      `json:"paid_amount"`
	PaymentIntent string      `json:"payment_intent"`
	Attempt       int         `json:"session_attempt"`
	SessionID     string      `json:"stripe_session_id"`
	SessionURL    string      `json:"stripe_session_url"`
	Email         string      `json:"email"`
	Name          string      `json:"name"`
	Phone         string      `json:"phone"`
	ShipName      string      `json:"ship_name"`
	ShipLine1     string      `json:"ship_line1"`
	ShipLine2     string      `json:"ship_line2"`
	ShipCity      string      `json:"ship_city"`
	ShipState     string      `json:"ship_state"`
	ShipPostal    string      `json:"ship_postal_code"`
	ShipCountry   string      `json:"ship_country"`
	TrackingURL   string      `json:"tracking_url"`
	CreatedAt     time.Time   `json:"created_at"`
	PaidAt        *time.Time  `json:"paid_at"`
	ShippedAt     *time.Time  `json:"shipped_at"`
	ReadyAt       *time.Time  `json:"ready_at"`
	CollectedAt   *time.Time  `json:"collected_at"`
	AnonymisedAt  *time.Time  `json:"anonymised_at"`
	// DigitalConsentAt is when the buyer ticked the digital content consent.
	DigitalConsentAt *time.Time  `json:"digital_consent_at"`
	Lines            []orderLine `json:"lines"`
	Downloads        []download  `json:"downloads"`
}

// orderPickup is the collection point copied onto the order.
type orderPickup struct {
	Name         string `json:"name"`
	Address      string `json:"address"`
	Hours        string `json:"hours"`
	Instructions string `json:"instructions"`
	ReadyText    string `json:"ready_text"`
}

// discountRow is the row that makes the lines add up to the total: the code (or
// "Discount") and the amount taken off. It reports false for an order with none.
func (o *orderView) discountRow() (name, amount string, ok bool) {
	if o.DiscountTotal <= 0 {
		return "", "", false
	}
	return discountName(cartmath.Discount{Code: o.DiscountCode}), "-" + cartmath.Full(o.DiscountTotal, o.Currency), true
}

// exclusiveTax is the tax added on top of the prices: set only when the
// order's total is items + shipping + tax (table mode, prices without tax).
func (o *orderView) exclusiveTax() int64 {
	if o.TaxIncluded > 0 && o.Total == o.ItemsTotal-o.DiscountTotal+o.ShippingTotal+o.TaxIncluded {
		return o.TaxIncluded
	}
	return 0
}

// orderLine is one stored line of an order.
type orderLine struct {
	Pos          int    `json:"pos"`
	ProductID    string `json:"product_id"`
	VariantKey   string `json:"variant_key"`
	Name         string `json:"name"`
	VariantLabel string `json:"variant_label"`
	SKU          string `json:"sku"`
	Unit         int64  `json:"unit_amount"`
	Qty          int    `json:"qty"`
	TaxCode      string `json:"tax_code"`
	WeightG      int    `json:"weight_g"`
	Tracked      bool   `json:"tracked"`
	NoWithdrawal bool   `json:"no_withdrawal"`
	Backordered  bool   `json:"backordered"`
	Discount     int64  `json:"discount"` // the line's share of the order's items discount
}

// loadOrderByToken reads the order a link names. A malformed token is not
// found and costs no database call.
func loadOrderByToken(t string) (*orderView, error) {
	if !validToken(t) {
		return nil, nil
	}
	var o *orderView
	err := dbJSON(sqlOrderByToken, &o, t)
	return o, err
}

// loadOrder reads an order by id; nil when there is none.
func loadOrder(id int64) (*orderView, error) {
	var o *orderView
	err := dbJSON(sqlOrderByID, &o, id)
	return o, err
}

// cartHoldToken is the token of the live hold a cart has, "" when none.
func cartHoldToken(cartID string) (string, error) {
	var tok string
	err := dbJSON(sqlCartHoldToken, &tok, cartID, stamp(now()))
	return tok, err
}

// cartCountry is the country chosen on /checkout for a live cart, "" if none.
func cartCountry(id string) (string, error) {
	var cc string
	err := dbJSON(sqlCartCountry, &cc, id, cutoff())
	return cc, err
}

// saveCountry stores the country chosen on /checkout on the cart.
func saveCountry(cartID, cc string) error {
	return dbExec(sqlSetCountry, cartID, cc, stamp(now()))
}
