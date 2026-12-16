package main

import "testing"

func TestKindFor(t *testing.T) {
	s := defaultSettings()
	cases := []struct {
		slug   string
		fields map[string]any
		want   string
	}{
		{"listing-finance", nil, "finance"},
		{"listing-part-exchange", nil, "part_exchange"},
		{"listing-enquiry", map[string]any{"kind": "test_drive"}, "test_drive"},
		{s.EnquiryForm, nil, ""},
		{"listing-finance", map[string]any{"kind": "Bad Kind!"}, "finance"},
		{"listing-9x", nil, "enquiry"},
		{" listing-finance ", map[string]any{"kind": 5}, "finance"},
	}
	for _, c := range cases {
		if got := kindFor(s, c.slug, c.fields); got != c.want {
			t.Errorf("kindFor(%q, %v) = %q, want %q", c.slug, c.fields, got, c.want)
		}
	}
}

func TestIsEnquiryForm(t *testing.T) {
	s := defaultSettings()
	s.EnquiryForm = "ask"
	for slug, want := range map[string]bool{
		"listing-": false, "contact": false, "": false,
		" listing-finance ": true, "ask": true, "listing-x": true,
	} {
		if got := isEnquiryForm(s, slug); got != want {
			t.Errorf("isEnquiryForm(%q) = %v, want %v", slug, got, want)
		}
	}
}

func TestKindTitle(t *testing.T) {
	for in, want := range map[string]string{"site_visit": "Site visit", "finance": "Finance", "": ""} {
		if got := kindTitle(in); got != want {
			t.Errorf("kindTitle(%q) = %q, want %q", in, got, want)
		}
	}
}
