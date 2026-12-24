package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const hookSettings = `{"stripe_secret_key":"` + testKey + `","stripe_webhook_secret":"` + testHook + `","owner_email":"owner@example.com"}`

// hookOrder is the order the events are about: a pending delivery order whose
// zone is 7.
func hookOrder(mods map[string]any) string {
	o := map[string]any{
		"id": 42, "token": testToken, "stripe_session_id": "cs_test_new1", "status": "pending", "hold_state": "held", "method": "delivery", "zone_id": 7,
		"currency": "GBP", "items_total": 2400, "shipping_total": 495, "total": 2895,
		"lines": []any{map[string]any{"pos": 1, "product_id": "p1", "name": "Tea tin", "unit_amount": 1200, "qty": 2, "tracked": true}},
	}
	for k, v := range mods {
		o[k] = v
	}
	b, _ := json.Marshal(o)
	return string(b)
}

// hookHost answers the statements a webhook runs. order is the order row
// ("null" for none), regions the zone's regions, sell the answer of the sale.
type hookHostT struct {
	*fakeHost
	order, regions string
	reloaded       string // the order as a second read sees it, h.order when empty
	seen           bool
	sell           func() (string, error)
	paidShort      string
	released       string
	byIntent       string // the answer of sqlOrderByIntent: an order id or "null"
	mirror         string // the answer of sqlMirrorRefunds
}

func newHookHost(t *testing.T) *hookHostT {
	h := &hookHostT{fakeHost: newFakeHost(t), order: hookOrder(nil), regions: `[]`,
		sell: func() (string, error) { return `{"outcome":"sold"}`, nil }, paidShort: `{"changed":true}`, released: `{"released":true}`,
		byIntent: `42`, mirror: `{"changed":true,"status":"refunded"}`}
	h.settings = hookSettings
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlEventSeen:
			return strconv.FormatBool(h.seen), nil
		case sqlOrderByToken:
			return h.order, nil
		case sqlOrderByID:
			if h.reloaded != "" {
				return h.reloaded, nil
			}
			return h.order, nil
		case sqlZoneRegions:
			return h.regions, nil
		case sellSQL:
			return h.sell()
		case paidShortSQL:
			return h.paidShort, nil
		case releaseStmt:
			return h.released, nil
		case sqlOrderByIntent:
			return h.byIntent, nil
		case sqlMirrorRefunds:
			return h.mirror, nil
		}
		return "null", nil
	}
	return h
}

func (h *hookHostT) statements(sql string) []call {
	var out []call
	for _, c := range h.calls {
		if c.sql == sql {
			out = append(out, c)
		}
	}
	return out
}

// event is a checkout.session event for order 42.
func event(id, typ, status string, extra string) string {
	return `{"id":"` + id + `","type":"` + typ + `","data":{"object":{"id":"cs_test_new1","client_reference_id":"` + testToken + `","metadata":{"order_ref":"` + testToken + `"},` +
		`"payment_status":"` + status + `","amount_total":2895,"currency":"gbp","payment_intent":"pi_test_1",` +
		`"customer_details":{"email":"buyer@example.com","name":"Pat Buyer","phone":"+441234"}` + extra + `}}}`
}

const (
	shipNew = `,"collected_information":{"shipping_details":{"name":"Pat","address":{"line1":"1 High St","city":"Leeds","state":"%s","postal_code":"%s","country":"%s"}}}`
	shipOld = `,"shipping_details":{"name":"Pat","address":{"line1":"1 High St","city":"Leeds","state":"%s","postal_code":"%s","country":"%s"}}`
)

func ship(shape, state, postcode, country string) string {
	return fill(shape, state, postcode, country)
}

func fill(shape string, a ...string) string {
	for _, v := range a {
		shape = strings.Replace(shape, "%s", v, 1)
	}
	return shape
}

func signedHook(body string) sdk.HTTPRequest {
	ts := strconv.FormatInt(now().Unix(), 10)
	return hookRequest(body, "t="+ts+",v1="+sign(testHook, ts, body))
}

func hookRequest(body, sig string) sdk.HTTPRequest {
	h := map[string]string{"content-type": "application/json"}
	if sig != "" {
		h["Stripe-Signature"] = sig
	}
	return sdk.HTTPRequest{Method: http.MethodPost, Pattern: routeWebhook, Path: routeWebhook, Headers: h, Body: body}
}

