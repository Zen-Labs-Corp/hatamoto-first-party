package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// cartTTL is how long a cart lives after its last change (CONTRACT.md § 15).
const cartTTL = 30 * 24 * time.Hour

// Every statement is one call. Times are RFC 3339 text cast in the statement.
const (
	sqlCartLive = `SELECT to_jsonb(EXISTS (SELECT 1 FROM carts WHERE id = $1 AND updated_at > $2::timestamptz))`

	sqlCartLines = `SELECT COALESCE(jsonb_agg(jsonb_build_object('product_id', l.product_id, 'variant_key', l.variant_key, 'qty', l.qty, 'price_seen', l.price_seen, 'pwyw', l.pwyw, 'gift_to', l.gc_email, 'gift_msg', l.gc_message, 'gift_on', to_char(l.gc_send_on, 'YYYY-MM-DD')) ORDER BY l.added_at, l.product_id, l.variant_key), '[]'::jsonb)
FROM cart_lines l JOIN carts c ON c.id = l.cart_id WHERE c.id = $1 AND c.updated_at > $2::timestamptz`

	sqlCartNote = `SELECT to_jsonb(COALESCE((SELECT note FROM carts WHERE id = $1 AND updated_at > $2::timestamptz), ''))`

	sqlCartCount = "SELECT to_jsonb(COALESCE(SUM(l.qty), 0)) FROM cart_lines l JOIN carts c ON c.id = l.cart_id WHERE c.id = $1 AND c.updated_at > $2::timestamptz AND l.product_id = $3"

	sqlTouchCart = `INSERT INTO carts (id, created_at, updated_at) VALUES ($1, $2::timestamptz, $2::timestamptz)
ON CONFLICT (id) DO UPDATE SET updated_at = $2::timestamptz`

	// $8 says whether the gift card fields ($9 recipient, $10 message, $11 send
	// date, empty for none) are written; false keeps the stored ones.
	sqlUpsertLine = `INSERT INTO cart_lines (cart_id, product_id, variant_key, qty, price_seen, added_at, pwyw, gc_email, gc_message, gc_send_on)
VALUES ($1, $2, $3, $4, $5, $6::timestamptz, $7, $9, $10, NULLIF($11::text, '')::date)
ON CONFLICT (cart_id, product_id, variant_key) DO UPDATE SET qty = $4, price_seen = $5, pwyw = $7,
  gc_email = CASE WHEN $8::boolean THEN $9 ELSE cart_lines.gc_email END,
  gc_message = CASE WHEN $8::boolean THEN $10 ELSE cart_lines.gc_message END,
  gc_send_on = CASE WHEN $8::boolean THEN NULLIF($11::text, '')::date ELSE cart_lines.gc_send_on END`

	sqlRemoveLine = `DELETE FROM cart_lines WHERE cart_id = $1 AND product_id = $2 AND variant_key = $3`

	sqlSetNote = `UPDATE carts SET note = $2 WHERE id = $1`
)

// cartLine is one stored line. PriceSeen is minor units at the last add or
// update. PWYW is the amount the buyer chose on a pay what you want variant,
// nil for a fixed price. GiftTo, GiftMsg and GiftOn are the recipient, the
// message and the send date ("YYYY-MM-DD", "" for payment time) of a gift card
// line.
type cartLine struct {
	ProductID  string `json:"product_id"`
	VariantKey string `json:"variant_key"`
	Qty        int    `json:"qty"`
	PriceSeen  int64  `json:"price_seen"`
	PWYW       *int64 `json:"pwyw"`
	GiftTo     string `json:"gift_to"`
	GiftMsg    string `json:"gift_msg"`
	GiftOn     string `json:"gift_on"`
}

// giftLineInput is the recipient data of a gift card line as the buyer sent it.
type giftLineInput struct {
	To, Msg, On string
}

var cartIDRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// newCartID returns 128 random bits as 32 lowercase hex characters.
func newCartID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// validCartID reports a value newCartID could have produced.
func validCartID(s string) bool { return cartIDRe.MatchString(s) }

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func cutoff() string { return stamp(now().Add(-cartTTL)) }

// liveCart tells whether the cookie value names a stored cart changed within
// the last 30 days. A malformed value is not live and costs no database call.
func liveCart(cookie string) (id string, live bool, err error) {
	if !validCartID(cookie) {
		return "", false, nil
	}
	if err := dbJSON(sqlCartLive, &live, cookie, cutoff()); err != nil || !live {
		return "", false, err
	}
	return cookie, true, nil
}

// writeCart picks the cart id a write goes to: the cookie's id when that cart
// is live, otherwise a new random one. A client-chosen id that is not live is
// never inserted.
func writeCart(cookie string) (string, error) {
	id, live, err := liveCart(cookie)
	if err != nil {
		return "", err
	}
	if live {
		return id, nil
	}
	return newCartID()
}

// loadLines reads the lines of a live cart in the order they were added.
func loadLines(id string) ([]cartLine, error) {
	var lines []cartLine
	err := dbJSON(sqlCartLines, &lines, id, cutoff())
	return lines, err
}

// loadNote reads the cart's note, "" for none.
func loadNote(id string) (string, error) {
	var note string
	err := dbJSON(sqlCartNote, &note, id, cutoff())
	return note, err
}

