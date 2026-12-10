package cartmath

import "testing"

func TestSubtotal(t *testing.T) {
	lines := []Line{{Unit: 1400, Qty: 1, OK: true}, {Unit: 750, Qty: 2, OK: true}, {Unit: 999, Qty: 5}}
	if got := Subtotal(lines); got != 2900 || Full(got, "GBP") != "£29.00" {
		t.Errorf("Subtotal = %d (%s)", got, Full(got, "GBP"))
	}
	if got := Subtotal(nil); got != 0 {
		t.Errorf("empty Subtotal = %d", got)
	}
	// Three lines of 0.10 sum in minor units without drift.
	dime, _ := MinorUnits("0.10", "GBP")
	if got := Subtotal([]Line{{dime, 1, true}, {dime, 1, true}, {dime, 1, true}}); got != 30 {
		t.Errorf("3 x 0.10 = %d, want 30", got)
	}
}

func TestGap(t *testing.T) {
	if g, ok := Gap(2900, 5000, true); !ok || g != 2100 || Short(g, "GBP") != "£21" {
		t.Errorf("Gap = %d,%v", g, ok)
	}
	for _, c := range []struct {
		sub, thr int64
		ok       bool
	}{{2900, 5000, false}, {2900, 0, true}, {2900, -1, true}, {5000, 5000, true}, {6000, 5000, true}} {
		if g, ok := Gap(c.sub, c.thr, c.ok); ok || g != 0 {
			t.Errorf("Gap(%v) = %d,%v, want none", c, g, ok)
		}
	}
}
