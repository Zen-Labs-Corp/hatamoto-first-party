package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const detailSecret = "11111111111111111111111111111111"

func testKeyBytes() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = 0xab
	}
	return key
}

func detailToken() string { return signCode(testKeyBytes(), kindBooking, detailSecret) }

// brief Screen 4: room + breakfast 462.00, parking 54.00, tax 46.91 included,
// city tax 6.00 at the hotel, total 516.00.
const screen4Booking = `{"id":4,"code":"AB-2345","secret":"11111111111111111111111111111111","status":"held","room_type_id":"r1",
"rate_plan_id":1,"rate_plan_name":"Flex","check_in":"2027-06-19","check_out":"2027-06-22","adults":2,"children":0,
"pay_mode":"full","currency":"EUR","total_cents":51600,"pay_now_cents":51600,"balance_cents":0,"city_tax_cents":600,
"cancel_deadline":"2027-06-05","hold_live":true,"hold_until":"2027-01-01T17:42:00Z",
"quote":{"ok":true,"lines":[{"label":"3 nights, breakfast","cents":46200,"kind":"room"},{"label":"Parking","cents":5400,"kind":"extra"},
{"label":"Tax","cents":4691,"kind":"tax_included"},{"label":"City tax","cents":600,"kind":"city_tax_hotel"}],
"room_total":46200,"tax":4691,"tax_included":true,"city_tax_hotel":600,"city_tax_online":0,"total":51600,"currency":"EUR","nights":3}}`

func detailsPage(t *testing.T, h *flowHostT, query map[string]string) sdk.PageContext {
	t.Helper()
	q := map[string]string{"t": detailToken()}
	for k, v := range query {
		q[k] = v
	}
	out, err := pageFilter(sdk.PageContext{Path: pathDetails, Query: q, Blocks: []sdk.Block{{ID: "ph", Type: placeholderType}}})
	if err != nil || len(out.Blocks) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	return out
}

func lineMap(c map[string]any) map[string]string {
	m := map[string]string{}
	for _, l := range c["lines"].([]map[string]string) {
		m[l["label"]] = l["amount"]
	}
	return m
}