// inCartQty is how many units of a product the cart holds. A malformed cookie
// is 0 without a database call; so is any error.
func inCartQty(cookie, productID string) int {
	if !validCartID(cookie) {
		return 0
	}
	var n int
	if dbJSON(sqlCartCount, &n, cookie, cutoff(), productID) != nil {
		return 0
	}
	return n
}

// saveLine sets the quantity of a line (adding it when new) and touches the
// cart. pwyw is the buyer's amount of a pay what you want line, nil otherwise.
// gift is the recipient data of a gift card line; nil keeps the stored fields.
func saveLine(id, productID, variantKey string, qty int, priceSeen int64, pwyw *int64, gift *giftLineInput) error {
	t := stamp(now())
	if err := dbExec(sqlTouchCart, id, t); err != nil {
		return err
	}
	g := giftLineInput{}
	if gift != nil {
		g = *gift
	}
	return dbExec(sqlUpsertLine, id, productID, variantKey, qty, priceSeen, t, pwyw, gift != nil, g.To, g.Msg, g.On)
}

// deleteLine removes a line and touches the cart.
func deleteLine(id, productID, variantKey string) error {
	if err := dbExec(sqlTouchCart, id, stamp(now())); err != nil {
		return err
	}
	return dbExec(sqlRemoveLine, id, productID, variantKey)
}

// saveNote stores the cart note (up to 500 characters) and touches the cart.
func saveNote(id, note string) error {
	if err := dbExec(sqlTouchCart, id, stamp(now())); err != nil {
		return err
	}
	return dbExec(sqlSetNote, id, note)
}

// cartCookie is the cart cookie, sliding 30 days. The host adds the flags and
// the plugin prefix.
func cartCookie(id string) sdk.SetCookie {
	return sdk.SetCookie{Name: cookieCart, Value: id, MaxAge: cartMaxAge, Path: "/"}
}

// msgCookie carries one message code, with its number when it has one
// ("step6"), to the next page view.
func msgCookie(r cartmath.Refusal) sdk.SetCookie {
	v := r.Code
	if r.N > 0 {
		v += strconv.Itoa(r.N)
	}
	return sdk.SetCookie{Name: cookieMsg, Value: v, MaxAge: msgMaxAge, Path: "/"}
}

// clearMsg overwrites the message cookie: the host cannot delete one and
// rejects a negative max_age.
func clearMsg() sdk.SetCookie { return sdk.SetCookie{Name: cookieMsg, Value: "", MaxAge: 1, Path: "/"} }

// msgText is the fixed text of each message code; %d is the code's number.
var msgText = map[string]string{
	"qty":      "Choose a quantity from 1 to %d.",
	"lines":    "Your cart is full (50 lines).",
	"step":     "This item is sold in %ds.",
	"min":      "The minimum for this item is %d.",
	"max":      "Limit %d per order.",
	"owner":    "This item cannot be ordered right now. Please contact us.",
	"unknown":  "Please choose an option.",
	"option":   "Please choose an option.",
	"gone":     "This item is no longer available.",
	"soldout":  "Sold out.",
	"stock":    "Only %d left.",
	"note":     "Notes can be up to 500 characters.",
	"method":   "Please choose how to receive your order.",
	"region":   "Please choose a region we deliver to.",
	"postcode": "Local delivery is not offered for that postcode.",
	"ticks":    "Please tick the boxes to continue.",
	"payment":  "Payment is not available right now. Nothing was charged. Please try again.",
	"email":    "Please enter a valid email address.",
	"pwyw":     "Please enter an amount within the allowed range.",
	"consent":  "Please tick the box to start your download.",
	"dl":       "This download is used up or has expired. Please contact the shop.",
	"gcbal":    "Balance: %s.", // the number is minor units, formatted by messageForCur
	"gcnone":   "We could not find a card with that code.",
	"gctax":    "With automatic tax, a gift card must pay the whole order.",
	"gcdate":   "Choose a send date within the next 365 days.",
	"reorder":  "Lines not added from that order: %d.",
	"alertok":  "If that address can be notified, we have sent a message to confirm.",
	"error":    "Something went wrong. Please try again.",
}

var msgRe = regexp.MustCompile(`^([a-z]+)([0-9]{0,9})$`)

// parseMsg reads a message cookie value: a known code and an optional number
// of up to 4 digits (max_per_order goes to 9999), or up to 9 for gcbal, a gift
// card balance in minor units. Anything else is not a message.
func parseMsg(v string) (code string, n int, ok bool) {
	m := msgRe.FindStringSubmatch(v)
	if m == nil {
		return "", 0, false
	}
	if _, known := msgText[m[1]]; !known {
		return "", 0, false
	}
	if len(m[2]) > 4 && m[1] != "gcbal" {
		return "", 0, false
	}
	n, _ = strconv.Atoi(m[2])
	return m[1], n, true
}

// messageFor is the text shown for a code and number; "" for an unknown code.
func messageFor(code string, n int) string { return messageForCur(code, n, "") }

// messageForCur is messageFor with the currency that formats a gcbal balance;
// without one the balance has two decimals and no symbol.
func messageForCur(code string, n int, cur string) string {
	text := msgText[code]
	switch {
	case code == "gcbal":
		if cur == "" {
			return fmt.Sprintf(text, cartmath.Decimal(int64(n), cur))
		}
		return fmt.Sprintf(text, cartmath.Full(int64(n), cur))
	case code == "alertok" && n == 1:
		return "Thank you. We will email you once when it is back in stock."
	case strings.Contains(text, "%d"):
		return fmt.Sprintf(text, n)
	}
	return text
}
