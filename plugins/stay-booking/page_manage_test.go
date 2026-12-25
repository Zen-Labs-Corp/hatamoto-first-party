package main

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// confirmedCell is the Screen 4 booking, confirmed and paid in full.
func confirmedCell(mods ...string) string {
	s := strings.Replace(screen4Booking, `"status":"held",`, `"status":"confirmed","pay_code":"sbtestpay01","paid_cents":51600,"guest_email":"ana@example.com",`, 1)
	for i := 0; i+1 < len(mods); i += 2 {
		s = strings.Replace(s, mods[i], mods[i+1], 1)
	}
	return s
}

func managePage(t *testing.T, h *flowHostT, query map[string]string) sdk.PageContext {
	t.Helper()
	q := map[string]string{"t": detailToken()}
	for k, v := range query {
		q[k] = v
	}
	out, err := pageFilter(sdk.PageContext{Path: pathManage, Query: q, Blocks: []sdk.Block{{ID: "ph", Type: placeholderType}}})
	if err != nil || len(out.Blocks) != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	return out
}

func manageHost(t *testing.T, mods ...string) *flowHostT {
	h := flowHost(t)
	h.settings = keysSettings
	h.booking = confirmedCell(mods...)
	return h
}

func TestManageShowsRefund(t *testing.T) {
	h := manageHost(t)
	b := managePage(t, h, nil).Blocks[0]
	if b.Type != "stay_manage" || b.ID != "ph" {
		t.Fatalf("block = %+v", b)
	}
	c := b.Content
	if c["refund_text"] != "You get EUR 516.00 back." || c["can_cancel"] != true || c["ask_us"] != false ||
		c["paid"] != "Paid EUR 516.00 (card)" || c["policy"] != "Free cancellation until 5 Jun." ||
		c["code"] != "AB-2345" || c["room"] != "Double" || c["dates"] != "Sat 19 to Tue 22 Jun" || c["guests"] != "2 adults" {
		t.Errorf("content = %+v", c)
	}
	html := renderSection(t, "stay_manage", c)
	at, button := strings.Index(html, "EUR 516.00 back"), strings.Index(html, "Cancel this booking")
	if at < 0 || button < 0 || at > button {
		t.Errorf("the refund must be shown before the button:\n%s", html)
	}
	if strings.Count(html, `action="/p/stay-booking/my-booking/cancel"`) != 1 || strings.Contains(html, `value="ask"`) ||
		!strings.Contains(html, `name="intent" value="cancel"`) || !strings.Contains(html, `name="t" value="`+detailToken()+`"`) {
		t.Errorf("forms:\n%s", html)
	}
	if !strings.Contains(html, "/p/stay-booking/ics/") {
		t.Error("no calendar link")
	}
	if n := len(h.statements("UPDATE")) + len(h.statements("INSERT INTO stay_b")); n != 0 {
		t.Errorf("the page wrote %d times", n)
	}
}

func TestManageDeadlineDayStillRefunds(t *testing.T) {
	h := manageHost(t)
	old := now
	t.Cleanup(func() { now = old })
	now = func() time.Time { return time.Date(2027, 6, 5, 20, 0, 0, 0, time.UTC) }
	if c := managePage(t, h, nil).Blocks[0].Content; c["can_cancel"] != true {
		t.Errorf("on the deadline day: %+v", c)
	}
}

func TestManageAskUsAfterDeadline(t *testing.T) {
	h := manageHost(t)
	old := now
	t.Cleanup(func() { now = old })
	now = func() time.Time { return time.Date(2027, 6, 6, 9, 0, 0, 0, time.UTC) }
	c := managePage(t, h, nil).Blocks[0].Content
	if c["can_cancel"] != false || c["ask_us"] != true {
		t.Fatalf("content = %+v", c)
	}
	html := renderSection(t, "stay_manage", c)
	if strings.Contains(html, "Cancel this booking") || !strings.Contains(html, "Ask us") ||
		!strings.Contains(html, `name="intent" value="ask"`) || !strings.Contains(html, `<input type="text" name="message" maxlength="500" required>`) ||
		strings.Count(html, "<form") != 1 || strings.Contains(html, "<textarea") {
		t.Errorf("after the deadline:\n%s", html)
	}
}

func TestManageNonRefundableZero(t *testing.T) {
	h := manageHost(t, `"cancel_deadline":"2027-06-05"`, `"cancel_deadline":""`)
	c := managePage(t, h, nil).Blocks[0].Content
	if c["refund_text"] != "No refund (non-refundable rate)." || c["can_cancel"] != true || c["ask_us"] != false ||
		c["policy"] != "This rate cannot be refunded." {
		t.Errorf("content = %+v", c)
	}
	if strings.Contains(renderSection(t, "stay_manage", c), "You get") {
		t.Error("a refund is promised")
	}
}

