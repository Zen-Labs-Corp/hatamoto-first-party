package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

const (
	coKey  = "sk_test_abcdefghij12"
	coHook = "whsec_abcdefghij12"

	ukZone = `{"id":3,"name":"UK","countries":["GB"],"rates":[{"key":"t48","name":"Tracked 48","amount":395,"free_over":0,"days_min":2,"days_max":3}],"regions":[]}`
	usZone = `{"id":4,"name":"US","countries":["US"],"rates":[{"key":"gnd","name":"Ground","amount":1500,"free_over":0,"days_min":3,"days_max":5}],"regions":[{"kind":"subdivision","code":"US-CA","mode":"include"},{"kind":"subdivision","code":"US-TX","mode":"include"}]}`
	shop   = `{"id":9,"name":"Harrow Lane","address":"14 Harrow Lane","hours":"9-5","instructions":"Ask at the till","ready_text":"about 2 hours"}`
)

// checkoutEntries answers the product reads of the checkout tests.
func checkoutEntries(args map[string]any) (string, error) {
	if args["path"] == "/checkout" {
		return `{"url":"https://shop.example/checkout"}`, nil
	}
	attrs := map[string]string{
		"p1":   `{"price":20,"variants":[{"key":"moss","label":"Moss","price":14},{"key":"sand","label":"Sand"}],"confirm_text":"I am over 18.","tax_code":"txcd_1","sku":"TT","weight_g":120}`,
		"p2":   `{"price":"7.50"}`,
		"step": `{"price":5,"quantity_step":6}`,
		"min":  `{"price":5,"min_per_order":12}`,
		"max":  `{"price":5,"max_per_order":4,"variants":[{"key":"a","label":"A"},{"key":"b","label":"B"}]}`,
		"pick": `{"price":5,"pickup_only":true}`,
	}
	a, ok := attrs[fmt.Sprint(args["id"])]
	if !ok {
		return "", &sdk.HostError{Code: sdk.ErrNotFound}
	}
	return fmt.Sprintf(`{"id":%q,"schema_slug":"product","name":"Item %v","status":"published","path":"/products/x","attributes":%s}`, args["id"], args["id"], a), nil
}

type coHostT struct {
	*fakeHost
	lines, zones, pickups string
	taxRows               string // the tax_rates rows
	country               string
	reserve               string
	sessions              string // sessions the cart's earlier order had
	order                 string // the order row after the hold
	stripeStatus          int
	stripeURL             string
}

func cl(pid, key string, qty int) string {
	return fmt.Sprintf(`{"product_id":%q,"variant_key":%q,"qty":%d,"price_seen":100}`, pid, key, qty)
}

// stripePage is the payment page the fake Stripe answers with.
const stripePage = "https://checkout.stripe.com/c/pay/cs_test_new"

