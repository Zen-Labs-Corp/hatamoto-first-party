package main

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	formTag   = regexp.MustCompile(`<form\b[^>]*>`)
	inputTag  = regexp.MustCompile(`<input\b[^>]*>`)
	labelPart = regexp.MustCompile(`<label\b[^>]*>|</label>|<input\b[^>]*>`)
	attrOf    = func(tag, name string) string {
		m := regexp.MustCompile(`\s` + name + `="([^"]*)"`).FindStringSubmatch(tag)
		if m == nil {
			return ""
		}
		return m[1]
	}
)

// unlabelled lists the inputs (other than hidden ones) that sit in no label
// and have no label pointing at them.
func unlabelled(out string) []string {
	var bad []string
	depth := 0
	for _, m := range labelPart.FindAllString(out, -1) {
		switch {
		case strings.HasPrefix(m, "<label"):
			depth++
		case m == "</label>":
			depth--
		case attrOf(m, "type") == "hidden" || depth > 0:
		default:
			if id := attrOf(m, "id"); id == "" || !strings.Contains(out, `<label for="`+id+`"`) {
				bad = append(bad, m)
			}
		}
	}
	return bad
}

// assertFlowMarkup holds for every flow section: no script, no handler, forms
// that post or get to the plugin and carry method and action, buttons that are
// real buttons, and a label on every input.
func assertFlowMarkup(t *testing.T, name, out string) {
	t.Helper()
	m := markup(out)
	if strings.Contains(m, "<script") || regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(m) || strings.Contains(m, "<textarea") {
		t.Errorf("%s prints a script, a handler or a textarea", name)
	}
	for _, f := range formTag.FindAllString(m, -1) {
		method, action := attrOf(f, "method"), attrOf(f, "action")
		if (method != "get" && method != "post") || !(strings.HasPrefix(action, "/p/table-booking/") || action == "/my-reservation") {
			t.Errorf("%s: form %s lacks a method or an action under /p/table-booking/", name, f)
		}
	}
	if strings.Contains(m, `role="button"`) || strings.Contains(m, `type="button"`) {
		t.Errorf("%s fakes a button", name)
	}
	for _, in := range unlabelled(m) {
		t.Errorf("%s: input without a label: %s", name, in)
	}
	for _, in := range inputTag.FindAllString(m, -1) {
		if typ := attrOf(in, "type"); typ == "submit" {
			t.Errorf("%s: an input submit instead of a button: %s", name, in)
		}
	}
}

func slotsContent() map[string]any {
	return map[string]any{
		"venue": "Osteria Marea", "date": "2027-01-15", "party": 4, "party_max": 8, "area": "inside", "ft": "1700000000000.abcd",
		"areas": []any{
			map[string]any{"code": "", "label": "Any", "checked": false},
			map[string]any{"code": "inside", "label": "Inside", "checked": true},
			map[string]any{"code": "terrace", "label": "Terrace", "checked": false},
		},
		"services": []any{
			map[string]any{"id": 7, "name": "Dinner", "times": []any{map[string]any{"time": "19:00"}, map[string]any{"time": "19:15"}}},
			map[string]any{"id": 8, "name": "Late", "times": []any{map[string]any{"time": "21:30"}}},
		},
		"enquire_text": "Nine or more?", "enquire_href": "/enquire?date=2027-01-15&party=9",
		"walkin_note": "The bar keeps seats for walk-ins.",
	}
}

func TestSectionSlotsForms(t *testing.T) {
	out := renderSection(t, "tb_slots", slotsContent())
	assertFlowMarkup(t, "tb_slots", out)
	m := markup(out)
	if !strings.Contains(m, `<form class="tb-search" method="get" action="/p/table-booking/slots">`) {
		t.Error("the search form is not a GET form to /slots")
	}
	if n := strings.Count(m, `<form class="tb-time" method="post" action="/p/table-booking/book/hold">`); n != 3 {
		t.Errorf("%d time forms, want one per time (3)", n)
	}
	for _, want := range []string{
		`name="date" value="2027-01-15"`, `name="party" value="4"`, `name="area" value="inside"`, `name="service" value="7"`,
		`name="service" value="8"`, `name="time" value="19:15"`, `name="ft" value="1700000000000.abcd"`,
		`name="website" value="" tabindex="-1" autocomplete="off"`, `<button type="submit">19:00`,
		`<input type="radio" name="area" value="inside" checked>`, `<input type="radio" name="area" value="terrace">`,
		`<a href="/enquire?date=2027-01-15&amp;party=9">Ask about private dining.</a>`, `The bar keeps seats for walk-ins.`,
		`1 When`, `2 You`, `3 Done`, `aria-current="step"`, `Osteria Marea`,
	} {
		if !strings.Contains(m, want) {
			t.Errorf("tb_slots lacks %q", want)
		}
	}
	if strings.Contains(m, "tb-empty") {
		t.Error("an empty-state line is printed next to times")
	}
}