func TestManagePayAtHotel(t *testing.T) {
	h := manageHost(t, `"paid_cents":51600`, `"paid_cents":0`, `"pay_now_cents":51600`, `"pay_now_cents":0`, `"balance_cents":0`, `"balance_cents":51600`,
		`"pay_mode":"full"`, `"pay_mode":"pay_at_hotel"`)
	c := managePage(t, h, nil).Blocks[0].Content
	if c["paid"] != "Pay EUR 516 at the hotel" || c["can_cancel"] != true || !strings.Contains(c["refund_text"].(string), "nothing to refund") {
		t.Errorf("content = %+v", c)
	}
}

func TestManageDepositShowsBoth(t *testing.T) {
	h := manageHost(t, `"paid_cents":51600`, `"paid_cents":15480`, `"balance_cents":0`, `"balance_cents":36120`)
	c := managePage(t, h, nil).Blocks[0].Content
	if c["paid"] != "Paid EUR 154.80 (card), EUR 361.20 at the hotel" || c["refund_text"] != "You get EUR 154.80 back." {
		t.Errorf("content = %+v", c)
	}
}

func TestManageCancelledShowsNoForms(t *testing.T) {
	h := manageHost(t, `"status":"confirmed"`, `"status":"cancelled"`, `"paid_cents":51600`, `"paid_cents":51600,"refunded_cents":51600`)
	c := managePage(t, h, map[string]string{"step": stepCancelled}).Blocks[0].Content
	html := renderSection(t, "stay_manage", c)
	if c["status_text"] == nil || c["message"] != manageSteps[stepCancelled] || strings.Contains(html, "<form") ||
		!strings.Contains(html, "EUR 516.00 was refunded") {
		t.Errorf("content = %+v\n%s", c, html)
	}
}

func TestManageStepMessages(t *testing.T) {
	h := manageHost(t)
	for step, want := range manageSteps {
		c := managePage(t, h, map[string]string{"step": step}).Blocks[0].Content
		if c["message"] != want {
			t.Errorf("%s: %v", step, c["message"])
		}
	}
	if c := managePage(t, h, nil).Blocks[0].Content; c["message"] != nil {
		t.Errorf("message without a step: %v", c["message"])
	}
	html := renderSection(t, "stay_manage", managePage(t, h, map[string]string{"step": stepTryAgain}).Blocks[0].Content)
	if !strings.Contains(html, `role="alert"`) {
		t.Error("a failed cancel is not an alert")
	}
}

func TestTokenOtherBookingNotFound(t *testing.T) {
	h := manageHost(t)
	inner := h.answer
	h.answer = func(c call) (string, error) { // the database finds a booking by its own secret only
		if strings.Contains(c.sql, "FROM stay_bookings b") && c.args[0] != detailSecret {
			return `null`, nil
		}
		return inner(c)
	}
	notFound := func(name, tok string) {
		t.Helper()
		b := managePage(t, h, map[string]string{"t": tok}).Blocks[0]
		if b.Type != "stay_notice" || b.Content["title"] != noticeText["not_found"][0] || b.Content["code"] != nil {
			t.Errorf("%s: block = %+v", name, b)
		}
	}
	good := detailToken()
	notFound("tampered", good[:len(good)-1]+"0")
	notFound("ics token", signCode(testKeyBytes(), kindICS, detailSecret))
	notFound("other secret", signCode(testKeyBytes(), kindBooking, strings.Repeat("2", 32)))
	h.booking = `null` // a valid token of a booking that does not exist
	notFound("unknown", good)
	// A tampered token and an unknown booking read the same, byte for byte.
	a := managePage(t, h, map[string]string{"t": good[:len(good)-1] + "0"}).Blocks[0]
	b := managePage(t, h, nil).Blocks[0]
	if a.Type != b.Type || a.Content["title"] != b.Content["title"] || a.Content["text"] != b.Content["text"] {
		t.Error("a bad token and an unknown booking differ")
	}
}

func TestManageNotConfirmedBookings(t *testing.T) {
	for status, title := range map[string]string{"expired": "not_found", "failed": "not_found", "attention": "attention", "held": "bad_link"} {
		h := manageHost(t, `"status":"confirmed"`, `"status":"`+status+`"`)
		b := managePage(t, h, nil).Blocks[0]
		if b.Type != "stay_notice" || b.Content["title"] != noticeText[title][0] {
			t.Errorf("%s: %+v", status, b)
		}
	}
}

