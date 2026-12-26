package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var ratesQuery = map[string]string{"checkin": "2027-06-19", "checkout": "2027-06-22", "adults": "2", "children": "0", "room": "r1"}

func ratesPage(t *testing.T, h *flowHostT, extra map[string]string) sdk.PageContext {
	t.Helper()
	q := map[string]string{}
	for k, v := range ratesQuery {
		q[k] = v
	}
	for k, v := range extra {
		q[k] = v
	}
	out, err := pageFilter(sdk.PageContext{Path: pathBook, Query: q, Blocks: []sdk.Block{{ID: "ph", Type: placeholderType}}})
	if err != nil || len(out.Blocks) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	return out
}

func TestRatesContentPolicies(t *testing.T) {
	h := flowHost(t)
	out := ratesPage(t, h, map[string]string{"rate": "saver"})
	b := out.Blocks[0]
	if b.Type != "stay_rates" || b.ID != "ph" {
		t.Fatalf("block = %+v", b)
	}
	c := b.Content
	plans := c["plans"].([]map[string]any)
	if len(plans) != 2 || c["room_name"] != "Double" || c["back_href"] != "/book?adults=2&checkin=2027-06-19&checkout=2027-06-22&children=0&rate=saver" {
		t.Fatalf("content = %+v", c)
	}
	flex, saver := plans[0], plans[1]
	if flex["key"] != "flex" || flex["price"] != "EUR 300" || flex["policy"] != "Free cancellation until 5 Jun." ||
		flex["pay_text"] != "Pay EUR 300 now." || flex["checked"] != false {
		t.Errorf("flex = %+v", flex)
	}
	if saver["key"] != "saver" || saver["price"] != "EUR 240" || saver["policy"] != "Paid now. No refund if you cancel." || saver["checked"] != true {
		t.Errorf("saver = %+v", saver)
	}
	if c["checkin"] != "2027-06-19" || c["room"] != "r1" || c["adults"] != "2" || c["problem"] != nil || c["ft"] == "" {
		t.Errorf("hidden = %+v", c)
	}
	if n := len(h.statements("room_types")); n != 1 {
		t.Errorf("%d availability reads, want 1", n)
	}
}

// With the owner's pay at hotel switch on, a refundable plan says guests may
// pay either way (the details step offers both buttons); a non-refundable plan
// keeps its pay now text.
func TestRatesPayNowOrAtHotelText(t *testing.T) {
	h := flowHost(t)
	h.settings = `{"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12","allow_pay_at_hotel":true}`
	plans := ratesPage(t, h, nil).Blocks[0].Content["plans"].([]map[string]any)
	if plans[0]["pay_text"] != "Pay now or at the hotel." || plans[1]["pay_text"] != "Pay EUR 240 now." {
		t.Errorf("plans = %+v", plans)
	}
}

func TestRatesDepositAndHotelText(t *testing.T) {
	h := flowHost(t)
	h.plans = `[{"id":1,"code":"flex","name":"Flex","payment_mode":"deposit","deposit_percent":30,"cancel_days_before":14},
{"id":2,"code":"saver","name":"Saver","payment_mode":"pay_at_hotel","deposit_percent":0,"cancel_days_before":null}]`
	plans := ratesPage(t, h, nil).Blocks[0].Content["plans"].([]map[string]any)
	if plans[0]["pay_text"] != "Pay EUR 90 now, EUR 210 at the hotel." || plans[1]["pay_text"] != "Pay at the hotel." || plans[1]["policy"] != "No refund if you cancel." {
		t.Errorf("plans = %+v", plans)
	}
	if plans[0]["checked"] != false || plans[1]["checked"] != false {
		t.Error("a plan is preselected without a rate")
	}
}

