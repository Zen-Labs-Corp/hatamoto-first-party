package main

import (
	"math"
	"os"
	"regexp"
	"strconv"
	"testing"
)

// The past and closed calendar cells carry a 20% grey wash. Their text must
// keep the page ink (never GrayText, which is #808080 on the wash: 3.2:1) so
// it meets WCAG 1.4.3 on a light and on a dark page.

func lin(c float64) float64 {
	c /= 255
	if c <= 0.03928 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func luminance(v float64) float64 { return 0.2126*lin(v) + 0.7152*lin(v) + 0.0722*lin(v) }

func ratio(a, b float64) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func TestCalendarPastClosedContrast(t *testing.T) {
	b, err := os.ReadFile("sections/quotes_calendar_month.html")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`\.hm-quotes-cal-past,\.hm-quotes-cal-closed\{([^}]*)\}`).FindStringSubmatch(string(b))
	if m == nil {
		t.Fatal("past/closed rule not found")
	}
	rule := m[1]
	if regexp.MustCompile(`(?i)(^|;)\s*color:\s*GrayText`).MatchString(rule) {
		t.Fatalf("past/closed cells use GrayText as the text colour: %s", rule)
	}
	w := regexp.MustCompile(`rgba\(128,128,128,([0-9.]+)\)`).FindStringSubmatch(rule)
	if w == nil {
		t.Fatalf("no grey wash in %s", rule)
	}
	alpha, _ := strconv.ParseFloat(w[1], 64)
	if !regexp.MustCompile(`(^|;)color:inherit`).MatchString(rule) {
		t.Fatalf("past/closed text must inherit the page ink: %s", rule)
	}
	// Page ink on the wash over the page background: black on white, white on near-black.
	for _, c := range []struct {
		name    string
		bg, ink float64
	}{{"light", 255, 0}, {"dark", 18, 255}} {
		cell := alpha*128 + (1-alpha)*c.bg
		if r := ratio(c.ink, cell); r < 4.5 {
			t.Errorf("%s: %.2f:1, want >= 4.5", c.name, r)
		}
	}
	// The old text colour fails on the light wash.
	if r := ratio(128, alpha*128+(1-alpha)*255); r >= 4.5 {
		t.Errorf("GrayText check no longer fails (%.2f); the guard is meaningless", r)
	}
}
