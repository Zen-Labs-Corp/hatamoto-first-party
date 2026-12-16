package main

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func goodReview() url.Values {
	return url.Values{
		"e": {"e1"}, "stars": {"4"}, "text": {strings.Repeat("Lovely visit. ", 5)}, "month": {"2026-11"},
		"name": {"Sam"}, "email": {"Sam@Example.com"}, "declare": {"1"},
	}
}

func TestReadReviewFormValid(t *testing.T) {
	newFakeHost(t)
	in, errs := readReviewForm(goodReview(), defaultSettings())
	if len(errs) != 0 {
		t.Fatalf("errors = %v", errs)
	}
	if in.Entry != "e1" || in.Stars != 4 || in.Email != "sam@example.com" || in.Name != "Sam" || !in.Declared || in.Month != "2026-11" {
		t.Errorf("input = %+v", in)
	}
}

func TestReadReviewFormErrors(t *testing.T) {
	newFakeHost(t) // clock: 2027-01-01
	s := defaultSettings()
	cases := []struct {
		name string
		set  func(v url.Values)
		want string
	}{
		{"entry", func(v url.Values) { v.Set("e", "bad id!") }, "entry"},
		{"stars zero", func(v url.Values) { v.Set("stars", "0") }, "stars"},
		{"stars six", func(v url.Values) { v.Set("stars", "6") }, "stars"},
		{"stars text", func(v url.Values) { v.Set("stars", "x") }, "stars"},
		{"stars missing", func(v url.Values) { v.Del("stars") }, "stars"},
		{"short", func(v url.Values) { v.Set("text", "Too short") }, "text_short"},
		{"long", func(v url.Values) { v.Set("text", strings.Repeat("a", 2001)) }, "text_long"},
		{"declare missing", func(v url.Values) { v.Del("declare") }, "declare"},
		{"declare wrong", func(v url.Values) { v.Set("declare", "on") }, "declare"},
		{"link text", func(v url.Values) { v.Set("text", strings.Repeat("a", 60)+" visit www.example.com") }, "link"},
		{"link scheme", func(v url.Values) { v.Set("text", strings.Repeat("a", 60)+" https://x") }, "link"},
		{"link domain", func(v url.Values) { v.Set("text", strings.Repeat("a", 60)+" see example.com now") }, "link"},
		{"link name", func(v url.Values) { v.Set("name", "shop.example.com") }, "link"},
		{"month future", func(v url.Values) { v.Set("month", "2027-02") }, "month"},
		{"month old", func(v url.Values) { v.Set("month", "2023-12") }, "month"},
		{"month shape", func(v url.Values) { v.Set("month", "2026-13") }, "month"},
		{"name empty", func(v url.Values) { v.Set("name", "  ") }, "name"},
		{"name long", func(v url.Values) { v.Set("name", strings.Repeat("n", 61)) }, "name"},
		{"name at", func(v url.Values) { v.Set("name", "sam@home") }, "name"},
		{"email empty", func(v url.Values) { v.Set("email", "") }, "email"},
		{"email no dot", func(v url.Values) { v.Set("email", "sam@example") }, "email"},
		{"email two at", func(v url.Values) { v.Set("email", "a@b@example.com") }, "email"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := goodReview()
			c.set(v)
			if _, errs := readReviewForm(v, s); !slices.Contains(errs, c.want) {
				t.Errorf("errors = %v, want %q", errs, c.want)
			}
		})
	}
}

func TestReadReviewFormLengthLimits(t *testing.T) {
	newFakeHost(t)
	s := defaultSettings()
	for n, want := range map[int]bool{49: false, 50: true, 2000: true, 2001: false} {
		v := goodReview()
		v.Set("text", strings.Repeat("é", n))
		if _, errs := readReviewForm(v, s); (len(errs) == 0) != want {
			t.Errorf("%d runes: errors = %v", n, errs)
		}
	}
	v := goodReview()
	v.Set("text", strings.Repeat("a", 60)+" e.g. great")
	if _, errs := readReviewForm(v, s); len(errs) != 0 {
		t.Errorf("e.g. is not a link: %v", errs)
	}
}

func TestReviewMonths(t *testing.T) {
	got := reviewMonths(time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC))
	if len(got) != 24 || got[0] != (reviewMonth{"2027-01", "Jan 2027"}) || got[1].V != "2026-12" || got[23].V != "2025-02" {
		t.Errorf("months = %v", got)
	}
}
