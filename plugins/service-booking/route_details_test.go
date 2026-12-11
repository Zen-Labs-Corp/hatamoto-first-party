package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestGuestFrom(t *testing.T) {
	ok := func() url.Values {
		return url.Values{"name": {" Ana Lopez "}, "email": {"ana@example.test"}, "phone": {"+44 7700 900000"}, "policy": {"1"}, "optin": {"1"}}
	}
	g, good := guestFrom(ok())
	if !good || g.Name != "Ana Lopez" || g.Email != "ana@example.test" || !g.OptIn {
		t.Fatalf("valid form = %+v, %v", g, good)
	}
	for name, edit := range map[string]func(url.Values){
		"no name":      func(v url.Values) { v.Set("name", "") },
		"control name": func(v url.Values) { v.Set("name", "A\x00b") },
		"long name":    func(v url.Values) { v.Set("name", strings.Repeat("a", 101)) },
		"no email":     func(v url.Values) { v.Set("email", "") },
		"bad email":    func(v url.Values) { v.Set("email", "ana@") },
		"long phone":   func(v url.Values) { v.Set("phone", strings.Repeat("1", 41)) },
		"no policy":    func(v url.Values) { v.Del("policy") },
		"policy off":   func(v url.Values) { v.Set("policy", "0") },
	} {
		v := ok()
		edit(v)
		if _, good := guestFrom(v); good {
			t.Errorf("%s passed", name)
		}
	}
	v := ok()
	v.Del("optin")
	if g, _ := guestFrom(v); g.OptIn {
		t.Error("opt-in is on without the box")
	}
}