func postHook(t *testing.T, r sdk.HTTPRequest) (int, string) {
	t.Helper()
	res, err := serve(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.SetCookies) != 0 {
		t.Errorf("the webhook set a cookie")
	}
	return res.Status, res.Body
}

func TestWebhookRejectsBadSignatures(t *testing.T) {
	body := event("evt_1", "checkout.session.completed", "paid", "")
	ts := strconv.FormatInt(now().Unix(), 10)
	stale := strconv.FormatInt(now().Unix()-301, 10)
	good := sign(testHook, ts, body)
	cases := map[string]sdk.HTTPRequest{
		"missing":      hookRequest(body, ""),
		"stale":        hookRequest(body, "t="+stale+",v1="+sign(testHook, stale, body)),
		"other body":   hookRequest(strings.Replace(body, "2895", "1", 1), "t="+ts+",v1="+good),
		"wrong secret": hookRequest(body, "t="+ts+",v1="+sign("whsec_otherfake01", ts, body)),
		"garbage":      hookRequest(body, "v1=zz"),
		"not json":     signedHook("not json"),
		"bad event id": signedHook(strings.Replace(body, "evt_1", "x", 1)),
	}
	for name, r := range cases {
		h := newHookHost(t)
		if status, out := postHook(t, r); status != 400 {
			t.Errorf("%s: %d %s", name, status, out)
		}
		if len(h.calls) != 0 {
			t.Errorf("%s: %d db calls", name, len(h.calls))
		}
	}
	for name, r := range map[string]sdk.HTTPRequest{
		"form":      {Method: "POST", Pattern: routeWebhook, Headers: map[string]string{"content-type": "application/x-www-form-urlencoded"}, Body: body},
		"empty":     signedHook(""),
		"base64":    {Method: "POST", Pattern: routeWebhook, Headers: map[string]string{"content-type": "application/json"}, BodyB64: "AAEC"},
		"too large": signedHook(strings.Repeat("x", maxWebhookBody+1)),
	} {
		h := newHookHost(t)
		if status, _ := postHook(t, r); status != 400 || len(h.calls) != 0 {
			t.Errorf("%s: %d, %d calls", name, status, len(h.calls))
		}
	}
	// Without both keys nothing is accepted.
	h := newHookHost(t)
	h.settings = `{"stripe_secret_key":"` + testKey + `"}`
	if status, out := postHook(t, signedHook(body)); status != 400 || len(h.calls) != 0 {
		t.Errorf("no webhook secret: %d %s, %d calls", status, out, len(h.calls))
	}
	// A cross-site header does not matter: the webhook is not a form.
	h = newHookHost(t)
	r := signedHook(body)
	r.Headers["sec-fetch-site"] = "cross-site"
	if status, out := postHook(t, r); status != 200 {
		t.Errorf("cross-site header: %d %s", status, out)
	}
}

func TestWebhookPaidBooksOnceFromRows(t *testing.T) {
	h := newHookHost(t)
	status, out := postHook(t, signedHook(event("evt_1", "checkout.session.completed", "paid", ship(shipNew, "", "LS1 1AA", "GB"))))
	if status != 200 || out != `{"status":"paid"}` {
		t.Fatalf("%d %s", status, out)
	}
	sells := h.statements(sellSQL)
	if len(sells) != 1 {
		t.Fatalf("%d sell statements", len(sells))
	}
	a := sells[0].args
	if a[0] != int64(42) || a[2] != "pi_test_1" || a[3] != int64(2895) || a[4] != "buyer@example.com" || a[8] != "1 High St" ||
		a[12] != "LS1 1AA" || a[14] != false || a[15] != `["order_confirmed","owner_new_order"]` {
		t.Errorf("sell args = %v", a)
	}
	rec := h.statements(sqlEventRecord)
	if len(rec) != 1 || rec[0].args[0] != "evt_1" || rec[0].args[2] != int64(42) || rec[0].args[3] != "paid" {
		t.Errorf("record = %+v", rec)
	}
	// The record comes after the effect, and nothing writes lines or totals.
	var order []string
	for _, c := range h.calls {
		switch c.sql {
		case sellSQL:
			order = append(order, "sell")
		case sqlEventRecord:
			order = append(order, "record")
		}
		if strings.Contains(c.sql, "UPDATE order_lines") || strings.Contains(c.sql, "INSERT INTO order_lines") {
			t.Errorf("an event wrote order lines")
		}
	}
	if strings.Join(order, ",") != "sell,record" {
		t.Errorf("order = %v", order)
	}
}