func TestSectionSlotsEmptyAndMessage(t *testing.T) {
	c := slotsContent()
	c["services"] = nil
	c["empty_text"] = "No tables at that time."
	c["message"] = "That time was just taken."
	delete(c, "enquire_href")
	out := renderSection(t, "tb_slots", c)
	assertFlowMarkup(t, "tb_slots", out)
	m := markup(out)
	if !strings.Contains(m, "No tables at that time.") || !strings.Contains(m, `role="status">That time was just taken.`) || strings.Contains(m, "tb-time") || strings.Contains(m, "tb-enquire") {
		t.Errorf("empty state: %s", m)
	}
}

func TestSectionDetailsForm(t *testing.T) {
	out := renderSection(t, "tb_details", map[string]any{
		"venue": "Osteria Marea", "t": strings.Repeat("a", 32), "when_label": "Fri 15 Jan, 20:15", "party_label": "Table for 4, inside",
		"until_label": "until 22:15", "diet_text": "We keep dietary notes only for this booking and delete them 30 days after your visit.",
		"confirm_text": "I accept the tasting terms", "message": "Please give a valid email address.",
	})
	assertFlowMarkup(t, "tb_details", out)
	m := markup(out)
	for _, want := range []string{
		`<form class="tb-form" method="post" action="/p/table-booking/book/details">`, `<input type="hidden" name="t" value="` + strings.Repeat("a", 32) + `">`,
		`name="name"`, `type="email" name="email"`, `name="phone"`, `<select name="occasion">`, `<input type="text" name="notes" maxlength="500">`,
		`name="news" value="1"`, `name="confirm" value="1" required`, `I accept the tasting terms`, `<button class="tb-btn" type="submit">Book</button>`,
		`Fri 15 Jan, 20:15`, `Table for 4, inside, until 22:15`, `delete them 30 days after your visit`, `role="alert">Please give a valid email address.`,
	} {
		if !strings.Contains(m, want) {
			t.Errorf("tb_details lacks %q", want)
		}
	}
	// No tick line, no tick box.
	out = renderSection(t, "tb_details", map[string]any{"venue": "V", "t": "x", "when_label": "w", "party_label": "p", "diet_text": "d"})
	if strings.Contains(markup(out), `name="confirm"`) {
		t.Error("a tick box without a tick line")
	}
}

func TestSectionConfirmedLinks(t *testing.T) {
	out := renderSection(t, "tb_confirmed", map[string]any{
		"venue": "Osteria Marea", "heading": "You're booked, Ana.", "when_label": "Friday 15 January 20:15", "party_label": "4 guests, inside",
		"ref": "OM-1001", "ics_href": "/p/table-booking/ics/" + strings.Repeat("b", 32), "manage_href": "/my-reservation?t=" + strings.Repeat("a", 32),
		"reminder_text": "We'll email you on Friday morning to check you're still coming.", "address": "1 Harbour Street",
	})
	assertFlowMarkup(t, "tb_confirmed", out)
	m := markup(out)
	for _, want := range []string{
		`You&#39;re booked, Ana.`, `Reference OM-1001`, `<a class="tb-btn" href="/p/table-booking/ics/` + strings.Repeat("b", 32) + `">Add to calendar</a>`,
		`<a class="tb-btn" href="/my-reservation?t=` + strings.Repeat("a", 32) + `">Change or cancel</a>`, `Friday morning`, `Getting here: 1 Harbour Street`,
		`3 Done`,
	} {
		if !strings.Contains(m, want) {
			t.Errorf("tb_confirmed lacks %q", want)
		}
	}
	if strings.Contains(m, "https://") || strings.Contains(m, "<form") {
		t.Error("the confirmation links off the site or posts a form")
	}
}