func TestRatesExtraFull(t *testing.T) {
	h := flowHost(t)
	h.extras = `[{"id":3,"code":"parking","name":"Parking","unit":"night","price_cents":1800,"cap_per_night":5,"left":4},
{"id":4,"code":"cot","name":"Cot","unit":"stay","price_cents":0,"cap_per_night":1,"left":0},
{"id":5,"code":"late","name":"Late check-out","unit":"stay","price_cents":2050,"cap_per_night":null,"left":-1}]`
	ex := ratesPage(t, h, nil).Blocks[0].Content["extras"].([]map[string]any)
	if len(ex) != 3 || ex[0]["label"] != "Parking, EUR 18 a night (4 left)" || ex[0]["disabled"] != false ||
		ex[1]["label"] != "Cot, EUR 0 (sold out)" || ex[1]["disabled"] != true || ex[2]["label"] != "Late check-out, EUR 20.50" || ex[2]["id"] != "5" {
		t.Errorf("extras = %+v", ex)
	}
	html := renderSection(t, "stay_rates", ratesPage(t, h, nil).Blocks[0].Content)
	if !strings.Contains(html, `name="extra" value="4" disabled`) || !strings.Contains(html, `name="extra" value="3">`) {
		t.Errorf("html = %s", html)
	}
}

func TestRatesTakenNotice(t *testing.T) {
	h := flowHost(t)
	c := ratesPage(t, h, map[string]string{"step": stepTaken}).Blocks[0].Content
	if p, _ := c["problem"].(string); !strings.Contains(p, "Someone just booked the last one") {
		t.Errorf("problem = %v", c["problem"])
	}
	c = ratesPage(t, h, map[string]string{"step": stepExtraFull}).Blocks[0].Content
	if p, _ := c["problem"].(string); !strings.Contains(p, "That extra just sold out") {
		t.Errorf("problem = %v", c["problem"])
	}
	if !strings.Contains(renderSection(t, "stay_rates", c), `role="alert"`) {
		t.Error("problem is not shown")
	}
	c = ratesPage(t, h, map[string]string{"step": stepTryAgain}).Blocks[0].Content
	if p, _ := c["problem"].(string); !strings.Contains(p, "try again in a moment") {
		t.Errorf("problem = %v", c["problem"])
	}
	if !strings.Contains(renderSection(t, "stay_rates", c), `role="alert"`) {
		t.Error("the try again notice is not shown")
	}
}

func TestRatesNothingOfferedAndUnknownRoom(t *testing.T) {
	h := flowHost(t)
	h.avail = strings.Replace(twoPlanCell, `"free_units":[11,12]`, `"free_units":[]`, 1)
	b := ratesPage(t, h, nil).Blocks[0]
	if b.Type != "stay_notice" || b.Content["title"] != "No rooms available" {
		t.Errorf("sold out: %+v", b)
	}
	b = ratesPage(t, h, map[string]string{"room": "r9x"}).Blocks[0]
	if b.Type != "stay_notice" || b.Content["title"] != "This link does not work" {
		t.Errorf("unknown room: %+v", b)
	}
}