func newCoHost(t *testing.T, lines ...string) *coHostT {
	h := &coHostT{fakeHost: newFakeHost(t), lines: "[" + strings.Join(lines, ",") + "]", zones: "[" + ukZone + "," + usZone + "]",
		pickups: "[" + shop + "]", taxRows: "[]", country: "GB", reserve: `{"id":7,"lines":1}`, sessions: `[]`, stripeStatus: 200,
		stripeURL: "https://checkout.stripe.com/c/pay/cs_test_new"}
	h.settings = `{"currency":"GBP","stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
	h.entities = checkoutEntries
	h.order = coOrder("pending", "held", "2027-01-01T12:31:00Z", 0)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlCartLive:
			return "true", nil
		case sqlCartLines:
			return h.lines, nil
		case sqlZones:
			return h.zones, nil
		case sqlPickups:
			return h.pickups, nil
		case sqlTaxRates:
			return h.taxRows, nil
		case sqlCartCountry:
			return fmt.Sprintf("%q", h.country), nil
		case releaseCartStmt:
			return `{"count":1,"sessions":` + h.sessions + `}`, nil
		case reserveSQL:
			return h.reserve, nil
		case sqlOrderByID, sqlOrderByToken:
			return h.order, nil
		case sqlStock:
			return `{"moss":0,"sand":9}`, nil
		case releaseStmt:
			return `{"released":true}`, nil
		case reHoldSQL:
			return `{"held":true,"moved":1}`, nil
		}
		return "null", nil
	}
	h.fetch = func(a map[string]any) (string, error) {
		if strings.HasSuffix(fmt.Sprint(a["url"]), "/expire") {
			return `{"status":200,"body":"{}"}`, nil
		}
		if h.stripeStatus != 200 {
			return fmt.Sprintf(`{"status":%d,"body":"{}"}`, h.stripeStatus), nil
		}
		if strings.HasSuffix(fmt.Sprint(a["url"]), "/v1/coupons") {
			// The coupon answers with the id it was asked for.
			q, _ := url.ParseQuery(fmt.Sprint(a["body"]))
			return `{"status":200,"body":"{\"id\":\"` + q.Get("id") + `\"}"}`, nil
		}
		return `{"status":200,"body":"{\"id\":\"cs_test_new\",\"url\":\"` + h.stripeURL + `\"}"}`, nil
	}
	return h
}

// coOrder is the order row read back after the hold.
func coOrder(status, hold, until string, attempt int) string {
	o := map[string]any{
		"id": 7, "token": testToken, "status": status, "hold_state": hold, "hold_until": until, "method": "delivery", "zone_id": 3,
		"rate_key": "t48", "rate_name": "Tracked 48", "country": "GB", "currency": "GBP", "items_total": 1400, "shipping_total": 395,
		"total": 1795, "session_attempt": attempt, "stripe_session_id": "cs_old",
		"lines": []any{map[string]any{"pos": 1, "product_id": "p1", "variant_key": "moss", "name": "Item p1", "variant_label": "Moss", "unit_amount": 1400, "qty": 1, "tracked": true}},
	}
	b, _ := json.Marshal(o)
	return string(b)
}

func (h *coHostT) sqls(sub string) int {
	n := 0
	for _, c := range h.calls {
		if strings.Contains(c.sql, sub) {
			n++
		}
	}
	return n
}

func (h *coHostT) execs() []call {
	var out []call
	for _, c := range h.calls {
		if c.fn == sdk.FnDBExec {
			out = append(out, c)
		}
	}
	return out
}

func (h *coHostT) called(sql string) bool {
	for _, c := range h.calls {
		if c.sql == sql {
			return true
		}
	}
	return false
}

func (h *coHostT) expired(session string) bool {
	for _, f := range h.fetches {
		if f["url"] == "https://api.stripe.com/v1/checkout/sessions/"+session+"/expire" {
			return true
		}
	}
	return false
}

func payForm(extra ...string) string {
	return form(append([]string{"do", "pay", "email", "buyer@example.com", "method", "rate:3:t48", "terms", "1"}, extra...)...)
}

func postCheckout(t *testing.T, body string) sdk.HTTPResponse {
	t.Helper()
	return send(t, post{pattern: "/checkout", body: body})
}

// A6: a cart that breaks a purchase rule is sent back to /cart with the message
// and nothing is held.
func TestCheckoutTamperedCarts(t *testing.T) {
	for _, c := range []struct {
		name, msg string
		lines     []string
	}{
		{"step", "step6", []string{cl("step", "", 5)}},
		{"min", "min12", []string{cl("min", "", 6)}},
		{"max across variants", "max4", []string{cl("max", "a", 3), cl("max", "b", 3)}},
		{"gone", "gone", []string{cl("nope", "", 1)}},
	} {
		h := newCoHost(t, c.lines...)
		res := postCheckout(t, payForm())
		wantSee(t, res, "/cart", c.msg)
		for _, sub := range []string{"stock", "INTO orders", "UPDATE orders"} {
			if n := h.sqls(sub); n != 0 {
				t.Errorf("%s: %d statements touch %q", c.name, n, sub)
			}
		}
		if len(h.fetches) != 0 {
			t.Errorf("%s: Stripe was called", c.name)
		}
	}
}

func TestCheckoutRefusalsBeforeAnyHold(t *testing.T) {
	cases := []struct {
		name, body, want string
		lines            []string
		country          string
	}{
		{"no method", form("do", "pay", "email", "buyer@example.com", "terms", "1"), "method", nil, "GB"},
		{"forged method", form("do", "pay", "email", "buyer@example.com", "terms", "1", "method", "rate:3:free"), "method", nil, "GB"},
		{"rate of another zone", form("do", "pay", "email", "buyer@example.com", "terms", "1", "method", "rate:4:gnd"), "method", nil, "GB"},
		{"unknown pickup", form("do", "pay", "email", "buyer@example.com", "terms", "1", "method", "pickup:99"), "method", nil, "GB"},
		{"pickup-only product by delivery", payForm(), "method", []string{cl("pick", "", 1)}, "GB"},
		{"no terms", form("do", "pay", "email", "buyer@example.com", "method", "rate:3:t48"), "ticks", nil, "GB"},
		{"statement not ticked", payForm(), "ticks", []string{cl("p1", "moss", 1)}, "GB"},
		{"missing region", form("do", "pay", "email", "buyer@example.com", "terms", "1", "method", "rate:4:gnd"), "region", nil, "US"},
		{"forged region", form("do", "pay", "email", "buyer@example.com", "terms", "1", "method", "rate:4:gnd", "region", "NY"), "region", nil, "US"},
	}
	for _, c := range cases {
		lines := c.lines
		if lines == nil {
			lines = []string{cl("p2", "", 2)}
		}
		h := newCoHost(t, lines...)
		h.country = c.country
		wantSee(t, postCheckout(t, c.body), "/checkout", c.want)
		if h.called(reserveSQL) || len(h.fetches) != 0 {
			t.Errorf("%s: a hold or a Stripe call was made", c.name)
		}
	}
}

func TestCheckoutNeedsStripeKeys(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 1))
	h.settings = `{"currency":"GBP"}`
	wantSee(t, postCheckout(t, payForm()), "/checkout", "payment")
	if h.called(reserveSQL) {
		t.Error("held stock without Stripe keys")
	}
}

func TestCheckoutHappyDelivery(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
	res := postCheckout(t, payForm("confirm_0", "1", "price", "1", "total", "1"))
	wantSee(t, res, stripePage, "")
	if res.Headers["Cache-Control"] != "no-store" {
		t.Errorf("headers = %v", res.Headers)
	}
	if c, ok := cookieNamed(res, cookieCart); !ok || c.Value == "" {
		t.Error("the cart cookie is not kept")
	}
	token := reserveArgs(h)[0].(string)
	if !validToken(token) {
		t.Fatalf("location = %s", res.Headers["Location"])
	}
	if h.sqls("INTO orders") != 1 {
		t.Fatalf("%d reserve statements", h.sqls("INTO orders"))
	}
	var args []any
	for _, c := range h.calls {
		if c.sql == reserveSQL {
			args = c.args
		}
	}
	// $1 token, $3 method, $5 rate, $13 shipping, $14 total, $20 lines.
	if args[0] != token || args[2] != "delivery" || args[4] != "t48" || args[12] != int64(395) || args[13] != int64(3295) {
		t.Errorf("reserve args = %v", args)
	}
	var lines []holdLine
	_ = json.Unmarshal([]byte(args[19].(string)), &lines)
	if len(lines) != 2 || lines[0].Unit != 1400 || lines[0].TaxCode != "txcd_1" || lines[0].SKU != "TT" || lines[0].WeightG != 120 || lines[1].Unit != 750 || lines[1].Qty != 2 {
		t.Errorf("lines = %+v", lines)
	}
	if len(h.fetches) != 1 || h.fetches[0]["url"] != "https://api.stripe.com/v1/checkout/sessions" {
		t.Fatalf("fetches = %v", h.fetches)
	}
	body, _ := url.ParseQuery(h.fetches[0]["body"].(string))
	if body.Get("success_url") != "https://shop.example/order?t="+testToken+"&new=1" || body.Get("client_reference_id") != testToken || body.Get("metadata[order_ref]") != testToken {
		t.Errorf("session form = %v", body)
	}
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
	}
	if !h.called(sqlStoreSession) {
		t.Error("session not stored")
	}
}

func TestCheckoutHappyPickupAndRegion(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 1))
	res := postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1", "method", "pickup:9"))
	if res.Status != 303 || res.Headers["Location"] != stripePage {
		t.Fatalf("pickup = %d %v", res.Status, res.Headers)
	}
	for _, c := range h.calls {
		if c.sql == reserveSQL {
			if c.args[2] != "collection" || c.args[12] != int64(0) || *(c.args[6].(*int64)) != 9 || !strings.Contains(c.args[7].(string), "14 Harrow Lane") {
				t.Errorf("pickup args = %v", c.args)
			}
		}
	}
	h = newCoHost(t, cl("p2", "", 1))
	h.country = "US"
	res = postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1", "method", "rate:4:gnd", "region", "CA"))
	if res.Status != 303 || res.Headers["Location"] != stripePage {
		t.Fatalf("region = %d %v", res.Status, res.Headers)
	}
	for _, c := range h.calls {
		if c.sql == reserveSQL && c.args[9] != "CA" {
			t.Errorf("region arg = %v", c.args[9])
		}
	}
}

// A double submit: the other request's hold is this cart's, so a short or
// refused reserve goes on to its pay step instead of "Sold out" over the
// buyer's own hold.
func TestCheckoutDoubleSubmitGoesToTheOtherHold(t *testing.T) {
	for name, reserve := range map[string]func() (string, error){
		"short": func() (string, error) { return `{"id":null,"lines":0}`, nil },
		"index": func() (string, error) {
			return "", hostErrText(`database: duplicate key value violates unique constraint "orders_one_hold"`)
		},
	} {
		h := newCoHost(t, cl("p1", "moss", 1))
		inner := h.answer
		h.answer = func(c call) (string, error) {
			switch c.sql {
			case reserveSQL:
				return reserve()
			case sqlCartHoldToken:
				return `"` + testToken + `"`, nil
			}
			return inner(c)
		}
		res := postCheckout(t, payForm("confirm_0", "1"))
		if res.Status != 303 || res.Headers["Location"] != "/checkout?step=pay&t="+testToken {
			t.Errorf("%s: %d %v", name, res.Status, res.Headers)
		}
		if len(h.fetches) != 0 {
			t.Errorf("%s: Stripe was called for the refused submit", name)
		}
	}
}

func TestCheckoutShortStock(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 1))
	h.reserve = `{"id":null,"lines":0}`
	wantSee(t, postCheckout(t, payForm("confirm_0", "1")), "/cart", "soldout")
	if len(h.fetches) != 0 {
		t.Error("Stripe was called without a hold")
	}
}

func TestCheckoutStripeFailureReleasesTheHold(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 1))
	h.stripeStatus = 500
	wantSee(t, postCheckout(t, payForm()), "/checkout", "payment")
	if !h.called(releaseStmt) {
		t.Error("the hold was not released")
	}
	for _, l := range h.logs {
		if strings.Contains(l, coKey) {
			t.Error("a log line holds the key")
		}
	}
}

func TestCheckoutBadSessionURL(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 1))
	h.stripeURL = "https://evil.example/pay"
	wantSee(t, postCheckout(t, payForm()), "/checkout", "payment")
	if !h.expired("cs_test_new") || !h.called(releaseStmt) || h.called(sqlStoreSession) {
		t.Errorf("expired=%v released=%v stored=%v", h.expired("cs_test_new"), h.called(releaseStmt), h.called(sqlStoreSession))
	}
}

func TestCheckoutNoSiteAddress(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 1))
	inner := h.entities
	h.entities = func(a map[string]any) (string, error) {
		if a["path"] == "/checkout" {
			return `{"url":""}`, nil
		}
		return inner(a)
	}
	wantSee(t, postCheckout(t, payForm()), "/checkout", "payment")
	if !h.called(releaseStmt) || len(h.fetches) != 0 {
		t.Error("expected a release and no Stripe call")
	}
}

// D7: a second post releases the earlier pending order and closes its session.
func TestCheckoutReleasesEarlierOrder(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 1))
	h.sessions = `["cs_earlier"]`
	res := postCheckout(t, payForm())
	if res.Status != 303 || !h.called(releaseCartStmt) || !h.expired("cs_earlier") {
		t.Errorf("status %d released=%v expired=%v", res.Status, h.called(releaseCartStmt), h.expired("cs_earlier"))
	}
	var released, reserved int
	for i, c := range h.calls {
		if c.sql == releaseCartStmt {
			released = i
		}
		if c.sql == reserveSQL {
			reserved = i
		}
	}
	if released > reserved {
		t.Error("the earlier order was released after the new hold")
	}
}

// Only a ticked box stores the reminder consent ($29 of the hold statement).
func TestCheckoutRemindConsent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		remind []string
		want   bool
	}{{"unticked", nil, false}, {"ticked", []string{"remind", "1"}, true}, {"other value", []string{"remind", "on"}, false}} {
		h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
		postCheckout(t, payForm(append([]string{"confirm_0", "1", "price", "1", "total", "1"}, tc.remind...)...))
		a := reserveArgs(h)
		if a == nil || len(a) != 32 {
			t.Fatalf("%s: reserve args = %#v", tc.name, a)
		}
		if got := a[28] != ""; got != tc.want {
			t.Errorf("%s: consent stored = %v, want %v (%v)", tc.name, got, tc.want, a[28])
		}
	}
}

// The review and newsletter ticks are stored only when their setting is on and
// the box is ticked ($30 and $31 of the hold statement).
func TestCheckoutReviewAndNewsConsent(t *testing.T) {
	const on = `{"review_requests":"opt_in","newsletter_tick":true}`
	for _, tc := range []struct {
		name, settings string
		fields         []string
		review, news   bool
	}{
		{"on, unticked", on, nil, false, false},
		{"on, both ticked", on, []string{"review", "1", "news", "1"}, true, true},
		{"on, other value", on, []string{"review", "yes", "news", "on"}, false, false},
		{"off, both posted", `{"x":0}`, []string{"review", "1", "news", "1"}, false, false},
		{"only review on", `{"review_requests":"opt_in"}`, []string{"review", "1", "news", "1"}, true, false},
	} {
		h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
		h.settings = `{"currency":"GBP","stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `",` + tc.settings[1:]
		postCheckout(t, payForm(append([]string{"confirm_0", "1", "price", "1", "total", "1"}, tc.fields...)...))
		a := reserveArgs(h)
		if len(a) != 32 {
			t.Fatalf("%s: reserve args = %#v", tc.name, a)
		}
		if got := a[29] != ""; got != tc.review {
			t.Errorf("%s: review consent = %v, want %v", tc.name, got, tc.review)
		}
		if got := a[30] != ""; got != tc.news {
			t.Errorf("%s: news consent = %v, want %v", tc.name, got, tc.news)
		}
	}
}

// The hold statement stores both consents on the order (real Postgres).
func TestPGReserveStoresReviewAndNewsConsent(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO variants (product_id, key, option1) VALUES ('pp', 'v', 'v')`)
	seedStock(t, e, "pp", "v", 10)
	o := orderFor(t, line("pp", "v", 1))
	o.ReviewConsent = true
	id, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM orders WHERE id = $1 AND review_consent_at IS NOT NULL AND news_consent_at IS NULL`, id); n != 1 {
		t.Errorf("consents not stored as ticked: %d", n)
	}
}

func TestCheckoutCountry(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 1))
	res := postCheckout(t, form("do", "country", "country", "US"))
	wantSee(t, res, "/checkout", "")
	var saved bool
	for _, c := range h.execs() {
		saved = saved || c.sql == sqlSetCountry && c.args[1] == "US"
	}
	if !saved {
		t.Error("country not stored")
	}
	for _, cc := range []string{"FR", "us", "", "<b>"} {
		h = newCoHost(t, cl("p2", "", 1))
		wantSee(t, postCheckout(t, form("do", "country", "country", cc)), "/checkout", "region")
		if len(h.execs()) != 0 {
			t.Errorf("%q: stored", cc)
		}
	}
	h = newCoHost(t)
	wantSee(t, postCheckout(t, form("do", "other")), "/checkout", "")
}

func TestCheckoutEmptyCart(t *testing.T) {
	h := newCoHost(t)
	wantSee(t, postCheckout(t, payForm()), "/cart", "")
	if h.called(reserveSQL) {
		t.Error("reserved an empty cart")
	}
}

func payPost(t *testing.T, token string) sdk.HTTPResponse {
	return send(t, post{pattern: "/pay", body: form("t", token)})
}

// An old order restarted while its cart holds stock for a newer one goes on
// to the newer order's pay step, not to an error.
func TestPayRestartCollidingWithTheCartsLiveHold(t *testing.T) {
	h := newCoHost(t)
	h.order = coOrder("expired", "released", "2026-12-31T12:00:00Z", 1)
	h.lines = "[]"
	h.entities = func(a map[string]any) (string, error) {
		if a["id"] == "p1" {
			return `{"id":"p1","schema_slug":"product","name":"Item p1","status":"published","path":"/x","attributes":{"price":20,"variants":[{"key":"moss","label":"Moss","price":14}]}}`, nil
		}
		return checkoutEntries(a)
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case reHoldSQL:
			return "", hostErrText(`duplicate key value violates unique constraint "orders_one_hold"`)
		case sqlCartHoldToken:
			return `"` + strings.Repeat("b", 32) + `"`, nil
		}
		return inner(c)
	}
	wantSee(t, payPost(t, testToken), "/checkout?step=pay&t="+strings.Repeat("b", 32), "")
	if len(h.fetches) != 0 {
		t.Errorf("a session was opened: %v", h.fetches)
	}
}

// The cart's other hold has lapsed but is not released yet: it is released
// and the restart goes through once.
func TestPayRestartReleasesTheCartsLapsedHold(t *testing.T) {
	h := newCoHost(t)
	h.order = coOrder("expired", "released", "2026-12-31T12:00:00Z", 1)
	h.lines = "[]"
	h.entities = func(a map[string]any) (string, error) {
		if a["id"] == "p1" {
			return `{"id":"p1","schema_slug":"product","name":"Item p1","status":"published","path":"/x","attributes":{"price":20,"variants":[{"key":"moss","label":"Moss","price":14}]}}`, nil
		}
		return checkoutEntries(a)
	}
	inner := h.answer
	holds := 0
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case reHoldSQL:
			holds++
			if holds == 1 {
				return "", hostErrText(`duplicate key value violates unique constraint "orders_one_hold"`)
			}
		case releaseCartStmt:
			return `{"sessions":[]}`, nil
		case sqlCartHoldToken:
			return "null", nil
		}
		return inner(c)
	}
	wantSee(t, payPost(t, testToken), stripePage, "")
	if holds != 2 || !h.called(releaseCartStmt) {
		t.Errorf("holds %d, cart released %v", holds, h.called(releaseCartStmt))
	}
}

func TestPayRestartsALapsedOrder(t *testing.T) {
	h := newCoHost(t)
	h.order = coOrder("expired", "released", "2026-12-31T12:00:00Z", 1)
	h.lines = "[]"
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlOrderByToken || c.sql == sqlOrderByID {
			return h.order, nil
		}
		return inner(c)
	}
	h.entities = func(a map[string]any) (string, error) {
		if a["id"] == "p1" {
			return `{"id":"p1","schema_slug":"product","name":"Item p1","status":"published","path":"/x","attributes":{"price":20,"variants":[{"key":"moss","label":"Moss","price":14}]}}`, nil
		}
		return checkoutEntries(a)
	}
	res := payPost(t, testToken)
	wantSee(t, res, stripePage, "")
	if !h.called(reHoldSQL) {
		t.Error("no re-hold")
	}
	var create map[string]any
	for _, f := range h.fetches {
		if f["url"] == "https://api.stripe.com/v1/checkout/sessions" {
			create = f
		}
	}
	if create == nil || create["headers"].(map[string]string)["Idempotency-Key"] != "cart-"+testToken+"-2" {
		t.Fatalf("create = %v", create)
	}
	if !h.expired("cs_old") {
		t.Error("the old session was not closed")
	}
	// The old session is closed after the new one is stored.
	stored, closed := -1, -1
	for i, c := range h.calls {
		if c.sql == sqlStoreSession {
			stored = i
		}
	}
	for i, f := range h.fetches {
		if strings.HasSuffix(fmt.Sprint(f["url"]), "/cs_old/expire") {
			closed = i
		}
	}
	if stored < 0 || closed < 1 {
		t.Errorf("stored %d closed %d", stored, closed)
	}
}

func TestPayRefusals(t *testing.T) {
	lapsed := func(h *coHostT) { h.order = coOrder("expired", "released", "2026-12-31T12:00:00Z", 1) }
	// Price changed since the order.
	h := newCoHost(t)
	lapsed(h)
	h.order = strings.Replace(h.order, `"unit_amount":1400`, `"unit_amount":1500`, 1)
	wantSee(t, payPost(t, testToken), "/checkout", "")
	if h.called(reHoldSQL) {
		t.Error("re-held after a price change")
	}
	// Garbled and unknown tokens.
	h = newCoHost(t)
	wantSee(t, payPost(t, "zz"), "/cart", "")
	if len(h.calls) != 0 {
		t.Error("a garbled token reached the database")
	}
	h = newCoHost(t)
	h.order = "null"
	wantSee(t, payPost(t, testToken), "/cart", "")
	// A paid order goes to its page; a live hold goes back to the pay step.
	h = newCoHost(t)
	h.order = coOrder("paid", "sold", "2026-12-31T12:00:00Z", 1)
	wantSee(t, payPost(t, testToken), "/order?t="+testToken, "")
	h = newCoHost(t)
	wantSee(t, payPost(t, testToken), "/checkout?step=pay&t="+testToken, "")
	if h.called(reHoldSQL) || len(h.fetches) != 0 {
		t.Error("a live hold was restarted")
	}
}

func TestPayShortStock(t *testing.T) {
	h := newCoHost(t)
	h.order = coOrder("expired", "released", "2026-12-31T12:00:00Z", 1)
	h.entities = func(a map[string]any) (string, error) {
		if a["id"] == "p1" {
			return `{"id":"p1","schema_slug":"product","name":"Item p1","status":"published","path":"/x","attributes":{"price":20,"variants":[{"key":"moss","label":"Moss","price":14}]}}`, nil
		}
		return checkoutEntries(a)
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == reHoldSQL {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: `new row for relation "stock" violates check constraint "stock_check"`}
		}
		return inner(c)
	}
	wantSee(t, payPost(t, testToken), "/cart", "soldout")
	if len(h.fetches) != 0 {
		t.Error("Stripe called without a hold")
	}
}

// localZone is the UK zone with a local rate (two postcode prefixes, a minimum
// order of 10.00) and a weight rate beside the flat one.
const localZone = `{"id":3,"name":"UK","countries":["GB"],"rates":[
{"key":"t48","name":"Tracked 48","amount":395,"free_over":0,"days_min":2,"days_max":3},
{"key":"loc","name":"Local","amount":300,"postcodes":["LS1","LS2"],"min_order":1000},
{"key":"wt","name":"By weight","amount":0,"kind":"weight","bands":[{"from":0,"to":200,"price":250},{"from":200,"to":0,"price":600}]}],"regions":[]}`

func reserveArgs(h *coHostT) []any {
	for _, c := range h.calls {
		if c.sql == reserveSQL {
			return c.args
		}
	}
	return nil
}

func TestCheckoutLocalRatePostcode(t *testing.T) {
	for _, c := range []struct {
		name, postcode, want string
		line                 string
	}{
		{"wrong postcode", "M1 1AA", "postcode", cl("p2", "", 2)},
		{"no postcode", "", "postcode", cl("p2", "", 2)},
		{"below the minimum", "LS1 4AB", "method", cl("p2", "", 1)},
		{"matching postcode", " ls2 9zz ", "", cl("p2", "", 2)},
	} {
		h := newCoHost(t, c.line)
		h.zones = "[" + localZone + "]"
		res := postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1", "method", "rate:3:loc", "postcode", c.postcode))
		if c.want != "" {
			wantSee(t, res, "/checkout", c.want)
			if h.called(reserveSQL) {
				t.Errorf("%s: held stock", c.name)
			}
			continue
		}
		if res.Status != 303 || res.Headers["Location"] != stripePage {
			t.Fatalf("%s: %d %v", c.name, res.Status, res.Headers)
		}
		if a := reserveArgs(h); a == nil || a[12] != int64(300) {
			t.Errorf("%s: reserve args = %v", c.name, a)
		}
	}
}

func TestCheckoutWeightRatePricedFromLines(t *testing.T) {
	// p1 weighs 120 g: two of them are 240 g, the second band
	h := newCoHost(t, cl("p1", "moss", 2))
	h.zones = "[" + localZone + "]"
	postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1", "confirm_0", "1", "method", "rate:3:wt"))
	if a := reserveArgs(h); a == nil || a[12] != int64(600) || a[13] != int64(2800+600) {
		t.Errorf("two lines: reserve args = %v", a)
	}
	h = newCoHost(t, cl("p1", "moss", 1))
	h.zones = "[" + localZone + "]"
	postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1", "confirm_0", "1", "method", "rate:3:wt"))
	if a := reserveArgs(h); a == nil || a[12] != int64(250) {
		t.Errorf("one line: reserve args = %v", a)
	}
}

func TestCheckoutTableTaxStoredAndAdded(t *testing.T) {
	const rows = `[{"country":"GB","region":"","class":"standard","rate_bp":2000,"shipping_taxed":true}]`
	for _, c := range []struct {
		name, settings string
		wantTax, total int64
	}{
		{"inclusive", `"prices_include_tax":true`, 549, 3295},
		{"exclusive", `"prices_include_tax":false`, 659, 3295 + 659},
	} {
		h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
		h.taxRows = rows
		h.settings = `{"currency":"GBP","tax_mode":"table",` + c.settings + `,"stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
		postCheckout(t, payForm("confirm_0", "1"))
		a := reserveArgs(h)
		if a == nil || a[12] != int64(395) || a[13] != c.total || a[14] != c.wantTax {
			t.Errorf("%s: reserve args = %v, want total %d tax %d", c.name, a, c.total, c.wantTax)
		}
	}
}