func TestWebhookReplayDoesNothing(t *testing.T) {
	h := newHookHost(t)
	h.seen = true
	status, out := postHook(t, signedHook(event("evt_1", "checkout.session.completed", "paid", "")))
	if status != 200 || out != `{"status":"duplicate"}` || len(h.statements(sellSQL)) != 0 || len(h.statements(sqlEventRecord)) != 0 {
		t.Errorf("%d %s, %d calls", status, out, len(h.calls))
	}
	// A second delivery under another event id books a paid order again as a
	// no-op: the statement matches nothing, so no mail row is made.
	h = newHookHost(t)
	h.sell = func() (string, error) { return `{"outcome":null}`, nil }
	if _, out := postHook(t, signedHook(event("evt_2", "checkout.session.completed", "paid", ""))); out != `{"status":"ignored"}` {
		t.Errorf("replay under a new id: %s", out)
	}
}

func TestWebhookLatePayment(t *testing.T) {
	h := newHookHost(t)
	h.order = hookOrder(map[string]any{"status": "expired", "hold_state": "released"})
	h.sell = func() (string, error) { return `{"outcome":"late_sold"}`, nil }
	if _, out := postHook(t, signedHook(event("evt_1", "checkout.session.completed", "paid", ""))); out != `{"status":"late_paid"}` {
		t.Errorf("late sold: %s", out)
	}
	// The units are gone: paid, short, with the owner told of that instead.
	h = newHookHost(t)
	h.sell = func() (string, error) { return "", hostErrText(stockCheckMsg) }
	_, out := postHook(t, signedHook(event("evt_1", "checkout.session.completed", "paid", "")))
	short := h.statements(paidShortSQL)
	if out != `{"status":"paid_short"}` || len(short) != 1 || short[0].args[15] != `["order_confirmed","owner_paid_short"]` {
		t.Errorf("paid short: %s %+v", out, short)
	}
	// A host error is a 503 so Stripe retries, and nothing is recorded.
	h = newHookHost(t)
	h.sell = func() (string, error) { return "", hostErrText("connection lost") }
	if status, _ := postHook(t, signedHook(event("evt_1", "checkout.session.completed", "paid", ""))); status != 503 || len(h.statements(sqlEventRecord)) != 0 {
		t.Errorf("host error: %d", status)
	}
}

func TestWebhookSessionEndedReleasesCurrentOnly(t *testing.T) {
	h := newHookHost(t)
	_, out := postHook(t, signedHook(event("evt_1", "checkout.session.expired", "unpaid", "")))
	rel := h.statements(releaseStmt)
	if out != `{"status":"expired"}` || len(rel) != 1 || rel[0].args[0] != int64(42) || rel[0].args[1] != "cs_test_new1" {
		t.Errorf("current session: %s %+v", out, rel)
	}
	// The order has moved to another session: the guard releases nothing.
	h = newHookHost(t)
	h.released = `{"released":false}`
	if _, out := postHook(t, signedHook(event("evt_2", "checkout.session.async_payment_failed", "unpaid", ""))); out != `{"status":"ignored"}` {
		t.Errorf("old session: %s", out)
	}
	if len(h.statements(sellSQL)) != 0 {
		t.Error("an ended session sold the order")
	}
}

func TestWebhookUnpaidAndAsync(t *testing.T) {
	h := newHookHost(t)
	_, out := postHook(t, signedHook(event("evt_1", "checkout.session.completed", "unpaid", ship(shipNew, "NY", "10001", "US"))))
	contact := h.statements(sqlContactOnly)
	if out != `{"status":"contact"}` || len(contact) != 1 || contact[0].args[2] != "buyer@example.com" || len(h.statements(sellSQL)) != 0 {
		t.Errorf("unpaid completed: %s %+v", out, contact)
	}
	h = newHookHost(t)
	if _, out := postHook(t, signedHook(event("evt_2", "checkout.session.async_payment_succeeded", "paid", ""))); out != `{"status":"paid"}` || len(h.statements(sellSQL)) != 1 {
		t.Errorf("async success: %s", out)
	}
}