func TestManageKeylessPayAtHotel(t *testing.T) {
	h := manageHost(t, `"paid_cents":51600`, `"paid_cents":0`, `"pay_now_cents":51600`, `"pay_now_cents":0`,
		`"balance_cents":0`, `"balance_cents":51600`)
	h.settings = `{"allow_pay_at_hotel":true}`
	hotelPlanAnswer(h.fakeHost, "true")
	b := managePage(t, h, nil).Blocks[0]
	if b.Type != "stay_manage" {
		t.Fatalf("block = %+v", b)
	}
	if html := renderSection(t, "stay_manage", b.Content); !strings.Contains(html, `name="intent" value="cancel"`) {
		t.Errorf("no cancel form:\n%s", html)
	}
}

// A booking made while the site could sell stays reachable without keys and
// without a sellable plan: only /book and /book/details close.
func TestManageKeylessNoPlanStillShowsBooking(t *testing.T) {
	for _, settings := range []string{`{}`, `{"allow_pay_at_hotel":true}`} {
		h := manageHost(t)
		h.settings = settings
		n := hotelPlanAnswer(h.fakeHost, "false")
		b := managePage(t, h, nil).Blocks[0]
		if b.Type != "stay_manage" {
			t.Errorf("%s: block = %+v", settings, b)
		}
		if *n != 0 {
			t.Errorf("%s: %d plan lookups", settings, *n)
		}
	}
}

func TestManageStepsHaveNoScript(t *testing.T) {
	h := manageHost(t)
	old := now
	t.Cleanup(func() { now = old })
	for _, day := range []time.Time{time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC), time.Date(2027, 6, 10, 12, 0, 0, 0, time.UTC)} {
		now = func() time.Time { return day }
		html := strings.ToLower(renderSection(t, "stay_manage", managePage(t, h, nil).Blocks[0].Content))
		if html == "" || strings.Contains(html, "<script") || strings.Contains(html, "<textarea") || strings.Contains(html, "formaction") ||
			regexp.MustCompile(`\son\w+\s*=`).MatchString(html) {
			t.Errorf("html = %s", html)
		}
		if strings.Contains(html, "/p/stay-booking/cancel\"") || strings.Contains(html, "/p/stay-booking/ask") {
			t.Errorf("a form posts to a route that is not in the contract:\n%s", html)
		}
	}
}

func TestManageShowsCheckinLink(t *testing.T) {
	h := manageHost(t)
	h.settings = checkinOnSettings
	c := managePage(t, h, nil).Blocks[0].Content
	want := "/check-in?t=" + tokenOfKindFor(kindCheckin, "11111111111111111111111111111111")
	if c["checkin_href"] != want {
		t.Fatalf("checkin_href = %v, want %s", c["checkin_href"], want)
	}
	if html := renderSection(t, "stay_manage", c); !strings.Contains(html, `<a href="`+want+`">Check in online</a>`) {
		t.Errorf("html:\n%s", html)
	}
	h.settings = keysSettings
	if c := managePage(t, h, nil).Blocks[0].Content; c["checkin_href"] != nil {
		t.Errorf("preset off: %v", c["checkin_href"])
	}
}

func TestManageCancelledNoCheckinLink(t *testing.T) {
	for _, status := range []string{"cancelled", "departed", "no_show"} {
		h := manageHost(t, `"status":"confirmed"`, `"status":"`+status+`"`)
		h.settings = checkinOnSettings
		c := managePage(t, h, nil).Blocks[0].Content
		if c["checkin_href"] != nil {
			t.Errorf("%s: link %v", status, c["checkin_href"])
		}
	}
}

// A whole home: registration line, "on arrival" and "Your home is held" words;
// the hotel keeps every 0.2.1 word.
func TestHomeWordingAfterBooking(t *testing.T) {
	home := func() *flowHostT {
		h := homeHost(t)
		h.settings = keysSettings
		return h
	}
	withReg := strings.Replace(homesList, `"max_adults":2,"max_children":1}},
{"id":"r2"`, `"max_adults":2,"max_children":1,"registration_number":"ESFCTU00001234567"}},
{"id":"r2"`, 1)

	h := home()
	get := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet {
			return get(fn, a)
		}
		return withReg, nil
	}
	h.booking = confirmedCell(`"paid_cents":51600`, `"paid_cents":15480`, `"balance_cents":0`, `"balance_cents":36120`)
	out := managePage(t, h, nil).Blocks[0]
	html := renderSection(t, "stay_manage", out.Content)
	for _, want := range []string{"Registration no. ESFCTU00001234567", "EUR 361.20 on arrival"} {
		if !strings.Contains(html, want) {
			t.Errorf("manage: missing %q in %s", want, html)
		}
	}
	if strings.Contains(html, "hotel") {
		t.Errorf("manage mentions the hotel: %s", html)
	}

	var b bookingView
	if err := jsonInto(h.booking, &b); err != nil {
		t.Fatal(err)
	}
	cc := confirmedContent(flowSettings{Loc: time.UTC}, &b, detailToken())
	html = renderSection(t, "stay_confirmed", cc)
	if !strings.Contains(html, "Registration no. ESFCTU00001234567") || strings.Contains(html, "hotel") || !strings.Contains(html, "on arrival") {
		t.Errorf("confirmed: %s", html)
	}

	h = home()
	h.booking = screen4Booking
	c := detailsPage(t, h, nil).Blocks[0].Content
	html = renderSection(t, "stay_details", c)
	if !strings.Contains(html, "Your home is held until") || strings.Contains(html, "Your room") {
		t.Errorf("details: %s", html)
	}
	if lineMap(c)["City tax, paid on arrival"] == "" {
		t.Errorf("lines = %+v", c["lines"])
	}
	pay := map[string]any{"held_until": "17:42", "held_noun": "home", "pay_href": "https://checkout.stripe.com/c/pay/x", "amount": "EUR 516"}
	if html = renderSection(t, "stay_pay", pay); !strings.Contains(html, "Your home is held until 17:42.") {
		t.Errorf("pay: %s", html)
	}

	// Hotel: no registration, no home words.
	h = manageHost(t)
	html = renderSection(t, "stay_manage", managePage(t, h, nil).Blocks[0].Content)
	if strings.Contains(html, "sb-reg") || strings.Contains(html, "on arrival") {
		t.Errorf("hotel manage: %s", html)
	}
}

