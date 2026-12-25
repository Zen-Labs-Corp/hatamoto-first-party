package main

import "testing"

func TestTaxType(t *testing.T) {
	for country, want := range map[string]string{"DE": "eu_vat", "GR": "eu_vat", "GB": "gb_vat", "CH": "ch_vat", "NO": "no_vat", "IS": "is_vat"} {
		if got, ok := taxType(country); !ok || got != want {
			t.Errorf("taxType(%s) = %q %v, want %q", country, got, ok, want)
		}
	}
	for _, country := range []string{"US", "JP", "", "XX"} {
		if got, ok := taxType(country); ok {
			t.Errorf("taxType(%s) = %q, want none", country, got)
		}
	}
	for _, c := range countries {
		if len(c.Code) != 2 {
			t.Errorf("country code %q", c.Code)
		}
	}
	if _, ok := countryName("DE"); !ok {
		t.Error("DE is not in the list")
	}
	if _, ok := countryName("ZZ"); ok {
		t.Error("ZZ is in the list")
	}
}

func TestNormTaxNumber(t *testing.T) {
	for _, c := range []struct{ country, in, want string }{
		{"DE", " de 123.456-789 ", "DE123456789"},
		{"DE", "123456789", "DE123456789"},
		{"GR", "123456789", "EL123456789"},
		{"GR", "EL123456789", "EL123456789"},
		{"GB", "gb 123 4567 89", "GB123456789"},
		{"CH", "CHE-123.456.789 MWST", "CHE-123.456.789 MWST"},
		{"CH", "123456789", "CHE-123.456.789 MWST"},
		{"NO", "123 456 789", "123456789MVA"},
		{"NO", "123456789MVA", "123456789MVA"},
		{"IS", "is12345", "12345"},
		{"US", "12-3456789", "123456789"},
	} {
		if got := normTaxNumber(c.country, c.in); got != c.want {
			t.Errorf("normTaxNumber(%s, %q) = %q, want %q", c.country, c.in, got, c.want)
		}
	}
}