// Nothing in the form is a price, an offer or an extra the guest could edit.
func TestRatesFormHasNoPrices(t *testing.T) {
	h := flowHost(t)
	h.extras = `[{"id":3,"code":"parking","name":"Parking","unit":"night","price_cents":1800,"cap_per_night":5,"left":4}]`
	html := renderSection(t, "stay_rates", ratesPage(t, h, map[string]string{"rate": "flex"}).Blocks[0].Content)
	if !strings.Contains(html, `method="post" action="`+routePrefix+routeHold+`"`) {
		t.Errorf("form target: %s", html)
	}
	var hidden []string
	for _, part := range strings.Split(html, `<input type="hidden" name="`)[1:] {
		hidden = append(hidden, part[:strings.IndexByte(part, '"')])
	}
	if strings.Join(hidden, ",") != "checkin,checkout,adults,children,room,ft" {
		t.Errorf("hidden fields = %v", hidden)
	}
	for _, want := range []string{`name="website" tabindex="-1" autocomplete="off"`, `value="flex" required checked`, `value="saver" required>`, "<button type=\"submit\">Continue</button>"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(html, "<script") || strings.Contains(html, "<textarea") {
		t.Error("banned markup")
	}
}

func TestShortMoney(t *testing.T) {
	for _, c := range []struct {
		cents int64
		cur   string
		want  string
	}{{46200, "EUR", "EUR 462"}, {2050, "eur", "EUR 20.50"}, {0, "EUR", "EUR 0"}, {1200, "JPY", "JPY 1200"}, {1500, "KWD", "KWD 1.500"}} {
		if got := shortMoney(c.cents, c.cur); got != c.want {
			t.Errorf("shortMoney(%d, %s) = %q, want %q", c.cents, c.cur, got, c.want)
		}
	}
}

// keylessPlans: flex is a card plan, saver pays at the hotel.
const keylessPlans = `[{"id":1,"code":"flex","name":"Flex","payment_mode":"full","deposit_percent":0,"cancel_days_before":14},
{"id":2,"code":"saver","name":"Saver","payment_mode":"pay_at_hotel","deposit_percent":0,"cancel_days_before":null}]`

func TestRatesKeylessHidesCardPlans(t *testing.T) {
	h := flowHost(t)
	h.settings = keylessSettings
	h.plans = keylessPlans
	hotelPlanAnswer(h.fakeHost, "true")
	plans := ratesPage(t, h, nil).Blocks[0].Content["plans"].([]map[string]any)
	if len(plans) != 1 || plans[0]["key"] != "saver" {
		t.Errorf("plans = %+v", plans)
	}
	h.plans = strings.ReplaceAll(keylessPlans, "pay_at_hotel", "full")
	if b := ratesPage(t, h, nil).Blocks[0]; b.Type != "stay_notice" || b.Content["title"] != "No rooms available" {
		t.Errorf("only card plans: %+v", b)
	}
}

func TestRatesWithKeysShowsCardPlans(t *testing.T) {
	h := flowHost(t)
	h.plans = keylessPlans
	plans := ratesPage(t, h, nil).Blocks[0].Content["plans"].([]map[string]any)
	if len(plans) != 2 {
		t.Errorf("plans = %+v", plans)
	}
}

func TestRatesSingleRatePreselected(t *testing.T) {
	h := flowHost(t)
	h.plans = `[{"id":1,"code":"flex","name":"Flex","payment_mode":"full","deposit_percent":0,"cancel_days_before":14}]`
	c := ratesPage(t, h, nil).Blocks[0].Content
	plans, _ := c["plans"].([]map[string]any)
	if len(plans) != 1 || plans[0]["checked"] != true {
		t.Fatalf("plans = %v", c["plans"])
	}
	if html := renderSection(t, "stay_rates", c); !strings.Contains(html, `value="flex" required checked`) {
		t.Errorf("html = %s", html)
	}
}

func TestRatesNoRateNotice(t *testing.T) {
	h := flowHost(t)
	c := ratesPage(t, h, map[string]string{"step": stepNoRate}).Blocks[0].Content
	if p, _ := c["problem"].(string); p != "Choose a rate to continue." {
		t.Errorf("problem = %v", c["problem"])
	}
	html := renderSection(t, "stay_rates", c)
	for _, want := range []string{`role="alert"`, `id="sb-rates-problem"`, `aria-describedby="sb-rates-problem"`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %s: %s", want, html)
		}
	}
	html = renderSection(t, "stay_rates", ratesPage(t, h, nil).Blocks[0].Content)
	if strings.Contains(html, "aria-describedby") {
		t.Errorf("no problem, but html = %s", html)
	}
}

func TestRatesRuleStep(t *testing.T) {
	// 2027-06-19 is a Saturday: arrivals on Monday and Friday only.
	h := flowHost(t)
	h.avail = ruleCell(`"stay_kind":"entire_place"`, `{"first_night":"2027-06-01","last_night":"2027-06-30","arrival_days":17}`)
	b := ratesPage(t, h, map[string]string{"step": stepRule}).Blocks[0]
	if b.Type != "stay_notice" || b.Content["text"] != "This home takes arrivals on Monday and Friday." {
		t.Errorf("refused dates: %s %+v", b.Type, b.Content)
	}
	// The rule is gone (a plan of its own): the rates show with the sentence of the step.
	h.avail = ruleCell(`"stay_kind":"entire_place"`, `{"rate_plan_id":2,"first_night":"2027-06-01","last_night":"2027-06-30","arrival_days":17}`)
	b = ratesPage(t, h, map[string]string{"step": stepRule}).Blocks[0]
	if b.Type != "stay_rates" || b.Content["problem"] != "This home takes arrivals on Monday and Friday." || len(b.Content["plans"].([]map[string]any)) != 1 {
		t.Errorf("one plan refused: %s %+v", b.Type, b.Content)
	}
	// No rule to name: a generic line.
	h.avail = twoPlanCell
	if p := ratesPage(t, h, map[string]string{"step": stepRule}).Blocks[0].Content["problem"]; p != "Those dates no longer work. Please choose again." {
		t.Errorf("problem = %v", p)
	}
}

