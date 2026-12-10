package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestLikePattern(t *testing.T) {
	for in, want := range map[string]string{
		"":         "",
		"   ":      "",
		"lea":      "%lea%",
		" Lea ":    "%Lea%",
		`50%_off\`: `%50\%\_off\\%`,
		"a_b":      `%a\_b%`,
		"é":        "%é%",
	} {
		if got := likePattern(in); got != want {
			t.Errorf("likePattern(%q) = %q, want %q", in, got, want)
		}
	}
	if got := likePattern(strings.Repeat("é", 100)); got != "%"+strings.Repeat("é", 80)+"%" {
		t.Errorf("a long search is not cut to 80 characters: %d runes", len([]rune(got)))
	}
}

func TestCustomerAddValidation(t *testing.T) {
	h := newFakeHost(t)
	for name, body := range map[string]string{
		"no name":     `{"email":"lea@example.test"}`,
		"blank name":  `{"name":"  ","email":"lea@example.test"}`,
		"long name":   `{"name":"` + strings.Repeat("x", 121) + `","email":"lea@example.test"}`,
		"no email":    `{"name":"Lea"}`,
		"bad email":   `{"name":"Lea","email":"lea"}`,
		"long phone":  `{"name":"Lea","email":"lea@example.test","phone":"` + strings.Repeat("1", 41) + `"}`,
		"unknown key": `{"name":"Lea","email":"lea@example.test","admin":true}`,
		"not json":    `name=Lea`,
	} {
		if code, _ := adminPost(t, "/admin/customers", nil, asEditor, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for refused bodies", len(h.calls))
	}
}

func TestCustomersSQLGuardWords(t *testing.T) {
	assertGuardWords(t, customersSQL)
	assertGuardWords(t, customerSQL)
	assertGuardWords(t, addCustomerSQL)
}

func TestCustomersBadAfter(t *testing.T) {
	newFakeHost(t)
	for _, a := range []string{"x", "0", "-3"} {
		if code, _ := adminGet(t, "/admin/customers", nil, asEditor, map[string][]string{"after": {a}}); code != http.StatusBadRequest {
			t.Errorf("after %q: %d, want 400", a, code)
		}
	}
}
