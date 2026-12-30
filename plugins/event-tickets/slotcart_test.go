package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const (
	openSale = `{"open":true,"left":8,"capacity":10,"taken":2,"min_party":1,"max_party":6,"types":[]}`

	// Adult 5 (10.00), Family 6 (seats_each 4, 30.00), Private 7 (whole_slot, 200.00),
	// Seated 8, Off 9 (not on sale).
	slotTypes = `[{"id":5,"event_id":"e1","name":"Adult","capacity":0,"taken":0,"waitlist":false,"on_sale":true,"position":0,"price_cents":1000,"seats_each":1,"whole_slot":false},
{"id":6,"event_id":"e1","name":"Family","capacity":0,"taken":0,"waitlist":false,"on_sale":true,"position":1,"price_cents":3000,"seats_each":4,"whole_slot":false},
{"id":7,"event_id":"e1","name":"Private","capacity":0,"taken":0,"waitlist":false,"on_sale":true,"position":2,"price_cents":20000,"seats_each":1,"whole_slot":true},
{"id":8,"event_id":"e1","name":"Seated","capacity":0,"taken":0,"waitlist":false,"on_sale":true,"position":3,"price_cents":1000,"seated":true,"seats_each":1,"whole_slot":false},
{"id":9,"event_id":"e1","name":"Off","capacity":0,"taken":0,"waitlist":false,"on_sale":false,"position":4,"price_cents":1000,"seats_each":1,"whole_slot":false}]`
)

// slotPayHost is payHost for a scheduled entry with an open time (slot 3).
func slotPayHost(t *testing.T) *payHost {
	t.Helper()
	h := newPayHost(t)
	h.types, h.sale, h.sched = slotTypes, openSale, `true`
	return h
}

func TestReadSlotSaleDecodes(t *testing.T) {
	h := slotPayHost(t)
	got, err := readSlotSale("e1", 3, 180)
	if err != nil || got == nil || !got.Open || got.Left != 8 || got.Capacity != 10 || got.MaxParty != 6 {
		t.Fatalf("%+v %v", got, err)
	}
	c := h.with("'open', s.status")[0]
	if len(c.args) != 3 || c.args[0] != "e1" || c.args[1] != int64(3) || c.args[2] != 180 {
		t.Errorf("args %v", c.args)
	}
	h.sale = `null`
	if got, err := readSlotSale("e1", 4, 180); err != nil || got != nil {
		t.Errorf("another entry's slot: %+v %v", got, err)
	}
}

func TestLoadSlotCartFiltersTypes(t *testing.T) {
	h := slotPayHost(t)
	c, bad := loadSlotCart("e1", 3, "")
	if bad != nil {
		t.Fatalf("%d", bad.Status)
	}
	var ids []int64
	for _, ty := range c.Types {
		ids = append(ids, ty.ID)
	}
	if !same(ids, []int64{5, 6, 7}) { // seated and off-sale types are dropped
		t.Errorf("types %v", ids)
	}
	h.sale = `{"open":true,"left":8,"capacity":10,"taken":2,"min_party":1,"max_party":6,"types":[6]}`
	c, bad = loadSlotCart("e1", 3, "")
	if bad != nil || len(c.Types) != 1 || c.Types[0].ID != 6 {
		t.Errorf("slot_types filter: %+v", c.Types)
	}
	h.sale = `{"open":false,"left":8,"capacity":10,"taken":2,"min_party":1,"max_party":6,"types":[]}`
	if _, bad = loadSlotCart("e1", 3, ""); bad == nil || bad.Status != http.StatusConflict || !strings.Contains(bad.Body, "slot_closed") {
		t.Errorf("closed time: %+v", bad)
	}
	h.sale = `null`
	if _, bad = loadSlotCart("e1", 3, ""); bad == nil || bad.Status != http.StatusConflict {
		t.Errorf("not the entry's time: %+v", bad)
	}
	h.sched = `false`
	if _, bad = loadSlotCart("e1", 3, ""); bad == nil || bad.Status != http.StatusNotFound {
		t.Errorf("entry without times: %+v", bad)
	}
}