// A variant row with the reduced class is taxed at the reduced rate; the
// other lines stay standard.
func TestCheckoutTableTaxReducedVariant(t *testing.T) {
	h := newCoHost(t, cl("p1", "sand", 1), cl("p2", "", 2))
	h.taxRows = `[{"country":"GB","region":"","class":"standard","rate_bp":2000,"shipping_taxed":true},` +
		`{"country":"GB","region":"","class":"reduced","rate_bp":500,"shipping_taxed":true}]`
	h.settings = `{"currency":"GBP","tax_mode":"table","prices_include_tax":false,"stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
	h.variants = func(c call) (string, error) {
		rows := `{"options":[{"name":"Colour","values":["Moss","Sand"]}],"variants":[
 {"key":"moss","option1":"Moss","price":2000,"position":1},
 {"key":"sand","option1":"Sand","price":1400,"tax_class":"reduced","position":2}]}`
		if c.args[0] != "p1" {
			return "null", nil
		}
		return rows, nil
	}
	postCheckout(t, payForm("confirm_0", "1"))
	// 1400 at 5 percent is 70, items 1500 and delivery 395 at 20 percent is 379
	a := reserveArgs(h)
	if a == nil || a[13] != int64(3295+449) || a[14] != int64(449) {
		t.Errorf("reserve args = %v, want total %d tax 449", a, 3295+449)
	}
}

// A product without options keeps its tax class on the row without a key.
func TestCheckoutTableTaxReducedNoOptions(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 1))
	h.taxRows = `[{"country":"GB","region":"","class":"standard","rate_bp":2000,"shipping_taxed":true},` +
		`{"country":"GB","region":"","class":"reduced","rate_bp":500,"shipping_taxed":true}]`
	h.settings = `{"currency":"GBP","tax_mode":"table","prices_include_tax":false,"stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
	h.variants = func(c call) (string, error) {
		return `{"options":[],"variants":[{"key":"","price":1000,"tax_class":"reduced","position":0}]}`, nil
	}
	postCheckout(t, payForm())
	a := reserveArgs(h)
	// 1000 at 5 percent is 50, delivery 395 at 20 percent is 79
	if a == nil || a[13] != int64(1000+395+129) || a[14] != int64(129) {
		t.Errorf("reserve args = %v, want total 1524 tax 129", a)
	}
}

func TestCheckoutTableTaxReadFailureRefuses(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 1))
	h.settings = `{"currency":"GBP","tax_mode":"table","stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlTaxRates {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
		}
		return inner(c)
	}
	wantSee(t, postCheckout(t, payForm()), "/checkout", "error")
	if h.called(reserveSQL) {
		t.Error("held stock with an unknown tax")
	}
}

func TestCheckoutPickupTaxUsesShopCountry(t *testing.T) {
	h := newCoHost(t, cl("p2", "", 2))
	h.taxRows = `[{"country":"GB","region":"","class":"standard","rate_bp":2000,"shipping_taxed":true},{"country":"ES","region":"","class":"standard","rate_bp":1000,"shipping_taxed":true}]`
	h.settings = `{"currency":"GBP","tax_mode":"table","shop_country":"ES","prices_include_tax":false,"stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
	postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1", "method", "pickup:9"))
	// 15.00 at the shop country's 10 percent
	if a := reserveArgs(h); a == nil || a[13] != int64(1650) || a[14] != int64(150) {
		t.Errorf("reserve args = %v", a)
	}
}

