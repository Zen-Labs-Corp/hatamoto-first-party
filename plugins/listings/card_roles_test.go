package main

import (
	"reflect"
	"testing"
)

func jobAttrs() map[string]any {
	return map[string]any{"company_name": "Tinsmith Labs", "location": "Leeds", "workplace": "remote", "employment_type": "FULL_TIME",
		"salary_min": 45000.0, "salary_max": 60000.0, "salary_currency": "GBP", "salary_period": "YEAR"}
}

func TestCardForJobAttributes(t *testing.T) {
	s := defaultSettings()
	got := cardFor(jobAttrs(), s, facetsFor(jobAttrs()))
	want := &entryCard{Company: "Tinsmith Labs", Place: "Leeds", Chips: []string{"Remote", "Full time"}, Period: "year"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("card = %+v, want %+v", got, want)
	}
}

func TestCardForTownWinsAndNoRolesIsNil(t *testing.T) {
	s := defaultSettings()
	a := map[string]any{"town": "Bath", "location": "Leeds"}
	if c := cardFor(a, s, facetsFor(a)); c == nil || c.Place != "Bath" {
		t.Errorf("card = %+v", c)
	}
	b := map[string]any{"price": 425000.0, "bedrooms": 3.0}
	if c := cardFor(b, s, facetsFor(b)); c != nil {
		t.Errorf("card = %+v, want nil", c)
	}
}

func TestRolePrice(t *testing.T) {
	m, cur := rolePrice(facetsFor(jobAttrs()))
	if m == nil || *m != 4500000 || cur != "GBP" {
		t.Errorf("price = %v %q", deref(m), cur)
	}
	if m, _ := rolePrice(facetsFor(map[string]any{"salary_max": 20.5, "salary_currency": "eur"})); m == nil || *m != 2050 {
		t.Errorf("max only = %v", deref(m))
	}
	if m, _ := rolePrice(facetsFor(map[string]any{"price": 5.0})); m != nil {
		t.Errorf("no role = %v", deref(m))
	}
}
