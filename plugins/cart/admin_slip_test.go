package main

import (
	"strings"
	"testing"
)

// A back-ordered line carries its text on the slip, with or without prices.
func TestSlipBackorder(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == sqlBackorderTexts {
			if a, _ := c.args[0].(string); !strings.Contains(a, `"k":"moss"`) || strings.Contains(a, "p2") {
				t.Errorf("texts asked for %s", a)
			}
			return `{"p1/moss":"Ships in May"}`, nil
		}
		return "null", nil
	}
	o := &adminOrder{Lines: []adminLine{
		{orderLine: orderLine{ProductID: "p1", VariantKey: "moss", Name: "Tea towel", Qty: 1, Unit: 1400, Backordered: true}},
		{orderLine: orderLine{ProductID: "p2", Name: "Mug", Qty: 1, Unit: 500}},
	}}
	for _, hide := range []bool{false, true} {
		s := buildSlip(o, "HL-1", hide)
		if s.Lines[0].Backorder != "Ships in May" || s.Lines[1].Backorder != "" {
			t.Errorf("hide=%v lines = %+v", hide, s.Lines)
		}
		if hide && (s.Lines[0].Unit != nil || s.Totals != nil) {
			t.Error("a hidden-price slip holds a price")
		}
	}
	// No text of its own: the plain word.
	h.answer = func(call) (string, error) { return `{}`, nil }
	if s := buildSlip(o, "HL-1", true); s.Lines[0].Backorder != "Back-ordered" {
		t.Errorf("fallback = %q", s.Lines[0].Backorder)
	}
}
