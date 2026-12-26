package main

import (
	"fmt"
	"strings"
	"testing"
)

const tourRow = `{"id":4,"code":"tour","name":"Guided tour","service_id":1,"area_id":7,"weekdays":[5],"times":["19:30"],"online":true}`

// tourEntries is the published entry of tourRow; opts and extra are spliced
// into its attributes (JSON members, each starting with a comma).
func tourEntries(opts, extra string) string {
	return `{"items":[{"slug":"t","name":"Guided tour","status":"published","attributes":{"code":"tour","price_per_person":"25.00","guests_min":1,"guests_max":6,"duration_minutes":120` + opts + extra + `}}],"next_cursor":null}`
}

const tourOptions = `,"price_options":[{"label":"Adult","price":"25.00"},{"label":"Child","price":"10.00"}]`
const tourConfirm = `,"confirm_text":"I am 18 or over"`

// tourBooking is a held experience booking of party 3 whose details are not saved yet.
func tourBooking(kind, extra string) string {
	return bookingJSON("held", fmt.Sprintf(`,"pay_kind":%q,"pay_cents":7500,"per_guest_cents":2500,"currency":"EUR","experience_id":4,"experience_name":"Guided tour","experience_code":"tour"%s`, kind, extra))
}

func tourHost(t *testing.T, booking, entries string) *flowHost {
	h := newFlowHost(t, nil)
	h.settings = `{"timezone":"Europe/Lisbon"}`
	h.booking = strings.Replace(booking, `"party":4`, `"party":3`, 1)
	origin := h.entities
	h.entities = func(fn string, a map[string]any) (string, error) {
		if a["schema_slug"] == experienceSchema {
			return entries, nil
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
	return h
}

func TestDetailsQtyRows(t *testing.T) {
	tourHost(t, tourBooking("prepaid", ""), tourEntries(tourOptions, tourConfirm))
	b := detailsBlock(t, "")
	if b.Type != "tb_details" {
		t.Fatalf("block %s", b.Type)
	}
	q, _ := b.Content["qty"].(map[string]any)
	rows, _ := q["rows"].([]map[string]any)
	if len(rows) != 2 || rows[0]["label"] != "Adult" || rows[0]["value"] != 3 || rows[0]["price_text"] != amountText(2500, "EUR")+" each" ||
		rows[1]["label"] != "Child" || rows[1]["value"] != 0 || rows[1]["price_text"] != amountText(1000, "EUR")+" each" || q["max"] != 3 {
		t.Fatalf("qty = %v", q)
	}
	if b.Content["confirm_exp_text"] != "I am 18 or over" {
		t.Errorf("confirm_exp_text = %v", b.Content["confirm_exp_text"])
	}
	html := markup(renderSection(t, "tb_details", b.Content))
	for _, want := range []string{`name="qty_1"`, `name="qty_2"`, `name="confirm_exp" value="1" required`, `I am 18 or over`, `max="3"`} {
		if !strings.Contains(html, want) {
			t.Errorf("form lacks %q in %s", want, html)
		}
	}
	if strings.Index(html, `name="qty_2"`) > strings.Index(html, `name="confirm_exp"`) {
		t.Error("the experience tick must come after the quantity rows")
	}
	if strings.Contains(html, "<script") {
		t.Error("script in the form")
	}
}

func TestDetailsBothTicks(t *testing.T) {
	tourHost(t, tourBooking("prepaid", `,"confirm_text":"I accept the terms"`), tourEntries(tourOptions, tourConfirm))
	html := markup(renderSection(t, "tb_details", detailsBlock(t, "").Content))
	i, j := strings.Index(html, `name="confirm" value="1"`), strings.Index(html, `name="confirm_exp" value="1"`)
	if i < 0 || j < 0 || i > j {
		t.Errorf("service tick %d, experience tick %d in %s", i, j, html)
	}
}

func TestDetailsExperienceWithoutExtras(t *testing.T) {
	tourHost(t, tourBooking("prepaid", ""), tourEntries("", ""))
	c := detailsBlock(t, "").Content
	if _, ok := c["qty"]; ok {
		t.Error("qty rows for an entry without price options")
	}
	if _, ok := c["confirm_exp_text"]; ok {
		t.Error("experience tick without a confirm text")
	}
	// A free experience booking shows the tick but no rows.
	tourHost(t, tourBooking("none", ""), tourEntries(tourOptions, tourConfirm))
	c = detailsBlock(t, "").Content
	if _, ok := c["qty"]; ok || c["confirm_exp_text"] == nil {
		t.Errorf("free booking content = %v", c)
	}
}

func TestDetailsUnreadableExperience(t *testing.T) {
	h := tourHost(t, tourBooking("prepaid", ""), tourEntries(tourOptions, tourConfirm))
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb(e) FROM tb_experiences") {
			return "null", nil
		}
		return inner(c)
	}
	out, err := pageFilter(pageIn("/reserve/details", map[string]string{"t": payTok}))
	if err != nil {
		t.Fatal(err)
	}
	if placed(t, out, "tb_notice").Content["title"] != "Something went wrong" {
		t.Error("an unreadable experience must show the notice")
	}
}

func TestDetailsOrdinaryBookingHasNoExperienceFields(t *testing.T) {
	h := newFlowHost(t, nil)
	h.settings = `{"timezone":"Europe/Lisbon"}`
	h.booking = bookingJSON("held", "")
	c := detailsBlock(t, "").Content
	for _, k := range []string{"qty", "confirm_exp_text"} {
		if _, ok := c[k]; ok {
			t.Errorf("%s on an ordinary booking", k)
		}
	}
}