func TestWebhookIgnores(t *testing.T) {
	body := event("evt_1", "checkout.session.completed", "paid", "")
	for name, mod := range map[string]func(string) string{
		"unknown type": func(b string) string { return strings.Replace(b, "checkout.session.completed", "customer.created", 1) },
		"reference differs": func(b string) string {
			return strings.Replace(b, `"order_ref":"`+testToken+`"`, `"order_ref":"`+strings.Repeat("a", 32)+`"`, 1)
		},
		"no metadata": func(b string) string { return strings.Replace(b, `"metadata":{"order_ref":"`+testToken+`"},`, "", 1) },
		"reference text": func(b string) string {
			return strings.Replace(b, `"client_reference_id":"`+testToken+`"`, `"client_reference_id":"42"`, 1)
		},
		"currency": func(b string) string { return strings.Replace(b, `"currency":"gbp"`, `"currency":"eur"`, 1) },
	} {
		h := newHookHost(t)
		status, out := postHook(t, signedHook(mod(body)))
		if status != 200 || out != `{"status":"ignored"}` || len(h.statements(sellSQL)) != 0 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	h := newHookHost(t)
	h.order = "null"
	if status, out := postHook(t, signedHook(body)); status != 200 || out != `{"status":"ignored"}` || len(h.statements(sellSQL)) != 0 {
		t.Errorf("unknown order: %d %s", status, out)
	}
	for _, c := range h.logs {
		if strings.Contains(c, testKey) || strings.Contains(c, testHook) {
			t.Error("a log line holds a key")
		}
	}
}

func TestWebhookAddressCheck(t *testing.T) {
	usCa := `[{"kind":"subdivision","code":"US-NY","mode":"include"},{"kind":"subdivision","code":"CA","mode":"include"}]`
	postEx := `[{"kind":"postcode","code":"BT","mode":"exclude"}]`
	cases := []struct {
		name, regions, state, postcode, country string
		method                                  string
		want                                    bool
	}{
		{"match US", usCa, "NY", "10001", "US", "delivery", false},
		{"match CA prefixed", usCa, "US-CA", "94000", "US", "delivery", false},
		{"mismatch", usCa, "TX", "75001", "US", "delivery", true},
		{"blank state", usCa, "", "10001", "US", "delivery", true},
		{"excluded postcode", postEx, "", "BT1 1AA", "GB", "delivery", true},
		{"allowed postcode", postEx, "", "LS1 1AA", "GB", "delivery", false},
		{"no regions", `[]`, "TX", "75001", "US", "delivery", false},
		{"pickup order with a regions zone", usCa, "TX", "75001", "US", "collection", false},
	}
	for _, c := range cases {
		for shape, extra := range map[string]string{"new": shipNew, "old": shipOld} {
			h := newHookHost(t)
			h.regions = c.regions
			h.order = hookOrder(map[string]any{"method": c.method})
			postHook(t, signedHook(event("evt_1", "checkout.session.completed", "paid", ship(extra, c.state, c.postcode, c.country))))
			sells := h.statements(sellSQL)
			if len(sells) != 1 {
				t.Fatalf("%s/%s: %d sells", c.name, shape, len(sells))
			}
			a := sells[0].args
			wantKinds := `["order_confirmed","owner_new_order"]`
			if c.want {
				wantKinds = `["order_confirmed","owner_new_order","owner_address_check"]`
			}
			if a[14] != c.want || a[15] != wantKinds || a[11] != c.state || a[12] != c.postcode {
				t.Errorf("%s/%s: flag=%v kinds=%v state=%v pc=%v", c.name, shape, a[14], a[15], a[11], a[12])
			}
			if c.method == "collection" && len(h.statements(sqlZoneRegions)) != 0 {
				t.Errorf("%s: a pickup order read the zone", c.name)
			}
		}
	}
}

func TestWebhookDatabaseDownIs503(t *testing.T) {
	h := newHookHost(t)
	h.answer = func(call) (string, error) { return "", hostErrText("connection lost") }
	status, out := postHook(t, signedHook(event("evt_1", "checkout.session.completed", "paid", "")))
	if status != 503 || strings.Contains(out, "lost") {
		t.Errorf("%d %s", status, out)
	}
	// A host that cannot even give settings: 503, not a refusal.
	orig := callHost
	callHost = func(fn string, args, out any) error { return hostErrText("down") }
	defer func() { callHost = orig }()
	if status, _ := postHook(t, signedHook("{}")); status != 503 {
		t.Errorf("settings down: %d", status)
	}
}

// The event names the order by its random token, never by the sequential id
// another site or system on the same Stripe account also uses (the order
// number of its own), and only the current session books it.
func TestWebhookBindsEventToOrderAndSession(t *testing.T) {
	for name, mod := range map[string]func(string) string{
		"sequential id":  func(b string) string { return strings.NewReplacer(testToken, "42").Replace(b) },
		"metadata is id": func(b string) string { return strings.Replace(b, `"order_ref":"`+testToken+`"`, `"order_ref":"42"`, 1) },
	} {
		h := newHookHost(t)
		body := mod(event("evt_1", "checkout.session.completed", "paid", ""))
		status, out := postHook(t, signedHook(body))
		if status != 200 || out != `{"status":"ignored"}` || len(h.statements(sellSQL)) != 0 || len(h.statements(paidShortSQL)) != 0 ||
			len(h.statements(sqlContactOnly)) != 0 {
			t.Errorf("%s: %d %s", name, status, out)
		}
	}
	h := newHookHost(t)
	postHook(t, signedHook(event("evt_1", "checkout.session.completed", "paid", "")))
	if len(h.statements(sellSQL)) != 1 {
		t.Error("the current session did not book the order")
	}
}

// A session whose total is 0 (a 100 % promotion code) completes with
// no_payment_required: it is a paid order of 0, not one left to lapse.
func TestWebhookNoPaymentRequiredBooksAsPaid(t *testing.T) {
	for _, typ := range []string{"checkout.session.completed", "checkout.session.async_payment_succeeded"} {
		h := newHookHost(t)
		body := strings.Replace(event("evt_1", typ, "no_payment_required", ""), `"amount_total":2895`, `"amount_total":0`, 1)
		if _, out := postHook(t, signedHook(body)); out != `{"status":"paid"}` {
			t.Errorf("%s: %s", typ, out)
		}
		sells := h.statements(sellSQL)
		if len(sells) != 1 || sells[0].args[3] != int64(0) || len(h.statements(sqlContactOnly)) != 0 {
			t.Errorf("%s: sells %+v", typ, sells)
		}
	}
}

// earlierSession is the event of a session the pay step has replaced: the
// order's current one is cs_test_new1.
func earlierSession(typ string) string {
	return strings.Replace(event("evt_1", typ, "paid", ""), `"id":"cs_test_new1"`, `"id":"cs_test_old0"`, 1)
}

func (h *hookHostT) expiredSession(id string) bool {
	for _, f := range h.fetches {
		if f["url"] == "https://api.stripe.com/v1/checkout/sessions/"+id+"/expire" {
			return true
		}
	}
	return false
}

// S1 is paid after the buyer restarted the payment (S2 is current): the money
// is taken, so the order books, and S2 is closed so it cannot be paid again.
func TestWebhookEarlierSessionPaidAfterRestartBooksTheOrder(t *testing.T) {
	for _, typ := range []string{"checkout.session.completed", "checkout.session.async_payment_succeeded"} {
		h := newHookHost(t)
		h.fetch = func(map[string]any) (string, error) { return `{"status":200,"body":"{}"}`, nil }
		status, out := postHook(t, signedHook(earlierSession(typ)))
		if status != 200 || out != `{"status":"paid"}` || len(h.statements(sellSQL)) != 1 {
			t.Errorf("%s: %d %s sells %d", typ, status, out, len(h.statements(sellSQL)))
		}
		if !h.expiredSession("cs_test_new1") {
			t.Errorf("%s: the current session was not closed", typ)
		}
	}
	// The current session paying closes nothing.
	h := newHookHost(t)
	postHook(t, signedHook(event("evt_1", "checkout.session.completed", "paid", "")))
	if len(h.fetches) != 0 {
		t.Errorf("fetches %v", h.fetches)
	}
}

// A second payment for an order that is already paid is not booked again: the
// owner gets one mail naming the intent to refund, whatever the event count.
func TestWebhookSecondPaidSessionQueuesTheOwnerMailOnce(t *testing.T) {
	h := newHookHost(t)
	h.sell = func() (string, error) { return `{"outcome":null}`, nil }
	h.reloaded = hookOrder(map[string]any{"status": "paid", "hold_state": "sold", "number": 5, "payment_intent": "pi_test_0"})
	body := earlierSession("checkout.session.completed")
	for _, id := range []string{"evt_1", "evt_2"} {
		_, out := postHook(t, signedHook(strings.Replace(body, `"evt_1"`, `"`+id+`"`, 1)))
		if out != `{"status":"second_payment"}` {
			t.Fatalf("%s: %s", id, out)
		}
	}
	q := h.statements(sqlQueueDoublePaid)
	want := mailOwnerDoublePaid + ":42:pi_test_1"
	if len(q) != 2 || q[0].args[0] != mailOwnerDoublePaid || q[0].args[1] != int64(42) || q[0].args[2] != want || q[1].args[2] != want {
		t.Errorf("queue %+v", q)
	}
	logged := false
	for _, l := range h.logs {
		logged = logged || l == "cart webhook second_payment order 42"
	}
	if !logged || len(h.statements(paidShortSQL)) != 0 {
		t.Errorf("logs %v", h.logs)
	}
	// The same payment seen again (a second event of the intent) changes nothing.
	h = newHookHost(t)
	h.sell = func() (string, error) { return `{"outcome":null}`, nil }
	h.reloaded = hookOrder(map[string]any{"status": "paid", "hold_state": "sold", "number": 5, "payment_intent": "pi_test_1"})
	if _, out := postHook(t, signedHook(event("evt_3", "checkout.session.async_payment_succeeded", "paid", ""))); out != `{"status":"ignored"}` || len(h.statements(sqlQueueDoublePaid)) != 0 {
		t.Errorf("same intent: %s", out)
	}
}

// Two payments both short at once: the loser's paid_short changes nothing, and it is flagged.
func TestWebhookConcurrentShortPaymentIsFlagged(t *testing.T) {
	h := newHookHost(t)
	h.sell = func() (string, error) { return "", hostErrText(stockCheckMsg) }
	h.paidShort = `{"changed":false}`
	h.reloaded = hookOrder(map[string]any{"status": "paid_short", "hold_state": "released", "payment_intent": "pi_test_0"})
	_, out := postHook(t, signedHook(event("evt_1", "checkout.session.completed", "paid", "")))
	q := h.statements(sqlQueueDoublePaid)
	if out != `{"status":"second_payment"}` || len(q) != 1 || q[0].args[2] != mailOwnerDoublePaid+":42:pi_test_1" {
		t.Errorf("%s %+v", out, q)
	}
}

// chargeRefunded is a signed-event body for a refunded charge.
func chargeRefunded(evID, ch, pi string) string {
	return `{"id":"` + evID + `","type":"charge.refunded","data":{"object":{"id":"` + ch + `","object":"charge","payment_intent":"` + pi + `","amount_refunded":700,"refunds":{"data":[{"id":"re_embedded","amount":99999,"status":"succeeded"}]}}}}`
}

// refundList is the answer of GET /v1/refunds as the host's fetch cell.
func refundList(rows ...string) string {
	b, _ := json.Marshal(map[string]any{"status": 200, "body": `{"data":[` + strings.Join(rows, ",") + `]}`})
	return string(b)
}

func TestWebhookChargeRefundedMirrors(t *testing.T) {
	h := newHookHost(t)
	h.fetch = func(map[string]any) (string, error) {
		return refundList(`{"id":"re_d1","amount":700,"status":"succeeded"}`, `{"id":"re_d2","amount":50,"status":"failed"}`,
			`{"id":"re_d3","amount":20,"status":"pending"}`, `{"id":"bad id","amount":5,"status":"succeeded"}`), nil
	}
	status, out := postHook(t, signedHook(chargeRefunded("evt_r1", "ch_test_1", "pi_test_1")))
	if status != 200 || out != `{"status":"refunded"}` {
		t.Fatalf("answer = %d %s", status, out)
	}
	if len(h.fetches) != 1 {
		t.Fatalf("%d Stripe calls, want 1", len(h.fetches))
	}
	c := h.fetches[0]
	if c["method"] != "GET" || c["url"] != "https://api.stripe.com/v1/refunds?charge=ch_test_1&limit=100" || c["body"] != nil {
		t.Errorf("Stripe call = %v", c)
	}
	if _, has := c["headers"].(map[string]string)["Idempotency-Key"]; has {
		t.Error("a read carries an idempotency key")
	}
	m := h.statements(sqlMirrorRefunds)
	if len(m) != 1 || m[0].args[0] != int64(42) {
		t.Fatalf("mirror statements = %+v, want one for order 42", m)
	}
	// The embedded list of the event is not used; failed refunds and bad ids are dropped.
	list, _ := m[0].args[1].(string)
	var rows []stripeRefundRow
	if err := json.Unmarshal([]byte(list), &rows); err != nil || len(rows) != 2 || rows[0].ID != "re_d1" || rows[1].ID != "re_d3" {
		t.Errorf("mirrored rows = %s", list)
	}
	if rec := h.statements(sqlEventRecord); len(rec) != 1 || rec[0].args[0] != "evt_r1" || rec[0].args[2] != int64(42) {
		t.Errorf("event records = %+v", rec)
	}
	for _, s := range []string{sqlMirrorRefunds, sqlOrderByIntent} {
		assertGuardWords(t, s)
	}
}

func TestWebhookChargeRefundedReplay(t *testing.T) {
	h := newHookHost(t)
	h.seen = true
	status, out := postHook(t, signedHook(chargeRefunded("evt_r1", "ch_test_1", "pi_test_1")))
	if status != 200 || out != `{"status":"duplicate"}` || len(h.fetches) != 0 || len(h.statements(sqlMirrorRefunds)) != 0 {
		t.Errorf("replay = %d %s, %d fetches", status, out, len(h.fetches))
	}
}

func TestWebhookChargeRefundedUnknownCharge(t *testing.T) {
	h := newHookHost(t)
	h.byIntent = `null`
	status, out := postHook(t, signedHook(chargeRefunded("evt_r1", "ch_test_1", "pi_other")))
	if status != 200 || out != `{"status":"ignored"}` {
		t.Errorf("unknown charge = %d %s", status, out)
	}
	if len(h.fetches) != 0 || len(h.statements(sqlMirrorRefunds)) != 0 || len(h.statements(sqlEventRecord)) != 0 {
		t.Error("an unknown charge reached Stripe, the mirror or the event table")
	}
	// A body that is not a charge with ids is ignored before any call.
	h = newHookHost(t)
	body := strings.Replace(chargeRefunded("evt_r2", "ch_test_1", "pi_test_1"), `"object":"charge"`, `"object":"dispute"`, 1)
	if _, out := postHook(t, signedHook(body)); out != `{"status":"ignored"}` || len(h.calls) != 0 {
		t.Errorf("non-charge object: %s, %d db calls", out, len(h.calls))
	}
}

func TestWebhookChargeRefundedStripeDown(t *testing.T) {
	h := newHookHost(t)
	h.fetch = func(map[string]any) (string, error) { return `{"status":500,"body":"{}"}`, nil }
	if status, out := postHook(t, signedHook(chargeRefunded("evt_r1", "ch_test_1", "pi_test_1"))); status != 503 || out != `{"status":"unavailable"}` {
		t.Errorf("Stripe down = %d %s, want 503", status, out)
	}
	if len(h.statements(sqlEventRecord)) != 0 || len(h.statements(sqlMirrorRefunds)) != 0 {
		t.Error("a failed refund listing was recorded, so Stripe's retry would be dropped")
	}
	// The key lacks the Refunds read scope: 403 is a failure to retry, not a recorded event.
	h = newHookHost(t)
	h.fetch = func(map[string]any) (string, error) { return `{"status":403,"body":"{}"}`, nil }
	if status, _ := postHook(t, signedHook(chargeRefunded("evt_r1", "ch_test_1", "pi_test_1"))); status != 503 || len(h.statements(sqlEventRecord)) != 0 {
		t.Errorf("Stripe refused = %d, want 503 and no record", status)
	}
}

// The events of the sale are published after the call to Stripe that can still
// fail: the host drops the emits of a failed call, the rows would be marked sent.
func TestWebhookDrainsEventsAfterClosingTheOtherSession(t *testing.T) {
	h := newHookHost(t)
	var order []string
	h.fetch = func(map[string]any) (string, error) {
		order = append(order, "fetch")
		return `{"status":200,"body":"{}"}`, nil
	}
	h.emitErr = func(sdk.EventEmitArgs) error {
		order = append(order, "emit")
		return nil
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlPendingEvents {
			return `[{"id":1,"name":"cart.purchase","order_id":42,"ref_id":1,"key":"cart.purchase-42-1"}]`, nil
		}
		return inner(c)
	}
	postHook(t, signedHook(earlierSession("checkout.session.completed")))
	if strings.Join(order, ",") != "fetch,emit" {
		t.Errorf("host calls in order: %v, want fetch then emit", order)
	}
}