func TestSlotPlaces(t *testing.T) {
	types := []ticketType{{ID: 5, SeatsEach: 1}, {ID: 6, SeatsEach: 4}, {ID: 7, WholeSlot: true, SeatsEach: 1}, {ID: 8}}
	for _, c := range []struct {
		name          string
		items         []rsvpItem
		places, count int
		ok            bool
	}{
		{"seats each", []rsvpItem{{Type: 6, Qty: 2}}, 8, 2, true},
		{"mixed", []rsvpItem{{Type: 5, Qty: 3}, {Type: 6, Qty: 1}}, 7, 4, true},
		{"unset seats_each is one", []rsvpItem{{Type: 8, Qty: 2}}, 2, 2, true},
		{"whole alone", []rsvpItem{{Type: 7, Qty: 1}}, 12, 1, true},
		{"whole with another line", []rsvpItem{{Type: 7, Qty: 1}, {Type: 5, Qty: 1}}, 0, 0, false},
		{"whole twice", []rsvpItem{{Type: 7, Qty: 2}}, 0, 0, false},
		{"unknown type", []rsvpItem{{Type: 99, Qty: 1}}, 0, 0, false},
	} {
		p, n, ok := slotPlaces(types, c.items, 12)
		if p != c.places || n != c.count || ok != c.ok {
			t.Errorf("%s: %d %d %v", c.name, p, n, ok)
		}
	}
}

