package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const payTok = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// 24 hours before the booking of bookingJSON, as the held row stores it.
const cancelByUnix = 1799000000 - 24*3600

func payBookingJSON(status, kind, extra string) string {
	return bookingJSON(status, fmt.Sprintf(`,"pay_kind":%q,"pay_cents":6000,"noshow_fee_cents":8000,"per_guest_cents":%d,"currency":"EUR","cancel_by":%d,"details_saved":true%s`,
		kind, map[string]int{"guarantee": 2000, "deposit": 1500, "prepaid": 8500}[kind], cancelByUnix, extra))
}

func payPageHost(t *testing.T, booking string) *flowHost {
	h := newFlowHost(t, nil)
	h.settings = `{"timezone":"Europe/Lisbon"}`
	h.booking = booking
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "SELECT to_jsonb(COALESCE((SELECT checkout_url"):
			return `""`, nil
		case strings.HasPrefix(c.sql, "SELECT to_jsonb(EXISTS (SELECT 1 FROM tb_payments"):
			return `false`, nil
		}
		return inner(c)
	}
	return h
}

func detailsBlock(t *testing.T, step string) sdk.Block {
	t.Helper()
	q := map[string]string{"t": payTok}
	if step != "" {
		q["step"] = step
	}
	out, err := pageFilter(pageIn("/reserve/details", q))
	if err != nil {
		t.Fatal(err)
	}
	return placed(t, out, "tb_details")
}

func TestPayStepGuarantee(t *testing.T) {
	payPageHost(t, payBookingJSON("held", "guarantee", ""))
	b := detailsBlock(t, "agree")
	pay, _ := b.Content["pay"].(map[string]any)
	if pay["kind"] != "guarantee" || pay["agree_needed"] != true || pay["button_text"] != "Save card and book" ||
		pay["message"] != "Please tick the box to agree to the no-show fee." || !strings.Contains(fmt.Sprint(pay["per_guest_text"]), "€20 per guest, €80 in all") ||
		pay["note"] != "Your card is entered on Stripe's page, not on this site." {
		t.Fatalf("pay = %v", pay)
	}
	if !strings.HasPrefix(fmt.Sprint(pay["cancel_by_text"]), "Free to cancel until ") {
		t.Errorf("cancel_by_text = %v", pay["cancel_by_text"])
	}
	html := markup(renderSection(t, "tb_details", b.Content))
	for _, want := range []string{`action="/p/table-booking/book/pay"`, `name="t" value="` + payTok + `"`, `<input type="checkbox" name="agree" value="1" required>`,
		`Save card and book`, `not on this site.`} {
		if !strings.Contains(html, want) {
			t.Errorf("pay step lacks %q", want)
		}
	}
	if strings.Contains(html, `name="name"`) || strings.Contains(html, "<script") || strings.Contains(html, "<textarea") {
		t.Error("the pay step shows the details form or a script")
	}
}

func TestPayStepShowsOpenSessionLink(t *testing.T) {
	h := payPageHost(t, payBookingJSON("held", "deposit", ""))
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb(COALESCE((SELECT checkout_url") {
			return `"https://checkout.stripe.com/c/pay/cs_test_a1"`, nil
		}
		return inner(c)
	}
	b := detailsBlock(t, "pay")
	pay, _ := b.Content["pay"].(map[string]any)
	if pay["open_url"] != "https://checkout.stripe.com/c/pay/cs_test_a1" || pay["button_text"] != "Pay deposit" || pay["agree_needed"] != nil {
		t.Fatalf("pay = %v", pay)
	}
	html := markup(renderSection(t, "tb_details", b.Content))
	if !strings.Contains(html, `<a class="tb-btn" href="https://checkout.stripe.com/c/pay/cs_test_a1" rel="noreferrer">Continue to secure payment</a>`) {
		t.Errorf("no link to the open session: %s", html)
	}
	// A link that is not Stripe's checkout page is never shown.
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb(COALESCE((SELECT checkout_url") {
			return `"https://evil.example/pay"`, nil
		}
		return inner(c)
	}
	if pay, _ := detailsBlock(t, "pay").Content["pay"].(map[string]any); pay["open_url"] != nil {
		t.Error("a foreign link was offered")
	}
}

func TestPayStepOptions(t *testing.T) {
	h := payPageHost(t, payBookingJSON("held", "prepaid", `,"experience_id":4,"experience_name":"Tasting","experience_code":"tasting","price_option":"Wine pairing"`))
	origin := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["schema_slug"] == experienceSchema {
			return strings.Replace(tastingEntries, `"duration_minutes":120`, `"duration_minutes":120,"price_options":[{"label":"Wine pairing","price":"120"}]`, 1), nil
		}
		return origin(fn, a)
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb(e) FROM tb_experiences") {
			return tastingRow, nil
		}
		return inner(c)
	}
	b := detailsBlock(t, "option")
	pay, _ := b.Content["pay"].(map[string]any)
	opts, _ := pay["options"].([]map[string]any)
	if len(opts) != 2 || opts[0]["value"] != "" || opts[0]["checked"] != false || opts[1]["value"] != "Wine pairing" || opts[1]["checked"] != true ||
		opts[1]["price_text"] != "€120 per guest" || pay["message"] != "Please choose one of the prices." {
		t.Fatalf("options = %v pay = %v", opts, pay)
	}
	html := markup(renderSection(t, "tb_details", b.Content))
	for _, want := range []string{`<input type="radio" name="option" value="" >`[:0] + `name="option" value="Wine pairing" checked>`, `Wine pairing, €120 per guest`, `Standard, €85 per guest`} {
		if !strings.Contains(html, want) {
			t.Errorf("options lack %q in %s", want, html)
		}
	}
	// A booking whose experience is gone is not payable here.
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb(e) FROM tb_experiences") {
			return "null", nil
		}
		return inner(c)
	}
	out, _ := pageFilter(pageIn("/reserve/details", map[string]string{"t": payTok}))
	if placed(t, out, "tb_notice").Content["title"] != "Something went wrong" {
		t.Error("a gone experience must show the notice")
	}
}