func TestHomeCheckinCardWording(t *testing.T) {
	v := &checkinView{Token: "tok", Code: "AB-2345", Room: "Larch Cabin", Currency: "EUR", Kind: kindHome, CityTax: 600}
	s := checkinSettings{}
	s.Flow.Base.CityTaxCollect = "hotel"
	html := renderSection(t, "stay_checkin_card", cardContent(v, s, "card"))
	if !strings.Contains(html, "Home: Larch Cabin") || !strings.Contains(html, "City tax on arrival: EUR 6") || strings.Contains(html, "hotel") {
		t.Errorf("home card: %s", html)
	}
	v.Kind = ""
	html = renderSection(t, "stay_checkin_card", cardContent(v, s, "card"))
	if !strings.Contains(html, "Room: Larch Cabin") || !strings.Contains(html, "City tax at the hotel: ") {
		t.Errorf("room card: %s", html)
	}
}

func TestManageBalanceBlock(t *testing.T) {
	owing := []string{`"balance_cents":0,`, `"balance_cents":42350,"balance_due":"2027-02-10","paid_cents":9250,`}
	h := manageHost(t, owing...)
	c := managePage(t, h, nil).Blocks[0].Content
	if c["balance"] != "Balance of EUR 423.50 due by 10 February." || c["can_pay_balance"] != true || c["balance_href"] != nil {
		t.Fatalf("content = %+v", c)
	}
	html := renderSection(t, "stay_manage", c)
	if strings.Count(html, `action="/p/stay-booking/my-booking/pay-balance"`) != 1 || !strings.Contains(html, "Pay the balance") ||
		strings.Contains(html, "Continue to payment") || !strings.Contains(html, "sb-balance") {
		t.Errorf("html:\n%s", html)
	}
	if strings.Count(html, `action="/p/stay-booking/my-booking/cancel"`) != 1 {
		t.Error("the cancel form changed")
	}
	// The pay link shows only for step balance_pay with an open session.
	ph := &payHostT{flowHostT: h, open: `{"id":3,"session_id":"cs_test_old1","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_old1","amount_cents":42350}`}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM stay_payments WHERE booking_id") {
			return ph.open, nil
		}
		return inner(c)
	}
	if c := managePage(t, h, map[string]string{"step": stepBalancePay}).Blocks[0].Content; c["balance_href"] != "https://checkout.stripe.com/c/pay/cs_test_old1" {
		t.Errorf("content = %+v", c)
	}
	if c := managePage(t, h, nil).Blocks[0].Content; c["balance_href"] != nil {
		t.Error("link without the step")
	}
	ph.open = `null`
	if c := managePage(t, h, map[string]string{"step": stepBalancePay}).Blocks[0].Content; c["balance_href"] != nil {
		t.Error("link without an open session")
	}
}

func TestManageBalancePaidAndHotel(t *testing.T) {
	h := manageHost(t, `"balance_cents":0,`, `"balance_cents":0,"balance_due":"2027-02-10","balance_paid_at":"2027-01-05T10:00:00Z",`)
	if c := managePage(t, h, nil).Blocks[0].Content; c["balance"] != "Balance paid. Thank you." || c["can_pay_balance"] != nil {
		t.Errorf("paid content = %+v", c)
	}
	html := renderSection(t, "stay_manage", managePage(t, manageHost(t), nil).Blocks[0].Content)
	if strings.Contains(html, "sb-balance") || strings.Contains(html, "pay-balance") {
		t.Errorf("hotel booking shows a balance block:\n%s", html)
	}
}