func TestDetailsBreakdown(t *testing.T) {
	h := flowHost(t)
	h.booking = screen4Booking
	b := detailsPage(t, h, nil).Blocks[0]
	if b.Type != "stay_details" || b.ID != "ph" {
		t.Fatalf("block = %+v", b)
	}
	c := b.Content
	m := lineMap(c)
	for label, amount := range map[string]string{"3 nights, breakfast": "EUR 462.00", "Parking": "EUR 54.00",
		"Tax (included)": "EUR 46.91", "City tax, paid at the hotel": "EUR 6.00"} {
		if m[label] != amount {
			t.Errorf("%s = %q, want %q (lines %v)", label, m[label], amount, m)
		}
	}
	if c["total"] != "EUR 516.00" || c["pay_now_label"] != "Pay EUR 516 now" || c["step"] != "Step 3 of 3" ||
		c["held_until"] != "17:42" || c["stay"] != "Flex, 19 Jun to 22 Jun, 2 adults" || c["balance_text"] != nil || c["children_note"] != nil {
		t.Errorf("content = %+v", c)
	}
	html := renderSection(t, "stay_details", c)
	for _, want := range []string{"EUR 462.00", "<th>EUR 516.00</th>", "Pay EUR 516 now", "Your room is held until 17:42.",
		`name="terms" value="1" required`, `name="optin" value="1"`, "Card details go to Stripe. We never see them.",
		`method="post" action="` + routePrefix + routeDetails + `"`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
}

func TestDetailsDepositLabels(t *testing.T) {
	h := flowHost(t)
	h.booking = strings.NewReplacer(`"pay_mode":"full"`, `"pay_mode":"deposit"`, `"pay_now_cents":51600`, `"pay_now_cents":15500`,
		`"balance_cents":0`, `"balance_cents":36100`).Replace(screen4Booking)
	c := detailsPage(t, h, nil).Blocks[0].Content
	if c["pay_now_label"] != "Pay EUR 155 now" || c["balance_text"] != "Balance EUR 361 at the hotel" || c["total"] != "EUR 516.00" {
		t.Errorf("content = %+v", c)
	}
	if html := renderSection(t, "stay_details", c); !strings.Contains(html, "Balance EUR 361 at the hotel") {
		t.Errorf("html = %s", html)
	}
}

func TestDetailsCityTaxOnlineLabel(t *testing.T) {
	h := flowHost(t)
	h.booking = strings.NewReplacer(`"kind":"city_tax_hotel"`, `"kind":"city_tax_online"`, `"city_tax_hotel":600,"city_tax_online":0`, `"city_tax_hotel":0,"city_tax_online":600`).Replace(screen4Booking)
	m := lineMap(detailsPage(t, h, nil).Blocks[0].Content)
	if m["City tax"] != "EUR 6.00" || m["City tax, paid at the hotel"] != "" {
		t.Errorf("lines = %v", m)
	}
}

// D23: the pay at hotel button needs the owner switch and a pay at hotel or
// refundable plan; a pay at hotel plan has no card button.
func TestDetailsPayAtHotelVisibility(t *testing.T) {
	flexible := screen4Booking
	nonRefundable := strings.Replace(screen4Booking, `"cancel_deadline":"2027-06-05"`, `"cancel_deadline":null`, 1)
	hotelPlan := strings.NewReplacer(`"pay_mode":"full"`, `"pay_mode":"pay_at_hotel"`, `"pay_now_cents":51600`, `"pay_now_cents":0`,
		`"balance_cents":0`, `"balance_cents":51600`, `"cancel_deadline":"2027-06-05"`, `"cancel_deadline":null`).Replace(screen4Booking)
	cases := []struct {
		name, booking string
		allow         bool
		card, hotel   bool
	}{
		{"flexible, switch on", flexible, true, true, true},
		{"flexible, switch off", flexible, false, true, false},
		{"non-refundable, switch on", nonRefundable, true, true, false},
		{"pay at hotel plan, switch on", hotelPlan, true, false, true},
	}
	for _, c := range cases {
		h := flowHost(t)
		h.booking = c.booking
		h.settings = `{"stripe_secret_key":"sk_test_abcdefghij12","stripe_webhook_secret":"whsec_abcdefghij12","allow_pay_at_hotel":` + map[bool]string{true: "true", false: "false"}[c.allow] + `}`
		b := detailsPage(t, h, nil).Blocks[0]
		if b.Type != "stay_details" {
			t.Errorf("%s: %+v", c.name, b)
			continue
		}
		if b.Content["show_card"] != c.card || b.Content["show_hotel"] != c.hotel {
			t.Errorf("%s: card %v hotel %v", c.name, b.Content["show_card"], b.Content["show_hotel"])
		}
		html := renderSection(t, "stay_details", b.Content)
		if strings.Contains(html, `value="now"`) != c.card || strings.Contains(html, `value="hotel"`) != c.hotel {
			t.Errorf("%s: buttons in html: %s", c.name, html)
		}
	}
	// A pay at hotel plan with the switch off has no button at all: contact notice.
	h := flowHost(t)
	h.booking = hotelPlan
	if b := detailsPage(t, h, nil).Blocks[0]; b.Type != "stay_notice" {
		t.Errorf("no button: %+v", b)
	}
}

func TestDetailsChildrenNote(t *testing.T) {
	h := flowHost(t)
	h.booking = strings.Replace(screen4Booking, `"children":0`, `"children":1`, 1)
	c := detailsPage(t, h, nil).Blocks[0].Content
	if c["children_note"] != "Children under 4 stay free: tell us and we adjust it at check-in." {
		t.Errorf("note = %v", c["children_note"])
	}
}

func TestDetailsBadTokenNotFound(t *testing.T) {
	h := flowHost(t)
	h.booking = screen4Booking
	for name, tok := range map[string]string{
		"tampered": detailSecret + "." + strings.Repeat("0", 32),
		"garbage":  "nope",
		"ics kind": signCode(testKeyBytes(), kindICS, detailSecret),
	} {
		out, _ := pageFilter(sdk.PageContext{Path: pathDetails, Query: map[string]string{"t": tok}})
		if b := out.Blocks[0]; b.Type != "stay_notice" || b.Content["title"] != "Booking not found" && b.Content["title"] != "This link does not work" {
			t.Errorf("%s: %+v", name, b)
		}
	}
	// No token at all, or a booking the database does not know.
	out, _ := pageFilter(sdk.PageContext{Path: pathDetails})
	if b := out.Blocks[0]; b.Content["title"] != "This link does not work" {
		t.Errorf("no token: %+v", b)
	}
	h.booking = `null`
	if b := detailsPage(t, h, nil).Blocks[0]; b.Type != "stay_notice" || b.Content["title"] != "Booking not found" {
		t.Errorf("unknown booking: %+v", b)
	}
}

func TestDetailsLapsedHoldNotice(t *testing.T) {
	h := flowHost(t)
	h.booking = strings.Replace(screen4Booking, `"hold_live":true`, `"hold_live":false`, 1)
	b := detailsPage(t, h, nil).Blocks[0]
	if b.Type != "stay_notice" || b.Content["title"] != "Your room is no longer held" {
		t.Fatalf("block = %+v", b)
	}
	back, _ := b.Content["back"].(string)
	for _, want := range []string{"/book?", "room=r1", "rate=flex", "checkin=2027-06-19", "checkout=2027-06-22", "adults=2"} {
		if !strings.Contains(back, want) {
			t.Errorf("back link %q lacks %q", back, want)
		}
	}
	// An expired booking reads the same.
	h.booking = strings.NewReplacer(`"status":"held"`, `"status":"expired"`).Replace(screen4Booking)
	if b := detailsPage(t, h, nil).Blocks[0]; b.Content["title"] != "Your room is no longer held" {
		t.Errorf("expired: %+v", b)
	}
}

func TestDetailsOtherStatuses(t *testing.T) {
	h := flowHost(t)
	h.booking = strings.Replace(screen4Booking, `"status":"held"`, `"status":"confirmed"`, 1)
	b := detailsPage(t, h, nil).Blocks[0]
	if b.Type != "stay_notice" || !strings.HasPrefix(b.Content["back"].(string), "/book/confirmed?t=") || b.Content["back_label"] != "View your booking" {
		t.Errorf("confirmed: %+v", b)
	}
	if html := renderSection(t, "stay_notice", b.Content); !strings.Contains(html, ">View your booking</a>") {
		t.Errorf("html = %s", html)
	}
	h.booking = strings.Replace(screen4Booking, `"status":"held"`, `"status":"cancelled"`, 1)
	if b := detailsPage(t, h, nil).Blocks[0]; b.Content["title"] != "This booking was cancelled" {
		t.Errorf("cancelled: %+v", b)
	}
}

func TestDetailsNoHiddenPrices(t *testing.T) {
	h := flowHost(t)
	h.booking = screen4Booking
	html := renderSection(t, "stay_details", detailsPage(t, h, nil).Blocks[0].Content)
	var hidden []string
	for _, part := range strings.Split(html, `<input type="hidden" name="`)[1:] {
		hidden = append(hidden, part[:strings.IndexByte(part, '"')])
	}
	if strings.Join(hidden, ",") != "t" {
		t.Errorf("hidden fields = %v", hidden)
	}
	lower := strings.ToLower(html)
	for _, bad := range []string{`name="card`, `name="cvc`, `name="pan`, `name="number`, `name="total`, `name="price`, "<script", "<textarea", "formaction"} {
		if strings.Contains(lower, bad) {
			t.Errorf("html contains %q", bad)
		}
	}
	// The query cannot change a number: the stored snapshot is the price.
	c := detailsPage(t, h, map[string]string{"checkin": "2027-07-01", "checkout": "2027-07-02", "adults": "1", "room": "r2", "rate": "saver"}).Blocks[0].Content
	if c["total"] != "EUR 516.00" || c["stay"] != "Flex, 19 Jun to 22 Jun, 2 adults" {
		t.Errorf("content follows the query: %+v", c)
	}
}

func TestDetailsPayStepGoesToPay(t *testing.T) {
	h := flowHost(t)
	h.booking = screen4Booking
	if b := detailsPage(t, h, map[string]string{"step": "pay"}).Blocks[0]; b.Type == "stay_details" {
		t.Errorf("step=pay rendered the details form: %+v", b)
	}
}

func TestPayButtonsKeyless(t *testing.T) {
	var s flowSettings
	s.Base.AllowPayAtHotel = true
	card, hotel := payButtons(&bookingView{PayMode: "full", CancelDeadline: "2027-06-05"}, s)
	if card || hotel {
		t.Errorf("refundable full plan keyless: card %v hotel %v", card, hotel)
	}
	card, hotel = payButtons(&bookingView{PayMode: "pay_at_hotel"}, s)
	if card || !hotel {
		t.Errorf("hotel plan keyless: card %v hotel %v", card, hotel)
	}
}

func TestPayButtonsWithKeysUnchanged(t *testing.T) {
	s := flowSettings{StripeKey: "sk", StripeHook: "wh"}
	s.Base.AllowPayAtHotel = true
	if card, hotel := payButtons(&bookingView{PayMode: "full", CancelDeadline: "2027-06-05"}, s); !card || !hotel {
		t.Errorf("card %v hotel %v", card, hotel)
	}
	if card, hotel := payButtons(&bookingView{PayMode: "pay_at_hotel"}, s); card || !hotel {
		t.Errorf("hotel plan: card %v hotel %v", card, hotel)
	}
}

func TestDetailsHomeDepositSaysBalanceDueBy(t *testing.T) {
	h := flowHost(t)
	h.plans = `[{"id":1,"code":"flex","name":"Flex","payment_mode":"deposit","deposit_percent":30,"cancel_days_before":14,"balance_days_before":30}]`
	b := &bookingView{CheckIn: "2027-06-19", RatePlanID: 1}
	if got := heldBalanceDue(b); got != "2027-05-20" {
		t.Errorf("held balance date = %q", got)
	}
	if got := heldBalanceDue(&bookingView{CheckIn: "2027-06-19", RatePlanID: 9}); got != "" {
		t.Errorf("unknown plan = %q", got)
	}
}