func TestPayStepOptionsOnlyExperience(t *testing.T) {
	h := payPageHost(t, payBookingJSON("held", "prepaid", `,"experience_id":4,"experience_name":"Guided walk","experience_code":"tasting"`))
	origin := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["schema_slug"] == experienceSchema {
			return `{"items":[{"slug":"t","name":"Guided walk","status":"published","attributes":{"code":"tasting","price_options":[{"label":"Adult","price":"25"},{"label":"Child","price":"10"}]}}],"next_cursor":null}`, nil
		}
		return origin(fn, a)
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb(e) FROM tb_experiences") {
			return tastingRow, nil
		}
		return inner(c)
	}
	b := detailsBlock(t, "")
	pay, _ := b.Content["pay"].(map[string]any)
	opts, _ := pay["options"].([]map[string]any)
	if len(opts) != 2 || opts[0]["label"] != "Adult" || opts[1]["label"] != "Child" {
		t.Fatalf("options = %v", opts)
	}
	html := markup(renderSection(t, "tb_details", b.Content))
	if strings.Contains(html, "Standard") || strings.Contains(html, "Secure your table") || strings.Contains(html, "Table for") ||
		!strings.Contains(html, "4 guests") || !strings.Contains(html, "Secure your booking") {
		t.Errorf("experience pay step wording: %s", html)
	}
}

// A field problem of the details form shows the form, not the pay step.
func TestDetailsFieldProblemShowsForm(t *testing.T) {
	payPageHost(t, payBookingJSON("held", "deposit", ""))
	b := detailsBlock(t, "email")
	if b.Content["pay"] != nil || b.Content["submit_text"] != "Continue to payment" || !strings.Contains(fmt.Sprint(b.Content["pay_note"]), "deposit of €60") {
		t.Errorf("content = %v", b.Content)
	}
	if html := renderSection(t, "tb_details", b.Content); !strings.Contains(html, "Continue to payment") || !strings.Contains(html, `action="/p/table-booking/book/details"`) {
		t.Error("the form lacks its payment button")
	}
}

func TestConfirmedPendingPayment(t *testing.T) {
	h := payPageHost(t, payBookingJSON("held", "deposit", ""))
	inner := h.answer
	started := true
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb(EXISTS (SELECT 1 FROM tb_payments") {
			return fmt.Sprint(started), nil
		}
		return inner(c)
	}
	out, _ := pageFilter(pageIn("/reserve/confirmed", map[string]string{"t": payTok}))
	b := placed(t, out, "tb_notice")
	if b.Content["text"] != "Payment received, we are confirming your table. Refresh this page in a moment." || b.Content["back"] != "/reserve/confirmed?t="+payTok {
		t.Errorf("pending: %v", b.Content)
	}
	started = false
	out, _ = pageFilter(pageIn("/reserve/confirmed", map[string]string{"t": payTok}))
	if b := placed(t, out, "tb_notice"); b.Content["back"] != "/reserve/details?t="+payTok {
		t.Errorf("no payment started: %v", b.Content)
	}
}