func TestSectionNotice(t *testing.T) {
	out := renderSection(t, "tb_notice", map[string]any{"title": "This link does not work", "text": "Please start again.", "back": "/reserve", "back_label": "Back to booking", "contact": "Phone 555 0100"})
	assertFlowMarkup(t, "tb_notice", out)
	m := markup(out)
	for _, want := range []string{`<h1>This link does not work</h1>`, `<a class="tb-btn" href="/reserve">Back to booking</a>`, `Phone 555 0100`} {
		if !strings.Contains(m, want) {
			t.Errorf("tb_notice lacks %q", want)
		}
	}
	out = renderSection(t, "tb_notice", map[string]any{"title": "T", "text": "x"})
	if strings.Contains(markup(out), "<a ") {
		t.Error("a link without a back target")
	}
}

func TestSectionStaticListingSections(t *testing.T) {
	for _, name := range []string{"booking_widget", "tb_book_button", "giftcard_cta"} {
		h := newFakeHost(t)
		out := renderSection(t, name, nil)
		assertFlowMarkup(t, name, out)
		if len(h.calls)+len(h.entityCalls) != 0 {
			t.Errorf("%s made host calls", name)
		}
	}
	m := markup(renderSection(t, "booking_widget", nil))
	for _, want := range []string{`<form method="get" action="/p/table-booking/slots">`, `name="date"`, `name="party"`, `<button type="submit">Find a table</button>`} {
		if !strings.Contains(m, want) {
			t.Errorf("booking_widget lacks %q", want)
		}
	}
	if m := markup(renderSection(t, "tb_book_button", nil)); !strings.Contains(m, `<a class="tb-book-btn" href="/reserve">Book a table</a>`) {
		t.Errorf("tb_book_button default: %s", m)
	}
	if m := markup(renderSection(t, "tb_book_button", map[string]any{"exp": "tasting"})); !strings.Contains(m, `<a class="tb-book-btn" href="/reserve?exp=tasting">Book a table</a>`) {
		t.Errorf("tb_book_button with exp: %s", m)
	}
	if m := markup(renderSection(t, "giftcard_cta", nil)); !strings.Contains(m, "<h2>Give a dinner</h2>") || !strings.Contains(m, `<a class="tb-gift-btn" href="/gift-cards">Buy a gift card</a>`) {
		t.Errorf("giftcard_cta default: %s", m)
	}
	if m := markup(renderSection(t, "giftcard_cta", map[string]any{"title": "A table for someone", "text": "Money or a tasting.", "label": "Choose a card"})); !strings.Contains(m, "<h2>A table for someone</h2>") ||
		!strings.Contains(m, "<p>Money or a tasting.</p>") || !strings.Contains(m, `href="/gift-cards">Choose a card</a>`) {
		t.Errorf("giftcard_cta props: %s", m)
	}
	if m := markup(renderSection(t, "tb_book_button", map[string]any{"label": "Reserve now"})); !strings.Contains(m, `href="/reserve">Reserve now</a>`) {
		t.Errorf("tb_book_button label: %s", m)
	}
}

// TestSectionPayFormLabelled: every field of the pay step has a label, the form
// posts to the pay route and nothing is a script.
func TestSectionPayFormLabelled(t *testing.T) {
	c := map[string]any{"venue": "V", "t": strings.Repeat("a", 32), "when_label": "Friday 15 January 20:15", "party_label": "Table for 2",
		"pay": map[string]any{"title": "Secure your table", "amount_text": "Tasting, €170", "agree_needed": true, "agree_label": "I agree to the fee.",
			"button_text": "Continue to payment", "note": "Your card is entered on Stripe's page, not on this site.",
			"options": []any{map[string]any{"value": "", "label": "Standard", "price_text": "€85 per guest", "checked": true},
				map[string]any{"value": "Wine pairing", "label": "Wine pairing", "price_text": "€120 per guest"}}}}
	out := renderSection(t, "tb_details", c)
	assertFlowMarkup(t, "tb_details", out)
	m := markup(out)
	for _, want := range []string{`action="/p/table-booking/book/pay"`, `<label class="tb-check"><input type="radio" name="option" value="" checked><span>Standard, €85 per guest</span></label>`,
		`<label class="tb-check"><input type="radio" name="option" value="Wine pairing"><span>Wine pairing, €120 per guest</span></label>`,
		`<label class="tb-check"><input type="checkbox" name="agree" value="1" required><span>I agree to the fee.</span></label>`, `<legend>Choose a price</legend>`} {
		if !strings.Contains(m, want) {
			t.Errorf("pay form lacks %q", want)
		}
	}
	if strings.Contains(m, "href=") {
		t.Error("no session open, yet a link is shown")
	}
}