// An order with tax added on top is restarted only while the tax table still
// adds it; any other tax setting makes the buyer check out again.
func TestPayRestartRefusedWhenTaxSettingsChanged(t *testing.T) {
	const table = `"tax_mode":"table","prices_include_tax":false,`
	for _, c := range []struct {
		name, settings string
		restart        bool
	}{
		{"unchanged", table, true},
		{"stripe tax now", `"tax_mode":"stripe",`, false},
		{"flat now", `"tax_mode":"flat",`, false},
		{"prices include tax now", `"tax_mode":"table","prices_include_tax":true,`, false},
	} {
		h := newCoHost(t)
		h.settings = `{"currency":"GBP",` + c.settings + `"stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
		h.order = strings.Replace(coOrder("expired", "released", "2026-12-31T12:00:00Z", 1), `"total":1795,`, `"total":2154,"tax_included":359,`, 1)
		h.lines = "[]"
		inner := h.answer
		h.answer = func(c call) (string, error) {
			if c.sql == sqlOrderByToken || c.sql == sqlOrderByID {
				return h.order, nil
			}
			return inner(c)
		}
		h.entities = func(a map[string]any) (string, error) {
			if a["id"] == "p1" {
				return `{"id":"p1","schema_slug":"product","name":"Item p1","status":"published","path":"/x","attributes":{"price":20,"variants":[{"key":"moss","label":"Moss","price":14}]}}`, nil
			}
			return checkoutEntries(a)
		}
		res := payPost(t, testToken)
		if c.restart {
			wantSee(t, res, stripePage, "")
		} else {
			wantSee(t, res, "/checkout", "")
		}
		if h.called(reHoldSQL) != c.restart {
			t.Errorf("%s: re-held = %v, want %v", c.name, h.called(reHoldSQL), c.restart)
		}
	}
}

const (
	saveCode  = `{"id":3,"code":"SAVE10","title":"","type":"percent","scope":"order","value":1000,"scope_ids":[],"min_spend":0,"min_qty":0,"starts_at":null,"ends_at":null,"max_uses":0,"uses":0,"once_per_email":false,"active":true}`
	shipCode  = `{"id":5,"code":"FREESHIP","title":"","type":"free_shipping","scope":"order","value":0,"scope_ids":[],"min_spend":0,"min_qty":0,"starts_at":null,"ends_at":null,"max_uses":0,"uses":0,"once_per_email":false,"active":true}`
	autoSpend = `{"id":6,"code":null,"title":"Spring offer","type":"percent","scope":"order","value":1000,"scope_ids":[],"min_spend":0,"min_qty":0,"starts_at":null,"ends_at":null,"max_uses":0,"uses":0,"once_per_email":false,"active":true}`
)

// withDiscounts makes the cart store code and the live discount rows answer.
func withDiscounts(h *coHostT, code, rows string) {
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlCartCode:
			return fmt.Sprintf("%q", code), nil
		case sqlLiveDiscounts:
			return "[" + rows + "]", nil
		}
		return inner(c)
	}
}

func TestCheckoutNeedsAValidEmail(t *testing.T) {
	for _, email := range []string{"", "   ", "nobody", "x y@example.com"} {
		h := newCoHost(t, cl("p2", "", 1))
		body := form("do", "pay", "email", email, "method", "rate:3:t48", "terms", "1")
		wantSee(t, postCheckout(t, body), "/checkout", "email")
		if h.called(reserveSQL) || len(h.fetches) != 0 {
			t.Errorf("%q: something was reserved or sent", email)
		}
	}
}

func TestCheckoutStoresTheEmailAndPricesTheCode(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
	withDiscounts(h, "save10", saveCode)
	res := postCheckout(t, payForm("confirm_0", "1"))
	if res.Headers["Location"] != stripePage {
		t.Fatalf("location = %s", res.Headers["Location"])
	}
	args := reserveArgs(h)
	// $12 items, $13 shipping, $14 total, $21 discount id, $22 code, $23 total, $24 email, $25 hash.
	if args[11] != int64(2900) || args[12] != int64(395) || args[13] != int64(2900-290+395) {
		t.Errorf("amounts = %v %v %v", args[11], args[12], args[13])
	}
	if id, ok := args[20].(*int64); !ok || id == nil || *id != 3 || args[21] != "SAVE10" || args[22] != int64(290) || args[23] != "buyer@example.com" || args[24] != "" {
		t.Errorf("discount args = %v", args[20:])
	}
	var lines []holdLine
	_ = json.Unmarshal([]byte(args[19].(string)), &lines)
	var sum int64
	for _, l := range lines {
		sum += l.Discount
	}
	if len(lines) != 2 || sum != 290 || lines[0].Discount != 140 {
		t.Errorf("line discounts = %+v", lines)
	}
}

func TestCheckoutFreeShippingCode(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
	withDiscounts(h, "freeship", shipCode)
	postCheckout(t, payForm("confirm_0", "1"))
	args := reserveArgs(h)
	if args[12] != int64(0) || args[13] != int64(2900) || args[22] != int64(0) {
		t.Errorf("shipping %v total %v discount %v, want 0 2900 0", args[12], args[13], args[22])
	}
	if id, ok := args[20].(*int64); !ok || id == nil || *id != 5 {
		t.Errorf("the use of the code is not recorded: %v", args[20])
	}
}

// A pickup order is not touched by free shipping, an automatic offer applies
// without a stored code.
func TestCheckoutAutomaticOffer(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
	withDiscounts(h, "", autoSpend)
	postCheckout(t, payForm("confirm_0", "1"))
	args := reserveArgs(h)
	if args[21] != "" || args[22] != int64(290) {
		t.Errorf("offer args = %v", args[20:])
	}
}

// Table tax is taken on the lines net of their share of the discount, and the
// order is still recognised as carrying tax on top.
func TestPriceOrderTableExclusiveNetLines(t *testing.T) {
	f := flow{InclTax: false, TaxMode: taxTable}
	b := taxBasket()
	b.withDiscount(cartmath.Applied{Off: 290, Alloc: []int64{200, 90}})
	got := priceOrder(f, b, deliveryVia(400), shipTable, "GB", "")
	// standard 2000-200+400 at 20%, reduced 500-90 at 5%: 440 + 20 (half up on 20.5)
	if got.Shipping != 400 || got.Total != 2500-290+400+got.Tax || got.Tax < 450 || got.Tax > 465 {
		t.Errorf("exclusive with a discount = %+v", got)
	}
	o := orderView{ItemsTotal: 2500, DiscountTotal: 290, ShippingTotal: 400, TaxIncluded: got.Tax, Total: got.Total}
	if o.exclusiveTax() != got.Tax {
		t.Error("exclusiveTax does not find the tax on top")
	}
	free := b
	free.Applied.FreeShipping = true
	if got := priceOrder(f, free, deliveryVia(400), shipTable, "GB", ""); got.Shipping != 0 {
		t.Errorf("free shipping = %+v", got)
	}
}

func TestCheckoutUsedUpDiscountAtHold(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 1))
	h.reserve = `{"id":null,"discount":false}`
	withDiscounts(h, "SAVE10", saveCode)
	wantSee(t, postCheckout(t, payForm("confirm_0", "1")), "/cart?code=refused", "")
	if len(h.fetches) != 0 {
		t.Error("Stripe was called for a refused hold")
	}
	h = newCoHost(t, cl("p1", "moss", 1))
	h.reserve = `{"id":null,"discount":false}`
	withDiscounts(h, "", autoSpend)
	wantSee(t, postCheckout(t, payForm("confirm_0", "1")), "/checkout", "")
}

func TestCheckoutDiscountReadErrorRefuses(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 1))
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlCartCode {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return inner(c)
	}
	wantSee(t, postCheckout(t, payForm("confirm_0", "1")), "/checkout", "error")
	if h.called(reserveSQL) {
		t.Error("held stock without knowing the discount")
	}
}

func TestRepricedWithDiscount(t *testing.T) {
	h := newCoHost(t)
	withDiscounts(h, "", saveCode)
	var o orderView
	doc := `{"id":7,"token":"` + testToken + `","status":"expired","method":"delivery","zone_id":3,"rate_key":"t48","rate_name":"Tracked 48","country":"GB","currency":"GBP",
"items_total":1400,"discount_id":3,"discount_code":"SAVE10","discount_total":140,"shipping_total":395,"total":1655,
"lines":[{"pos":1,"product_id":"p1","variant_key":"moss","unit_amount":1400,"qty":1,"discount":140}]}`
	if err := json.Unmarshal([]byte(doc), &o); err != nil {
		t.Fatal(err)
	}
	f := flow{DiscountCodes: true}
	if _, rf, ok := repriced(o, f); !ok || rf.Code != "" {
		t.Errorf("unchanged discount: ok %v refusal %+v", ok, rf)
	}
	// turned off: the same order no longer reprices
	withDiscounts(h, "", "")
	if _, _, ok := repriced(o, f); ok {
		t.Error("a discount that is no longer live still reprices")
	}
	// free shipping: the stored shipping must be 0
	withDiscounts(h, "", shipCode)
	o.DiscountID, o.DiscountCode, o.DiscountTotal, o.ShippingTotal = ptr(int64(5)), "FREESHIP", 0, 0
	o.Lines[0].Discount = 0
	if _, _, ok := repriced(o, f); !ok {
		t.Error("free shipping order does not reprice")
	}
}

// A discounted order marks its coupon open, creates the coupon, and the
// session carries it and the buyer's email and no promotion box.
func TestCheckoutOpensASessionWithACoupon(t *testing.T) {
	h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
	h.settings = `{"currency":"GBP","stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `","allow_promotion_codes":true}`
	var doc map[string]any
	_ = json.Unmarshal([]byte(h.order), &doc)
	doc["discount_total"], doc["discount_code"], doc["checkout_email"] = 140, "SAVE10", "buyer@example.com"
	raw, _ := json.Marshal(doc)
	h.order = string(raw)
	withDiscounts(h, "SAVE10", saveCode)
	inner := h.fetch
	h.fetch = func(args map[string]any) (string, error) {
		if args["url"] == "https://api.stripe.com/v1/coupons" {
			return `{"status":200,"body":"{\"id\":\"cart-` + testToken + `-1\"}"}`, nil
		}
		return inner(args)
	}
	res := postCheckout(t, payForm("confirm_0", "1"))
	if res.Headers["Location"] != stripePage {
		t.Fatalf("location = %s", res.Headers["Location"])
	}
	if !h.called(sqlCouponOpen) {
		t.Error("coupon not marked open")
	}
	var session url.Values
	for _, f := range h.fetches {
		if f["url"] == "https://api.stripe.com/v1/checkout/sessions" {
			session, _ = url.ParseQuery(f["body"].(string))
		}
	}
	if session.Get("discounts[0][coupon]") != "cart-"+testToken+"-1" || session.Get("customer_email") != "buyer@example.com" || session.Has("allow_promotion_codes") {
		t.Errorf("session form = %v", session)
	}
}

// pwywMoss makes moss a pay what you want variant, minimum 5.00, suggested 12.00.
func pwywMoss(h *coHostT) {
	h.variants = func(call) (string, error) {
		return `{"variants":[{"key":"moss","option1":"Moss","pwyw_min":500,"pwyw_suggested":1200,"position":1}]}`, nil
	}
}

func pwywLine(amount int64) string {
	return fmt.Sprintf(`{"product_id":"p1","variant_key":"moss","qty":2,"price_seen":%d,"pwyw":%d}`, amount, amount)
}

func TestLoadBasketPWYWLine(t *testing.T) {
	h := newCoHost(t)
	pwywMoss(h)
	var lines []cartLine
	if err := json.Unmarshal([]byte("["+pwywLine(1200)+"]"), &lines); err != nil {
		t.Fatal(err)
	}
	b, rf := loadBasket(lines, "GBP")
	if rf.Code != "" || b.Items != 2400 || b.Lines[0].V.Price != 1200 {
		t.Fatalf("basket = %+v, refusal %+v", b, rf)
	}
	for _, bad := range []int64{400, 120001} {
		lines[0].PWYW = &bad
		if _, rf := loadBasket(lines, "GBP"); rf.Code != "pwyw" {
			t.Errorf("amount %d: refusal %+v, want pwyw", bad, rf)
		}
	}
	lines[0].PWYW = nil
	if _, rf := loadBasket(lines, "GBP"); rf.Code != "pwyw" {
		t.Errorf("no amount: refusal %+v, want pwyw", rf)
	}
}

func TestRepricedPWYWUnit(t *testing.T) {
	h := newCoHost(t)
	pwywMoss(h)
	doc := func(unit int64) orderView {
		var o orderView
		raw := fmt.Sprintf(`{"id":7,"token":%q,"status":"expired","method":"delivery","zone_id":3,"rate_key":"t48","rate_name":"Tracked 48","country":"GB","currency":"GBP",
"items_total":%d,"shipping_total":395,"total":%d,
"lines":[{"pos":1,"product_id":"p1","variant_key":"moss","unit_amount":%d,"qty":1}]}`, testToken, unit, unit+395, unit)
		if err := json.Unmarshal([]byte(raw), &o); err != nil {
			t.Fatal(err)
		}
		return o
	}
	if _, rf, ok := repriced(doc(1200), flow{}); !ok || rf.Code != "" {
		t.Errorf("unit 1200 within range: ok %v refusal %+v", ok, rf)
	}
	if _, _, ok := repriced(doc(400), flow{}); ok {
		t.Error("unit 400 under the minimum still reprices")
	}
}

// digitalHost makes product p2 a download and p1 stay physical.
func digitalHost(t *testing.T, settings string, lines ...string) *coHostT {
	h := newCoHost(t, lines...)
	h.settings = `{"currency":"GBP",` + settings + `"stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
	h.variants = func(c call) (string, error) {
		if c.args[0] != "p2" {
			return "null", nil
		}
		return `{"variants":[{"key":"","kind":"digital","position":1}]}`, nil
	}
	return h
}

func TestCheckoutDigitalOnlyHasNoMethodStep(t *testing.T) {
	h := digitalHost(t, `"withdrawal":"off",`, cl("p2", "", 2))
	res := postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1"))
	if res.Status != 303 || res.Headers["Location"] != stripePage {
		t.Fatalf("answer = %+v", res)
	}
	a := reserveArgs(h)
	if a == nil || a[2] != "digital" || a[3] != (*int64)(nil) || a[6] != (*int64)(nil) || a[12] != int64(0) || a[13] != int64(1500) || a[25] != "" {
		t.Errorf("reserve args = %#v", a)
	}
	if !h.called(sqlStoreSession) {
		t.Error("session not stored")
	}
}

func TestCheckoutDigitalConsent(t *testing.T) {
	eu := `"shop_country":"DE","withdrawal":"auto",`
	h := digitalHost(t, eu, cl("p2", "", 1))
	wantSee(t, postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1")), "/checkout", "consent")
	if reserveArgs(h) != nil {
		t.Error("held without the consent tick")
	}
	h = digitalHost(t, eu, cl("p2", "", 1))
	postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1", "consent_digital", "1"))
	if a := reserveArgs(h); a == nil || a[25] == "" {
		t.Errorf("reserve args = %#v", a)
	}
	h = digitalHost(t, `"shop_country":"US","withdrawal":"auto",`, cl("p2", "", 1))
	postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1"))
	if a := reserveArgs(h); a == nil || a[25] != "" {
		t.Errorf("non-EU reserve args = %#v", a)
	}
}

// A mixed cart still needs a method and carries the consent when withdrawal is on.
func TestCheckoutMixedCartKeepsTheMethodStep(t *testing.T) {
	h := digitalHost(t, `"shop_country":"DE","withdrawal":"on",`, cl("p1", "moss", 1), cl("p2", "", 1))
	wantSee(t, postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1", "confirm_0", "1", "consent_digital", "1")), "/checkout", "method")
	postCheckout(t, payForm("confirm_0", "1", "consent_digital", "1"))
	if a := reserveArgs(h); a == nil || a[2] != "delivery" || a[25] == "" {
		t.Errorf("reserve args = %#v", a)
	}
}

// A download order restarts without any zone or pickup lookup.
func TestPayRestartsADigitalOrder(t *testing.T) {
	h := digitalHost(t, `"withdrawal":"off",`)
	h.lines = "[]"
	h.order = `{"id":7,"token":"` + testToken + `","status":"expired","hold_state":"released","hold_until":"2026-12-31T12:00:00Z","method":"digital","country":"GB","currency":"GBP",
"items_total":750,"shipping_total":0,"total":750,"session_attempt":1,"stripe_session_id":"cs_old",
"lines":[{"pos":1,"product_id":"p2","variant_key":"","name":"Item p2","unit_amount":750,"qty":1,"tracked":false}]}`
	wantSee(t, payPost(t, testToken), stripePage, "")
	if !h.called(reHoldSQL) {
		t.Error("no re-hold")
	}
	if h.called(sqlZones) || h.called(sqlPickups) {
		t.Error("a digital order looked up a zone or a pickup point")
	}
}

func TestBasketGiftCardLines(t *testing.T) {
	gift := basketLine{Line: cartLine{Qty: 2}, V: variant{Kind: kindGiftCard, Price: 2500}}
	dl := basketLine{Line: cartLine{Qty: 1}, V: variant{Kind: kindDigital, Price: 900}}
	tee := basketLine{Line: cartLine{Qty: 1}, V: variant{Price: 1200}}
	only := basket{Lines: []basketLine{gift}}
	if !only.digitalOnly() || only.hasDigital() || !only.hasGiftCards() || only.giftValue() != 5000 {
		t.Errorf("gift card only: digitalOnly %v hasDigital %v hasGiftCards %v value %d", only.digitalOnly(), only.hasDigital(), only.hasGiftCards(), only.giftValue())
	}
	if mixed := (basket{Lines: []basketLine{gift, dl}}); !mixed.digitalOnly() || !mixed.hasDigital() || mixed.giftValue() != 5000 {
		t.Error("gift card and download must need nothing shipped and keep the consent")
	}
	if phys := (basket{Lines: []basketLine{gift, tee}}); phys.digitalOnly() || phys.giftValue() != 5000 {
		t.Error("gift card and physical line must ship")
	}
	if none := (basket{Lines: []basketLine{tee}}); none.hasGiftCards() || none.giftValue() != 0 {
		t.Error("physical line has no gift card")
	}
}

// payGiftHost serves a lapsed order that spent part of a gift card; card is
// the answer of the by-id card read ("null" for a card that cannot be spent).
func payGiftHost(t *testing.T, card string) *coHostT {
	h := newCoHost(t)
	var o map[string]any
	if err := json.Unmarshal([]byte(coOrder("expired", "released", "2026-12-31T12:00:00Z", 1)), &o); err != nil {
		t.Fatal(err)
	}
	o["giftcard_id"], o["giftcard_total"] = 9, 500
	b, _ := json.Marshal(o)
	h.order = string(b)
	h.lines = "[]"
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlCardByID {
			return card, nil
		}
		return inner(c)
	}
	h.entities = func(a map[string]any) (string, error) {
		if a["id"] == "p1" {
			return `{"id":"p1","schema_slug":"product","name":"Item p1","status":"published","path":"/x","attributes":{"price":20,"variants":[{"key":"moss","label":"Moss","price":14}]}}`, nil
		}
		return checkoutEntries(a)
	}
	return h
}

func TestPayRestartChecksTheGiftCard(t *testing.T) {
	h := payGiftHost(t, `{"id":9,"balance":500,"last4":"CDEF","expires_at":null}`)
	wantSee(t, payPost(t, testToken), stripePage, "")
	if !h.called(reHoldSQL) {
		t.Error("a spendable card stopped the restart")
	}
	for _, c := range h.calls {
		if c.sql == sqlCardByID && (c.args[0] != float64(9) && c.args[0] != int64(9)) && c.args[0] != 9 {
			t.Errorf("card read args = %v", c.args)
		}
	}

	h = payGiftHost(t, `null`)
	wantSee(t, payPost(t, testToken), "/cart", "gcnone")
	if h.called(reHoldSQL) || len(h.fetches) != 0 {
		t.Error("a disabled or expired card was taken again")
	}
}

func TestPayRestartGiftCardSpentMeanwhile(t *testing.T) {
	h := payGiftHost(t, `{"id":9,"balance":0,"last4":"CDEF","expires_at":null}`)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == reHoldSQL {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: `new row for relation "gift_cards" violates check constraint "gift_cards_check"`}
		}
		return inner(c)
	}
	wantSee(t, payPost(t, testToken), "/cart", "gcnone")
	if len(h.fetches) != 0 {
		t.Error("Stripe called without a hold")
	}
}

func TestSellMapsAGiftCardRefusalToShort(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", hostErrText(`database: new row for relation "gift_cards" violates check constraint "gift_cards_check"`)
	}
	if _, err := sellOrder(paidIn{OrderID: 1}); !errors.Is(err, errShort) {
		t.Errorf("err = %v, want errShort", err)
	}
}

