package main

import (
	"strings"
	"testing"
)

const tourCounts = `,"experience_id":4,"experience_name":"Guided tour","experience_code":"tour","party_options":[{"label":"Adult","qty":2},{"label":"Child","qty":1}]`

// tourPayHost is a pay-step host for a held prepaid booking of party 3 whose
// experience is the tour entry; the start statement answers cents.
func tourPayHost(t *testing.T, extra, entries string, cents string) (*flowHost, *fakeStripe) {
	h, f := payHost(t, "prepaid", tourCounts+extra)
	h.booking = strings.Replace(h.booking, `"party":2`, `"party":3`, 1)
	origin := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["schema_slug"] == experienceSchema {
			return entries, nil
		}
		return origin(fn, a)
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "SELECT to_jsonb(e) FROM tb_experiences"):
			return tourRow, nil
		case strings.HasPrefix(c.sql, "WITH b AS (SELECT b.id, b.hold_id, b.stripe_customer_id"):
			return `{"found":true,"attempt":0,"open":false,"customer":null,"currency":"EUR","cents":` + cents + `,"extended":1}`, nil
		}
		return inner(c)
	}
	return h, f
}

func recordCalls(h *flowHost) []call {
	var out []call
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "INSERT INTO tb_payments") {
			out = append(out, c)
		}
	}
	return out
}

func TestPayChargesStoredCountsAsLines(t *testing.T) {
	h, f := tourPayHost(t, "", tourEntries(tourOptions, ""), "6000")
	res, _ := serve(payPost("option", "Child", "amount", "1"))
	if _, q := location(t, res); q.Get("step") != "pay" {
		t.Fatalf("step %q", q.Get("step"))
	}
	sc := startCalls(h)
	if len(sc) != 1 || sc[0].args[3] != "" || sc[0].args[4] != int64(2000) || sc[0].args[5] != int64(6000) {
		t.Fatalf("start calls %v", sc)
	}
	reqs := f.calls("POST /v1/checkout/sessions")
	if len(reqs) != 1 {
		t.Fatalf("%d sessions", len(reqs))
	}
	form := reqs[0].Form
	if form.Get("line_items[0][quantity]") != "2" || form.Get("line_items[0][price_data][unit_amount]") != "2500" ||
		form.Get("line_items[1][quantity]") != "1" || form.Get("line_items[1][price_data][unit_amount]") != "1000" ||
		form.Get("line_items[2][quantity]") != "" {
		t.Errorf("lines %v", form)
	}
	if rc := recordCalls(h); len(rc) != 1 || rc[0].args[5] != int64(6000) {
		t.Errorf("record %v", rc)
	}
}

func TestPayWithGiftCardStaysOneLine(t *testing.T) {
	_, f := tourPayHost(t, `,"gift_cents":1000`, tourEntries(tourOptions, ""), "5000")
	res, _ := serve(payPost())
	if _, q := location(t, res); q.Get("step") != "pay" {
		t.Fatalf("step %q", q.Get("step"))
	}
	form := f.calls("POST /v1/checkout/sessions")[0].Form
	if form.Get("line_items[0][quantity]") != "1" || form.Get("line_items[0][price_data][unit_amount]") != "5000" || form.Get("line_items[1][quantity]") != "" {
		t.Errorf("lines %v", form)
	}
}

func TestPayRefusesCountsOfAChangedEntry(t *testing.T) {
	_, f := tourPayHost(t, "", tourEntries(`,"price_options":[{"label":"Adult","price":"25.00"},{"label":"Youth","price":"10.00"}]`, ""), "6000")
	res, _ := serve(payPost())
	if _, q := location(t, res); q.Get("step") != "qty" || len(f.calls("POST /v1/checkout/sessions")) != 0 {
		t.Errorf("step %q", q.Get("step"))
	}
}

func TestPayStepShowsStoredCounts(t *testing.T) {
	h := payPageHost(t, strings.Replace(payBookingJSON("held", "prepaid", tourCounts), `"party":4`, `"party":3`, 1))
	origin := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["schema_slug"] == experienceSchema {
			return tourEntries(tourOptions, ""), nil
		}
		return origin(fn, a)
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb(e) FROM tb_experiences") {
			return tourRow, nil
		}
		return inner(c)
	}
	b := detailsBlock(t, "pay")
	pay, _ := b.Content["pay"].(map[string]any)
	lines, _ := pay["lines"].([]string)
	if len(lines) != 2 || lines[0] != "2 x Adult, "+amountText(2500, "EUR")+" each" || lines[1] != "1 x Child, "+amountText(1000, "EUR")+" each" ||
		pay["amount_text"] != "Guided tour, "+amountText(6000, "EUR") || pay["options"] != nil || pay["button_text"] != "Pay "+amountText(6000, "EUR") {
		t.Fatalf("pay = %v", pay)
	}
	html := markup(renderSection(t, "tb_details", b.Content))
	if !strings.Contains(html, `class="tb-lines"`) || !strings.Contains(html, "<li>2 x Adult, ") || strings.Contains(html, `name="option"`) {
		t.Errorf("markup %s", html)
	}
}