func TestSectionManage(t *testing.T) {
	tok := strings.Repeat("a", 32)
	c := map[string]any{"venue": "V", "heading": "Your booking", "t": tok, "ref": "TB-1001", "when_label": "Friday 15 January 20:15", "party_label": "4 guests",
		"ics_href": "/p/table-booking/ics/" + strings.Repeat("b", 32), "can_change": true, "date": "2027-01-15", "party": 4, "searched": true,
		"services": []any{map[string]any{"id": 1, "name": "Dinner", "times": []any{map[string]any{"time": "19:00"}, map[string]any{"time": "19:15"}}}}}
	out := renderSection(t, "tb_manage", c)
	assertFlowMarkup(t, "tb_manage", out)
	m := markup(out)
	if n := strings.Count(m, `action="/p/table-booking/my-booking/change"`); n != 2 {
		t.Errorf("%d change forms, want 2", n)
	}
	for _, want := range []string{`action="/p/table-booking/my-booking/cancel"`, `<form class="tb-search" method="get" action="/my-reservation">`, `name="t" value="` + tok + `"`, `Cancel this booking`, `name="time" value="19:15"`} {
		if !strings.Contains(m, want) {
			t.Errorf("tb_manage lacks %q", want)
		}
	}
	// Past the cut-off only the late text shows, no form posts.
	c["can_change"], c["late_text"] = false, "Too close to change."
	m = markup(renderSection(t, "tb_manage", c))
	if strings.Contains(m, "my-booking/") || !strings.Contains(m, "Too close to change.") {
		t.Errorf("late state: %s", m)
	}
}

// A section type two plugins both ship is refused for the second, so no section
// of this plugin may share a name with one of a sibling plugin.
func TestSectionNamesAreUniqueAmongPlugins(t *testing.T) {
	mine, _ := filepath.Glob("sections/*.html")
	for _, m := range mine {
		others, _ := filepath.Glob("../*/sections/" + filepath.Base(m))
		for _, o := range others {
			if !strings.HasPrefix(o, "../table-booking/") {
				t.Errorf("section %s is also shipped by %s", filepath.Base(m), o)
			}
		}
	}
}

func TestSectionGiftBuyForm(t *testing.T) {
	c := map[string]any{"venue": "V", "ft": "1.ab", "currency": "EUR", "custom_min": 10, "custom_max": 500, "min_date": "2027-01-10", "max_date": "2032-01-10",
		"validity_text": "Valid for 5 years from the day it is paid.", "terms": "One card, one use.",
		"presets":     []any{map[string]any{"value": "2500", "label": "€25"}, map[string]any{"value": "5000", "label": "€50"}},
		"experiences": []any{map[string]any{"code": "tasting", "name": "Tasting", "price_text": "€85 per guest", "guests_text": "2 to 4 guests"}}}
	out := renderSection(t, "tb_gift_buy", c)
	assertFlowMarkup(t, "tb_gift_buy", out)
	m := markup(out)
	for _, want := range []string{`action="/p/table-booking/gift-cards/buy"`, `<input type="radio" name="kind" value="amount" checked>`, `<input type="radio" name="kind" value="experience">`,
		`<input type="radio" name="preset" value="2500">`, `<option value="tasting">Tasting, €85 per guest, 2 to 4 guests</option>`, `name="ft" value="1.ab"`,
		`name="website"`, `min="10" max="500"`, "One card, one use."} {
		if !strings.Contains(m, want) {
			t.Errorf("tb_gift_buy lacks %q", want)
		}
	}
	pay := map[string]any{"venue": "V", "pay": map[string]any{"amount_text": "€50", "summary": "A €50 gift card for Rui.", "open_url": "https://checkout.stripe.com/c/pay/cs_test_1"}}
	out = renderSection(t, "tb_gift_buy", pay)
	assertFlowMarkup(t, "tb_gift_buy", out)
	if m := markup(out); !strings.Contains(m, `rel="noreferrer">Pay €50</a>`) || strings.Contains(m, "<form") {
		t.Errorf("pay view: %s", m)
	}
}