// giftCoHost serves a cart with a live gift card of the given balance.
func giftCoHost(t *testing.T, settings string, balance int, lines ...string) *coHostT {
	h := digitalHost(t, settings, lines...)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlCartCard {
			return fmt.Sprintf(`{"applied":true,"card":{"id":9,"balance":%d,"last4":"CDEF","expires_at":null}}`, balance), nil
		}
		if c.sql == sellSQL {
			return `{"outcome":"sold"}`, nil
		}
		return inner(c)
	}
	return h
}

func giftOrder(method string, total, part int) string {
	var o map[string]any
	_ = json.Unmarshal([]byte(coOrder("pending", "held", "2027-01-01T12:31:00Z", 0)), &o)
	o["method"], o["total"], o["giftcard_id"], o["giftcard_total"], o["checkout_email"] = method, total, 9, part, "buyer@example.com"
	b, _ := json.Marshal(o)
	return string(b)
}

func TestCheckoutGiftCardPaysWholeWithoutStripe(t *testing.T) {
	h := giftCoHost(t, `"withdrawal":"off","owner_email":"owner@example.com",`, 5000, cl("p2", "", 2))
	h.order = giftOrder("digital", 1500, 1500)
	res := postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1"))
	wantSee(t, res, "/order?t="+testToken, "")
	a := reserveArgs(h)
	if id, ok := a[26].(*int64); !ok || id == nil || *id != 9 || a[27] != int64(1500) {
		t.Errorf("reserve card args = %v %v", a[26], a[27])
	}
	if len(h.fetches) != 0 {
		t.Errorf("Stripe called: %v", h.fetches)
	}
	var sell []any
	for _, c := range h.calls {
		if c.sql == sellSQL {
			sell = c.args
		}
	}
	if sell == nil {
		t.Fatal("the order was not booked")
	}
	// $3 intent, $4 amount, $5 email, $16 mail kinds.
	if sell[2] != "" || sell[3] != int64(0) || sell[4] != "buyer@example.com" {
		t.Errorf("sell args = %v", sell[:5])
	}
	if kinds := fmt.Sprint(sell[15]); !strings.Contains(kinds, mailOrderConfirmed) || !strings.Contains(kinds, mailOwnerNewOrder) {
		t.Errorf("mail kinds = %v", kinds)
	}
	if h.called(releaseStmt) {
		t.Error("the hold was released")
	}
}