func TestSlotCheck(t *testing.T) {
	sale := slotSale{Open: true, Left: 6, Capacity: 10, Taken: 4, MinParty: 2, MaxParty: 5}
	for _, c := range []struct {
		name            string
		places, tickets int
		want            string
	}{
		{"fits", 4, 4, ""},
		{"below min", 1, 1, "party"},
		{"above max", 6, 6, "party"},
		{"too many places", 8, 4, "slot_full"},
		{"whole time while taken", 10, 1, "slot_full"},
	} {
		got := slotCheck(sale, c.places, c.tickets)
		switch {
		case c.want == "" && got != nil:
			t.Errorf("%s: refused %s", c.name, got.Body)
		case c.want != "" && (got == nil || got.Status != http.StatusConflict || !strings.Contains(got.Body, `"`+c.want+`"`)):
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	empty := slotSale{Open: true, Left: 10, Capacity: 10, MinParty: 2, MaxParty: 5}
	if got := slotCheck(empty, 10, 1); got != nil { // whole time, party limits do not apply
		t.Errorf("whole time of an empty slot refused: %s", got.Body)
	}
}

func TestSlotCheckHoldShareIsOthersHolds(t *testing.T) {
	fresh := slotSale{Open: true, Left: 14, Capacity: 14, MinParty: 1, MaxParty: 10}
	if got := slotCheck(fresh, 12, 3); got != nil { // 3 family tickets of 4 on an empty time
		t.Errorf("12 places on an empty time of 14 refused: %s", got.Body)
	}
	crowded := slotSale{Open: true, Left: 4, Capacity: 14, Taken: 10, Held: 10, MinParty: 1, MaxParty: 10}
	if got := slotCheck(crowded, 1, 1); got == nil || !strings.Contains(got.Body, `"slot_full"`) {
		t.Errorf("holds at the share not refused: %+v", got)
	}
}

func TestSlotCheckHoldShareAtSmallCapacity(t *testing.T) {
	for _, c := range []struct {
		name         string
		held, places int
		wantSlotFull bool
	}{
		{"3 of 8 held", 3, 1, false},
		{"4 of 8 held", 4, 1, true},
		{"nothing held, whole 8", 0, 8, false},
	} {
		sale := slotSale{Open: true, Left: 8, Capacity: 8, Held: c.held, MinParty: 1, MaxParty: 10}
		got := slotCheck(sale, c.places, c.places)
		if full := got != nil && strings.Contains(got.Body, `"slot_full"`); full != c.wantSlotFull {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	if holdShare(1) != 1 || holdShare(8) != 4 || holdShare(40) != 20 {
		t.Error("holdShare")
	}
}

func slotQuote(t *testing.T, h *payHost, fields map[string]any) (int, map[string]any) {
	t.Helper()
	body := map[string]any{"event": "e1", "slot": 3, "items": items(5, 2, 6, 1)}
	for k, v := range fields {
		body[k] = v
	}
	return postJSON(t, "/quote", "application/json", jsonText(body), "")
}

func TestSlotQuoteUsesDatabasePrices(t *testing.T) {
	h := slotPayHost(t)
	code, m := slotQuote(t, h, nil)
	q, _ := m["quote"].(map[string]any)
	// 2 x 10.00 + 1 x 30.00, fee 0.30; places 2 + 4
	if code != 200 || q["subtotal_cents"] != float64(5000) || q["total_cents"] != float64(5030) ||
		m["places"] != float64(6) || m["places_left"] != float64(8) {
		t.Fatalf("%d %v", code, m)
	}
	if d, _ := m["display"].(map[string]any); d["total"] != "50.30 USD" {
		t.Errorf("display %v", d)
	}
	if len(h.with("INSERT")) != 0 {
		t.Error("a quote wrote")
	}
	// the body has no price key: a client price is an unknown member
	if code, _ := slotQuote(t, h, map[string]any{"price": 1}); code != 400 {
		t.Errorf("price member: %d", code)
	}
}

func TestSlotQuoteRefusals(t *testing.T) {
	h := slotPayHost(t)
	for _, c := range []struct {
		name   string
		fields map[string]any
		sale   string
		code   int
		err    string
	}{
		{"seated type", map[string]any{"items": items(8, 1)}, openSale, 422, ""},
		{"off sale type", map[string]any{"items": items(9, 1)}, openSale, 422, ""},
		{"party above max", map[string]any{"items": items(5, 7)}, openSale, 409, "party"},
		{"more places than left", map[string]any{"items": items(6, 3)}, openSale, 409, "slot_full"},
		{"closed time", nil, `{"open":false,"left":8,"capacity":10,"taken":2,"min_party":1,"max_party":6,"types":[]}`, 409, "slot_closed"},
		{"time of another entry", nil, `null`, 409, "slot_closed"},
	} {
		h.sale = c.sale
		code, m := slotQuote(t, h, c.fields)
		if code != c.code || (c.err != "" && m["error"] != c.err) {
			t.Errorf("%s: %d %v", c.name, code, m)
		}
	}
}

func TestSlotQuoteAllowsAPartyBeyondTen(t *testing.T) {
	h := slotPayHost(t)
	h.sale = `{"open":true,"left":40,"capacity":40,"taken":0,"min_party":1,"max_party":30,"types":[]}`
	code, m := slotQuote(t, h, map[string]any{"items": items(5, 25)})
	if code != 200 || m["places"] != float64(25) {
		t.Errorf("%d %v", code, m)
	}
	if code, _ := postQuote(t, h, map[string]any{"slot": 0, "items": items(5, 25)}); code != 422 {
		t.Errorf("a plain cart keeps its cap of 10: %d", code)
	}
}

func slotCheckoutFields(fields map[string]any) map[string]any {
	out := map[string]any{"slot": 3, "items": items(5, 2)}
	for k, v := range fields {
		out[k] = v
	}
	return out
}

func TestSlotCheckoutHoldsThePlacesAndRedirects(t *testing.T) {
	h := slotPayHost(t)
	code, m := h.checkout(t, slotCheckoutFields(map[string]any{"items": items(5, 2, 6, 1)}))
	if code != 200 || m["redirect"] != "https://checkout.stripe.com/c/pay/cs_test_1" {
		t.Fatalf("%d %v", code, m)
	}
	holds := h.with("INSERT INTO orders")
	if len(holds) != 1 || len(holds[0].args) != 19 {
		t.Fatalf("hold statements %+v", holds)
	}
	ar := holds[0].args
	if !same(ar[0], "e1") || !same(ar[16], 3) || !same(ar[17], 180) || !same(ar[13], "stripe") || !same(ar[12], 5030) {
		t.Errorf("hold args %v", ar)
	}
	if ar[15] != "" {
		t.Errorf("a slot cart carries a seat hold code: %v", ar[15])
	}
	if !strings.Contains(holds[0].sql, "UPDATE slots SET taken") || strings.Contains(holds[0].sql, "UPDATE ticket_types") {
		t.Error("not the slot hold statement")
	}
	if len(h.fetches) != 1 || len(h.with("UPDATE orders SET provider_ref")) != 1 {
		t.Errorf("payment not opened once: %+v", h.fetches)
	}
}

func TestSlotCheckoutHoldRefusals(t *testing.T) {
	for _, c := range []struct{ name, hold, want string }{
		{"full", `{"order_id":null,"full":[],"changed":[],"coupon_gone":false,"slot_full":true}`, "slot_full"},
		{"closed", `{"order_id":null,"full":[],"changed":[],"coupon_gone":false,"slot_closed":true}`, "slot_closed"},
		{"party", `{"order_id":null,"full":[],"changed":[],"coupon_gone":false,"party":true}`, "party"},
	} {
		h := slotPayHost(t)
		h.hold = c.hold
		code, m := h.checkout(t, slotCheckoutFields(nil))
		if code != 409 || m["error"] != c.want {
			t.Errorf("%s: %d %v", c.name, code, m)
		}
		if len(h.fetches) != 0 {
			t.Errorf("%s: a provider was called", c.name)
		}
	}
}

func TestSlotCheckoutRefusesWhenTheEventIsBusy(t *testing.T) {
	h := slotPayHost(t)
	h.counts = `{"by_email":0,"hour":200,"waiting":0,"pending_by_email":0}`
	code, m := h.checkout(t, slotCheckoutFields(nil))
	if code != 429 || m["error"] != "busy" || m["message"] != busyText {
		t.Errorf("%d %v", code, m)
	}
	if len(h.with("INSERT INTO orders")) != 0 || len(h.fetches) != 0 {
		t.Error("a busy refusal held places or called a provider")
	}
}

func TestSlotCheckoutRefusesTooManyOpenHolds(t *testing.T) {
	h := slotPayHost(t)
	h.counts = `{"by_email":0,"hour":0,"waiting":0,"pending_by_email":2}`
	code, m := h.checkout(t, slotCheckoutFields(nil))
	if code != 429 || m["error"] != "holds" || m["message"] != holdsText {
		t.Errorf("%d %v", code, m)
	}
	if len(h.with("INSERT INTO orders")) != 0 {
		t.Error("a refused cart was held")
	}
}

// A crafted POST for a time that is full never reaches the database write.
func TestSlotCheckoutRefusesAFullTimeBeforeHolding(t *testing.T) {
	h := slotPayHost(t)
	h.sale = `{"open":true,"left":1,"capacity":10,"taken":9,"min_party":1,"max_party":6,"types":[]}`
	if code, m := h.checkout(t, slotCheckoutFields(nil)); code != 409 || m["error"] != "slot_full" {
		t.Fatalf("%d %v", code, m)
	}
	if len(h.with("INSERT INTO orders")) != 0 {
		t.Error("held a full time")
	}
}

func TestSlotCheckoutRefusals(t *testing.T) {
	h := slotPayHost(t)
	for _, c := range []struct {
		name   string
		fields map[string]any
	}{
		{"seat hold token", map[string]any{"hold": "anything"}},
		{"seated type", map[string]any{"items": items(8, 1)}},
		{"all free", map[string]any{"items": items(5, 2), "coupon": ""}},
		{"bad provider", map[string]any{"provider": "cash"}},
	} {
		types := slotTypes
		if c.name == "all free" {
			h.types = strings.ReplaceAll(slotTypes, `"price_cents":1000,"seats_each":1`, `"price_cents":0,"seats_each":1`)
		}
		code, _ := h.checkout(t, slotCheckoutFields(c.fields))
		h.types = types
		if code != 422 {
			t.Errorf("%s: %d", c.name, code)
		}
	}
	if len(h.with("INSERT INTO orders")) != 0 {
		t.Error("a refused cart was held")
	}
}

func TestSlotCheckoutReleasesTheHoldWhenPaymentCannotStart(t *testing.T) {
	h := slotPayHost(t)
	h.answers["POST https://api.stripe.com/v1/checkout/sessions"] = [2]string{"500", `{}`}
	if code, _ := h.checkout(t, slotCheckoutFields(nil)); code != 503 || len(h.with("WITH o AS (UPDATE orders SET status = $2")) != 1 {
		t.Fatalf("%d", code)
	}
}

func TestSlotCheckoutCouponCoveringEverythingCompletes(t *testing.T) {
	h := slotPayHost(t)
	h.coupon = `{"id":4,"code":"FREE100","kind":"percent","value":100,"event_id":"","type_id":0}`
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	code, m := h.checkout(t, slotCheckoutFields(map[string]any{"coupon": "FREE100"}))
	if tickets, _ := m["tickets"].([]any); code != 200 || len(tickets) != 2 || len(h.fetches) != 0 {
		t.Fatalf("%d %v", code, m)
	}
	if ar := h.with("INSERT INTO orders")[0].args; !same(ar[12], 0) || !same(ar[13], "none") {
		t.Errorf("hold args %v", ar)
	}
}

// rsvpSlotHost is rsvpHost for a scheduled entry with an open time (slot 3).
func rsvpSlotHost(t *testing.T) *rsvpHost {
	t.Helper()
	h := newRSVPHost(t)
	h.types = `[{"id":5,"event_id":"e1","name":"Free","capacity":0,"taken":0,"waitlist":false,"on_sale":true,"position":0,"price_cents":0,"seats_each":2,"whole_slot":false},
{"id":6,"event_id":"e1","name":"Paid","capacity":0,"taken":0,"waitlist":false,"on_sale":true,"position":1,"price_cents":900,"seats_each":1,"whole_slot":false}]`
	h.sched, h.sale = `true`, openSale
	return h
}

func TestSlotRSVPHoldsWithProviderNoneAndCompletes(t *testing.T) {
	h := rsvpSlotHost(t)
	code, body := rsvpJSON(t, h, map[string]any{"slot": 3, "items": items(5, 2)})
	tickets, _ := body["tickets"].([]any)
	if code != 200 || body["ok"] != true || len(tickets) != 2 || !strings.HasPrefix(tickets[0].(string), "/p/event-tickets/ticket/") {
		t.Fatalf("%d %v", code, body)
	}
	holds := h.wrote("INSERT INTO orders")
	if len(holds) != 1 || len(holds[0].args) != 19 {
		t.Fatalf("holds %+v", holds)
	}
	if ar := holds[0].args; !same(ar[13], "none") || !same(ar[12], 0) || !same(ar[16], 3) || !same(ar[17], 180) || !same(ar[18], 5) {
		t.Errorf("hold args %v", ar)
	}
	if len(h.wrote("total_cents = 0 RETURNING")) != 1 {
		t.Error("the booking was not completed once")
	}
	if len(h.wrote("UPDATE ticket_types")) != 0 || len(h.wrote("reserve")) != 0 {
		t.Error("the plain reservation path ran")
	}
}

func TestSlotRSVPRefusals(t *testing.T) {
	h := rsvpSlotHost(t)
	for _, c := range []struct {
		name   string
		fields map[string]any
		code   int
		err    string
	}{
		{"priced line", map[string]any{"items": items(6, 1)}, 422, ""},
		{"waitlist with a time", map[string]any{"items": nil, "waitlist_type": 5}, 422, ""},
		{"more places than left", map[string]any{"items": items(5, 5)}, 409, "slot_full"},
	} {
		fields := map[string]any{"slot": 3}
		for k, v := range c.fields {
			fields[k] = v
		}
		code, body := rsvpJSON(t, h, fields)
		if code != c.code || (c.err != "" && body["error"] != c.err) {
			t.Errorf("%s: %d %v", c.name, code, body)
		}
	}
	h2 := rsvpSlotHost(t)
	h2.hold = `{"order_id":null,"full":[],"changed":[],"coupon_gone":false,"slot_full":true}`
	if code, body := rsvpJSON(t, h2, map[string]any{"slot": 3, "items": items(5, 1)}); code != 409 || body["error"] != "slot_full" {
		t.Errorf("full at hold time: %d %v", code, body)
	}
	if len(h2.wrote("total_cents = 0 RETURNING")) != 0 {
		t.Error("a refused hold was completed")
	}
}

// A free recurring entry: the per-email cap counts the bookings of this time,
// not every time the entry ever ran.
func TestSlotRSVPCapIsPerTime(t *testing.T) {
	h := rsvpSlotHost(t)
	h.counts = `{"by_email":9,"hour":0,"waiting":0}` // four other times already booked, and more
	if code, body := rsvpJSON(t, h, map[string]any{"slot": 3, "items": items(5, 1)}); code != 200 {
		t.Errorf("a returning guest on a new time: %d %v", code, body)
	}
	h2 := rsvpSlotHost(t)
	h2.booked = `3`
	if code, _ := rsvpJSON(t, h2, map[string]any{"slot": 3, "items": items(5, 1)}); code != 429 {
		t.Errorf("fourth booking of one time: %d", code)
	}
}

// Real Postgres: one address booking four different times of one entry stays
// under the cap; the same time counts every order.
func TestPGSlotBookingsAreCountedPerTime(t *testing.T) {
	d := needPG(t)
	f := slotFixture(t, d, 30, typeSpec{"free", 0, 1, false})
	var first int64
	for i := 0; i < 4; i++ {
		slot := f.newSlot(t, 30, 3+i)
		if i == 0 {
			first = slot
		}
		c := f.cart(slot, fmt.Sprintf("t%d", i), "none", item{"free", 1})
		c.Buyer.Email = "same@example.org"
		res, err := holdSlot(c)
		if err != nil || res.OrderID == nil {
			t.Fatalf("hold %d: %+v %v", i, res, err)
		}
		if ok, err := completeFree(*res.OrderID); err != nil || !ok {
			t.Fatalf("complete %d: %v %v", i, ok, err)
		}
		if n, err := countSlotBookings(slot, "Same@example.org"); err != nil || n != 1 {
			t.Errorf("time %d: %d %v, want 1", i, n, err)
		}
	}
	if n, err := countSlotBookings(first, "same@example.org"); err != nil || n != 1 {
		t.Errorf("first time: %d %v", n, err)
	}
}

// The last places sit in a hold that lapsed: both routes give them back
// before the cart is judged against the places left.
const fullSale = `{"open":true,"left":0,"capacity":10,"taken":10,"min_party":1,"max_party":6,"types":[]}`

func TestSlotRSVPReleasesLapsedHoldsFirst(t *testing.T) {
	h := rsvpSlotHost(t)
	h.sale, h.saleAfter = fullSale, openSale
	if code, body := rsvpJSON(t, h, map[string]any{"slot": 3, "items": items(5, 1)}); code != 200 {
		t.Errorf("%d %v", code, body)
	}
}

func TestSlotCheckoutReleasesLapsedHoldsFirst(t *testing.T) {
	h := slotPayHost(t)
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	h.sale, h.saleAfter = fullSale, openSale
	if code, m := h.checkout(t, slotCheckoutFields(nil)); code == 409 {
		t.Errorf("refused as full before the lapsed holds were released: %d %v", code, m)
	}
}

func TestSlotCheckoutClaimsTheConnectionBeforeHolding(t *testing.T) {
	h := slotPayHost(t)
	h.addr, h.net = "addr-1", "net-1"
	if code, m := h.checkout(t, slotCheckoutFields(nil)); code != 200 {
		t.Fatalf("%d %v", code, m)
	}
	claims := h.with("INSERT INTO hold_clients")
	if len(claims) != 2 || !same(claims[0].args[0], "addr") || !same(claims[1].args[0], "net") {
		t.Fatalf("claims %+v", claims)
	}
	for _, c := range claims {
		if !same(c.args[3], 2) || !same(c.args[4], 5) {
			t.Errorf("claim args %v, want 2 places and 5 minutes", c.args)
		}
	}
	var order []string
	for _, c := range h.calls {
		switch {
		case strings.Contains(c.sql, "INSERT INTO hold_clients"):
			order = append(order, "claim")
		case strings.Contains(c.sql, "INSERT INTO orders"):
			order = append(order, "hold")
		}
	}
	if strings.Join(order, ",") != "claim,claim,hold" {
		t.Errorf("order of statements: %v", order)
	}
}

func TestSlotCheckoutRefusesAConnectionOverItsLimit(t *testing.T) {
	h := slotPayHost(t)
	h.addr, h.net, h.claim = "addr-1", "net-1", 0
	code, m := h.checkout(t, slotCheckoutFields(nil))
	if code != 429 || m["error"] != "client_holds" || m["message"] != clientHoldsText {
		t.Fatalf("%d %v", code, m)
	}
	if len(h.with("INSERT INTO orders")) != 0 || len(h.fetches) != 0 {
		t.Error("a refused connection held places or called a provider")
	}
}

func TestSlotCheckoutGivesTheClaimBackWhenTheTimeIsFull(t *testing.T) {
	h := slotPayHost(t)
	h.addr, h.net = "addr-1", "net-1"
	h.hold = `{"order_id":null,"full":[],"changed":[],"coupon_gone":false,"slot_full":true}`
	if code, m := h.checkout(t, slotCheckoutFields(nil)); code != 409 || m["error"] != "slot_full" {
		t.Fatalf("%d %v", code, m)
	}
	if n := len(h.with("UPDATE hold_clients")); n != 2 {
		t.Errorf("%d claims given back, want 2", n)
	}
}

func TestSlotCheckoutWithoutKeysClaimsTheCoarseLimits(t *testing.T) {
	h := slotPayHost(t)
	if code, m := h.checkout(t, slotCheckoutFields(nil)); code != 200 {
		t.Fatalf("%d %v", code, m)
	}
	claims := h.with("INSERT INTO hold_clients")
	if len(claims) != 2 {
		t.Fatalf("%d claims, want 2", len(claims))
	}
	for i, holds := range []int{2, 12} {
		if c := claims[i]; !same(c.args[0], "net") || !same(c.args[5], holds) || !same(c.args[6], coarsePlaces) {
			t.Errorf("claim %d args %v, want kind net, %d holds, no places limit", i, c.args, holds)
		}
	}
	var order []string
	for _, c := range h.calls {
		switch {
		case strings.Contains(c.sql, "INSERT INTO hold_clients"):
			order = append(order, "claim")
		case strings.Contains(c.sql, "INSERT INTO orders"):
			order = append(order, "hold")
		}
	}
	if strings.Join(order, ",") != "claim,claim,hold" {
		t.Errorf("order of statements: %v", order)
	}
}

func TestSlotCheckoutWithoutKeysOverTheCapIsBusy(t *testing.T) {
	h := slotPayHost(t)
	h.claim = 0
	code, m := h.checkout(t, slotCheckoutFields(nil))
	if code != 429 || m["error"] != "busy" || m["message"] != busyText {
		t.Fatalf("%d %v", code, m)
	}
	if len(h.with("INSERT INTO orders")) != 0 || len(h.fetches) != 0 {
		t.Error("a refused checkout held places or called a provider")
	}
}

func TestSlotCheckoutCoarseClaimGivenBackWhenFull(t *testing.T) {
	h := slotPayHost(t)
	h.hold = `{"order_id":null,"full":[],"changed":[],"coupon_gone":false,"slot_full":true}`
	if code, m := h.checkout(t, slotCheckoutFields(nil)); code != 409 || m["error"] != "slot_full" {
		t.Fatalf("%d %v", code, m)
	}
	if n := len(h.with("UPDATE hold_clients")); n != 2 {
		t.Errorf("%d claims given back, want 2", n)
	}
}

func TestCheckoutPlainEventClaimsTheConnectionBeforeHolding(t *testing.T) {
	h := newPayHost(t)
	h.addr, h.net = "addr-1", "net-1"
	if code, m := h.checkout(t, map[string]any{"items": items(5, 2, 6, 1)}); code != 200 {
		t.Fatalf("%d %v", code, m)
	}
	claims := h.with("INSERT INTO hold_clients")
	if len(claims) != 2 || !same(claims[0].args[0], "addr") || !same(claims[1].args[0], "net") {
		t.Fatalf("claims %+v", claims)
	}
	for _, c := range claims {
		if !same(c.args[3], 3) {
			t.Errorf("claim args %v, want 3 places", c.args)
		}
	}
	var order []string
	for _, c := range h.calls {
		switch {
		case strings.Contains(c.sql, "INSERT INTO hold_clients"):
			order = append(order, "claim")
		case strings.Contains(c.sql, "INSERT INTO orders"):
			order = append(order, "hold")
		}
	}
	if strings.Join(order, ",") != "claim,claim,hold" {
		t.Errorf("order of statements: %v", order)
	}
}

func TestCheckoutPlainEventRefusesAConnectionOverItsLimit(t *testing.T) {
	h := newPayHost(t)
	h.addr, h.net, h.claim = "addr-1", "net-1", 0
	code, m := h.checkout(t, nil)
	if code != 429 || m["error"] != "client_holds" || m["message"] != clientHoldsText {
		t.Fatalf("%d %v", code, m)
	}
	if len(h.with("INSERT INTO orders")) != 0 || len(h.fetches) != 0 {
		t.Error("a refused connection held places or called a provider")
	}
}

func TestCheckoutPlainEventGivesTheClaimBackWhenSoldOut(t *testing.T) {
	h := newPayHost(t)
	h.addr, h.net = "addr-1", "net-1"
	h.hold = `{"order_id":null,"full":[5],"changed":[],"coupon_gone":false}`
	if code, m := h.checkout(t, nil); code != 409 || m["error"] != "sold out" {
		t.Fatalf("%d %v", code, m)
	}
	if n := len(h.with("UPDATE hold_clients")); n != 2 {
		t.Errorf("%d claims given back, want 2", n)
	}
}

// Without client.key a plain event degrades like a time: the site-wide coarse limit.
func TestCheckoutPlainEventWithoutKeysClaimsTheSiteLimit(t *testing.T) {
	h := newPayHost(t)
	if code, m := h.checkout(t, nil); code != 200 {
		t.Fatalf("%d %v", code, m)
	}
	claims := h.with("INSERT INTO hold_clients")
	if len(claims) != 1 {
		t.Fatalf("%d claims, want 1", len(claims))
	}
	if c := claims[0]; !same(c.args[0], "net") || !same(c.args[5], 12) || !same(c.args[6], coarsePlaces) {
		t.Errorf("claim args %v, want kind net, 12 holds, no places limit", c.args)
	}
	h = newPayHost(t)
	h.claim = 0
	code, m := h.checkout(t, nil)
	if code != 429 || m["error"] != "busy" || m["message"] != busyText {
		t.Fatalf("%d %v", code, m)
	}
	if len(h.with("INSERT INTO orders")) != 0 || len(h.fetches) != 0 {
		t.Error("a refused checkout held places or called a provider")
	}
}