func TestSectionGiftThanks(t *testing.T) {
	out := renderSection(t, "tb_gift_thanks", map[string]any{"venue": "V", "heading": "Thank you", "text": "Paid.", "card_href": "/gift-card?t=abc"})
	assertFlowMarkup(t, "tb_gift_thanks", out)
	if m := markup(out); !strings.Contains(m, `<a class="tb-btn" href="/gift-card?t=abc">See the gift card</a>`) || strings.Contains(m, "Refresh") {
		t.Errorf("thanks: %s", m)
	}
}

func TestSectionGiftCard(t *testing.T) {
	rows := []map[string]any{{"cells": []string{"tb-qb", "tb-qw"}}, {"cells": []string{"tb-qw", "tb-qb"}}}
	c := map[string]any{"venue": "V", "to": "Rui", "value": "€50", "note": "Enjoy", "code": "GC-ABCD-EFGH", "qr": rows, "valid_text": "Valid until Mon 10 Jan 2028.",
		"book_href": "/reserve?exp=tasting"}
	out := renderSection(t, "tb_gift_card", c)
	assertFlowMarkup(t, "tb_gift_card", out)
	m := markup(out)
	for _, want := range []string{"GC-ABCD-EFGH", `<div class="tb-qrow"><i class="tb-qb"></i><i class="tb-qw"></i></div>`, `href="/reserve?exp=tasting"`, "Valid until Mon 10 Jan 2028."} {
		if !strings.Contains(m, want) {
			t.Errorf("tb_gift_card lacks %q", want)
		}
	}
	if !strings.Contains(out, "@media print") {
		t.Error("the card has no print stylesheet")
	}
	if strings.Contains(m, "<img") || strings.Contains(m, "onclick") {
		t.Error("the card prints an image or a handler")
	}
}

func TestSectionGiftBalance(t *testing.T) {
	out := renderSection(t, "tb_gift_balance", map[string]any{"venue": "V", "ft": "1.ab", "message": "Too many checks."})
	assertFlowMarkup(t, "tb_gift_balance", out)
	if m := markup(out); !strings.Contains(m, `<input type="text" id="tb-gb-code-sec1" name="code"`) || !strings.Contains(m, `name="ft" value="1.ab"`) || !strings.Contains(m, "Too many checks.") {
		t.Errorf("form: %s", m)
	}
	out = renderSection(t, "tb_gift_balance", map[string]any{"venue": "V", "result": map[string]any{"value": "Balance €42.50", "valid": "Valid until Sat 4 Mar 2028"}})
	assertFlowMarkup(t, "tb_gift_balance", out)
	if m := markup(out); !strings.Contains(m, "Balance €42.50") || strings.Contains(m, "<form") || strings.Contains(m, `name="code"`) {
		t.Errorf("result: %s", m)
	}
}

func TestSectionSlotsPicker(t *testing.T) {
	pick := []map[string]any{{"name": "Guided walk", "summary": "A slow loop", "facts": "From €10 per guest, 2 h",
		"href": "/reserve?exp=guided-walk&date=2027-01-15&party=2"}}
	c := slotsContent()
	c["experiences"], c["pick_heading"] = pick, "Choose an experience"
	m := markup(renderSection(t, "tb_slots", c))
	for _, want := range []string{"Choose an experience", "Guided walk", "From €10 per guest, 2 h", `href="/reserve?exp=guided-walk&amp;date=2027-01-15&amp;party=2"`, "Choose<span", `<form class="tb-search"`, "Find a table"} {
		if !strings.Contains(m, want) {
			t.Errorf("mixed picker lacks %q", want)
		}
	}
	only := map[string]any{"venue": "Osteria Marea", "date": "2027-01-15", "party": 2, "ft": "x", "experiences": pick, "pick_heading": "Choose an experience", "no_tables": true}
	out := renderSection(t, "tb_slots", only)
	assertFlowMarkup(t, "tb_slots", out)
	m = markup(out)
	if !strings.Contains(m, "Guided walk") {
		t.Error("experience-only page lacks the picker")
	}
	for _, bad := range []string{`<form class="tb-search"`, "No tables are free", "private dining", "tb-empty", "Find a table"} {
		if strings.Contains(m, bad) {
			t.Errorf("experience-only page has %q", bad)
		}
	}
	c = slotsContent()
	c["exp"], c["exp_name"], c["exp_facts"] = "guided-walk", "Guided walk", "From €10 per guest"
	if m = markup(renderSection(t, "tb_slots", c)); !strings.Contains(m, "Show times") || strings.Contains(m, "Find a table") {
		t.Error("experience search button must say Show times")
	}
}