func TestCheckoutGiftCardPartCoverOpensASession(t *testing.T) {
	h := giftCoHost(t, `"withdrawal":"off",`, 500, cl("p2", "", 2))
	h.order = giftOrder("digital", 1500, 500)
	wantSee(t, postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1")), stripePage, "")
	if h.called(sellSQL) || len(h.fetches) != 2 {
		t.Error("a part cover must go to Stripe: a coupon and a session")
	}
	if body, _ := url.ParseQuery(h.fetches[0]["body"].(string)); body.Get("amount_off") != "500" {
		t.Errorf("coupon = %v", body)
	}
	if a := reserveArgs(h); a[27] != int64(500) {
		t.Errorf("card part = %v", a[27])
	}
}

func TestCheckoutGiftCardPartCoverRefusedWithStripeTax(t *testing.T) {
	h := giftCoHost(t, `"withdrawal":"off","stripe_automatic_tax":true,`, 500, cl("p2", "", 2))
	wantSee(t, postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1")), "/cart", "gctax")
	if reserveArgs(h) != nil {
		t.Error("a part cover was held under Stripe Tax")
	}
}

func TestCheckoutAppliedGiftCardNoLongerLive(t *testing.T) {
	h := giftCoHost(t, `"withdrawal":"off",`, 5000, cl("p2", "", 2))
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlCartCard {
			return `{"applied":true,"card":null}`, nil
		}
		return inner(c)
	}
	wantSee(t, postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1")), "/cart", "gcnone")
	if !h.called(sqlSetCartCard) || reserveArgs(h) != nil {
		t.Error("the dead card was kept or the order held")
	}
}

func TestCheckoutGiftCardUsedUpAtHold(t *testing.T) {
	h := giftCoHost(t, `"withdrawal":"off",`, 5000, cl("p2", "", 2))
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == reserveSQL {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: `new row for relation "gift_cards" violates check constraint "gift_cards_check"`}
		}
		return inner(c)
	}
	wantSee(t, postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1")), "/cart", "gcnone")
	if !h.called(sqlSetCartCard) || len(h.fetches) != 0 {
		t.Error("the card was not cleared or Stripe was called")
	}
}

// The cart's earlier pending order gives its card part back before the card
// is read, so the new order is priced on the full balance.
func TestCheckoutReleasesPendingOrderBeforeReadingTheCard(t *testing.T) {
	h := giftCoHost(t, `"withdrawal":"off",`, 5000, cl("p2", "", 2))
	wantSee(t, postCheckout(t, form("do", "pay", "email", "buyer@example.com", "terms", "1")), stripePage, "")
	release, card := -1, -1
	for i, c := range h.calls {
		switch c.sql {
		case releaseCartStmt:
			release = i
		case sqlCartCard:
			card = i
		}
	}
	if release < 0 || card < 0 || release > card {
		t.Errorf("release at %d, card read at %d: the release must come first", release, card)
	}
}

// A signed-in member's verified address wins over the posted one and the
// access subject is stored; a guest is unchanged.
func TestCheckoutAccountEmailAndSubject(t *testing.T) {
	for _, c := range []struct {
		name             string
		visitor          func() (string, error)
		wantEmail, wantS string
	}{
		{"member", member("sub-1", "member@example.com", "members"), "member@example.com", "sub-1"},
		{"member without email", member("sub-2", "", "paid"), "other@example.com", "sub-2"},
		{"guest", nil, "other@example.com", ""},
		{"provider error", func() (string, error) { return "", errors.New("boom") }, "other@example.com", ""},
	} {
		h := newCoHost(t, cl("p1", "moss", 1), cl("p2", "", 2))
		h.visitor = c.visitor
		posted := "other@example.com" // only a verified address may replace it
		res := postCheckout(t, form("do", "pay", "email", posted, "method", "rate:3:t48", "terms", "1", "confirm_0", "1"))
		a := reserveArgs(h)
		if res.Headers["Location"] != stripePage || len(a) != 32 {
			t.Fatalf("%s: location %q, %d args", c.name, res.Headers["Location"], len(a))
		}
		if a[23] != c.wantEmail || a[31] != c.wantS {
			t.Errorf("%s: email %v subject %v, want %s %q", c.name, a[23], a[31], c.wantEmail, c.wantS)
		}
	}
}