const homesList = `{"items":[
{"id":"r1","slug":"larch-cabin","name":"Larch Cabin","status":"published","attributes":{"stay_kind":"entire_place","max_adults":2,"max_children":1}},
{"id":"r2","slug":"pine-house","name":"Pine House","status":"published","attributes":{"stay_kind":"entire_place","max_adults":2,"max_children":1}}],"next_cursor":null}`

// homeHost is flowHost whose room entries are whole homes.
func homeHost(t *testing.T) *flowHostT {
	h := flowHost(t)
	get := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return get(fn, a)
		}
		return homesList, nil
	}
	return h
}

func TestHomeWordingOnResultsAndRates(t *testing.T) {
	h := homeHost(t)
	out := ratesPage(t, h, map[string]string{"room": ""})
	c := out.Blocks[0].Content
	if c["title"] != "Choose your home" {
		t.Errorf("title = %v", c["title"])
	}
	html := renderSection(t, "stay_results", c)
	if !strings.Contains(html, ">Select this home<") || strings.Contains(html, "Select this room") {
		t.Errorf("results: %s", html)
	}
	h.avail = strings.Replace(twoPlanCell, `"name":"Double","max_adults":2`, `"name":"Double","max_adults":4`, 1)
	over := ratesPage(t, h, map[string]string{"room": "", "adults": "3"})
	if html := renderSection(t, "stay_results", over.Blocks[0].Content); !strings.Contains(html, "Too many guests for this home.") {
		t.Errorf("capacity: %s", html)
	}

	h.plans = `[{"id":1,"code":"flex","name":"Flex","payment_mode":"deposit","deposit_percent":30,"cancel_days_before":14,"balance_days_before":30},
{"id":2,"code":"saver","name":"Saver","payment_mode":"pay_at_hotel","deposit_percent":0,"cancel_days_before":null}]`
	c = ratesPage(t, h, nil).Blocks[0].Content
	plans := c["plans"].([]map[string]any)
	if plans[0]["pay_text"] != "Pay EUR 90 now, EUR 210 by 20 May." || plans[1]["pay_text"] != "Pay on arrival." {
		t.Errorf("plans = %+v", plans)
	}
	html = renderSection(t, "stay_rates", c)
	if !strings.Contains(html, ">Back to homes<") || strings.Contains(html, "hotel") {
		t.Errorf("rates: %s", html)
	}
}

// A hotel room keeps every 0.2.1 word (the golden pages are the byte check).
func TestHotelWordingOnResultsAndRates(t *testing.T) {
	h := flowHost(t)
	c := ratesPage(t, h, map[string]string{"room": ""}).Blocks[0].Content
	html := renderSection(t, "stay_results", c)
	if c["title"] != "Choose your room" || !strings.Contains(html, ">Select this room<") {
		t.Errorf("results: %v %s", c["title"], html)
	}
	if html := renderSection(t, "stay_rates", ratesPage(t, h, nil).Blocks[0].Content); !strings.Contains(html, ">Back to rooms<") {
		t.Errorf("rates: %s", html)
	}
}

func TestPlanCardHomeBalanceText(t *testing.T) {
	q := quoteResult{Total: 30000, Currency: "EUR", OK: true}
	st := stepState{Q: stayQuery{CheckIn: "2027-06-19", CheckOut: "2027-06-22"}}
	pl := ratePlan{Code: "dep", PayMode: "deposit", DepositPct: 30, BalanceDaysBefore: 30}
	if got := planCard(pl, q, st, false, kindHome, "2027-05-01")["pay_text"]; got != "Pay EUR 90 now, EUR 210 by 20 May." {
		t.Errorf("outside the window: %q", got)
	}
	if got := planCard(pl, q, st, false, kindHome, "2027-05-20")["pay_text"]; got != "Pay in full now (arrival within 30 days)." {
		t.Errorf("inside the window: %q", got)
	}
	if got := planCard(pl, q, st, false, "room", "2027-06-18")["pay_text"]; got != "Pay EUR 90 now, EUR 210 at the hotel." {
		t.Errorf("hotel: %q", got)
	}
}