func TestConfirmedGuaranteeLines(t *testing.T) {
	payPageHost(t, payBookingJSON("confirmed", "guarantee", ""))
	by := time.Unix(cancelByUnix, 0).In(mustLoc(t, "Europe/Lisbon")).Format("Monday 2 Jan, 15:04")
	check := func(kind, want string) {
		t.Helper()
		out, _ := pageFilter(pageIn("/reserve/confirmed", map[string]string{"t": payTok}))
		lines, _ := placed(t, out, "tb_confirmed").Content["pay_lines"].([]string)
		if len(lines) != 1 || lines[0] != strings.ReplaceAll(want, "BY", by) {
			t.Errorf("%s lines = %q", kind, lines)
		}
	}
	check("guarantee", "Your card is saved, not charged. If plans change, cancel before BY and nothing is taken. A no-show is charged €20 per guest.")
	h := payPageHost(t, payBookingJSON("confirmed", "deposit", ""))
	check("deposit", "Deposit €60 paid, taken off your bill. Free to cancel until BY.")
	h.booking = payBookingJSON("confirmed", "prepaid", "")
	check("prepaid", "Paid in full €60. Free to cancel until BY for a full refund.")
	h.booking = bookingJSON("confirmed", "")
	out, _ := pageFilter(pageIn("/reserve/confirmed", map[string]string{"t": payTok}))
	if _, ok := placed(t, out, "tb_confirmed").Content["pay_lines"]; ok {
		t.Error("a booking without payment shows payment lines")
	}
	html := renderSection(t, "tb_confirmed", map[string]any{"venue": "V", "heading": "H", "pay_lines": []string{"Line one."}})
	if !strings.Contains(html, `<p class="tb-payline">Line one.</p>`) {
		t.Error("the section does not print the payment lines")
	}
}

func TestReserveShowsRuleLine(t *testing.T) {
	h := newFlowHost(t, nil)
	withRules(h.fakeHost, `[{"id":3,"priority":1,"party_min":2,"party_max":null,"service_id":null,"weekdays":[],"first_day":null,"last_day":null,"kind":"guarantee","per_guest_cents":2000,"cancel_hours":null}]`)
	out, _ := pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15", "party": "2"}))
	b := placed(t, out, "tb_slots")
	sv, _ := b.Content["services"].([]map[string]any)
	if len(sv) != 1 || sv[0]["pay_line"] != "Card guarantee €20 per guest" || sv[0]["cancel_line"] != "Free to cancel until 24 h before your time" {
		t.Fatalf("services = %v", sv)
	}
	html := markup(renderSection(t, "tb_slots", b.Content))
	if !strings.Contains(html, `<p class="tb-payline">Card guarantee €20 per guest</p>`) || !strings.Contains(html, "Free to cancel until 24 h before your time") {
		t.Error("the page does not print the lines")
	}
	// A deposit rule says deposit; no rule says nothing.
	withRules(h.fakeHost, `[{"id":3,"priority":1,"party_min":1,"party_max":null,"service_id":null,"weekdays":[],"first_day":null,"last_day":null,"kind":"deposit","per_guest_cents":1500,"cancel_hours":48}]`)
	out, _ = pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15", "party": "2"}))
	if sv, _ := placed(t, out, "tb_slots").Content["services"].([]map[string]any); sv[0]["pay_line"] != "Deposit €15 per guest" || sv[0]["cancel_line"] != "Free to cancel until 48 h before your time" {
		t.Errorf("deposit lines = %v", sv[0])
	}
	h2 := newFlowHost(t, nil)
	_ = h2
	out, _ = pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15", "party": "2"}))
	if sv, _ := placed(t, out, "tb_slots").Content["services"].([]map[string]any); sv[0]["pay_line"] != nil {
		t.Errorf("no rule, but %v", sv[0])
	}
}

func TestReserveExperienceTimesOnly(t *testing.T) {
	h := newFlowHost(t, nil)
	origin := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["schema_slug"] == experienceSchema {
			return tastingEntries, nil
		}
		return origin(fn, a)
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb(e) FROM tb_experiences") {
			return tastingRow, nil
		}
		return inner(c)
	}
	out, _ := pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15", "party": "2", "exp": "tasting"}))
	b := placed(t, out, "tb_slots")
	if b.Content["exp"] != "tasting" || b.Content["exp_name"] != "Tasting" || b.Content["exp_facts"] != "€85 per guest, 2 to 4 guests, 2 h" {
		t.Fatalf("header = %v", b.Content)
	}
	sv, _ := b.Content["services"].([]map[string]any)
	if len(sv) != 1 || len(sv[0]["times"].([]map[string]any)) != 1 || sv[0]["times"].([]map[string]any)[0]["time"] != "19:30" || sv[0]["pay_line"] != "Paid in full when you book" {
		t.Fatalf("services = %v", sv)
	}
	html := markup(renderSection(t, "tb_slots", b.Content))
	for _, want := range []string{`<input type="hidden" name="exp" value="tasting">`, `name="time" value="19:30"`, `action="/reserve"`, "Tasting"} {
		if !strings.Contains(html, want) {
			t.Errorf("experience page lacks %q", want)
		}
	}
	if strings.Contains(html, `name="time" value="19:00"`) || strings.Contains(html, `type="radio" name="area"`) {
		t.Error("the service's own times or the area chips are shown")
	}
	// A party outside the experience's guests has no times; an unknown code a notice.
	out, _ = pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15", "party": "6", "exp": "tasting"}))
	if _, ok := placed(t, out, "tb_slots").Content["services"]; ok {
		t.Error("times for a party the experience does not take")
	}
	out, _ = pageFilter(pageIn("/reserve", map[string]string{"date": "2027-01-15", "party": "2", "exp": "Bad Code"}))
	if placed(t, out, "tb_notice").Content["title"] != "Not available" {
		t.Error("a bad code must show the notice")
	}
}
