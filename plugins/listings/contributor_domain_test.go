package main

import (
	"strings"
	"testing"
)

func TestRegistrableDomain(t *testing.T) {
	cases := map[string]string{
		"www.example.co.uk": "example.co.uk",
		"WWW.Example.com.":  "example.com",
		"example.com:8080":  "example.com",
		"co.uk":             "",
		"localhost":         "",
		"192.0.2.1":         "",
	}
	for in, want := range cases {
		if got := registrableDomain(in); got != want {
			t.Errorf("registrableDomain(%q) = %q, want %q", in, got, want)
		}
	}
	if got := websiteDomain("http://192.0.2.1"); got != "" {
		t.Errorf("IP website = %q", got)
	}
	if got := websiteDomain("example.com/x"); got != "example.com" {
		t.Errorf("bare host = %q", got)
	}
	if got := websiteDomain("ftp://example.com"); got != "" {
		t.Errorf("ftp = %q", got)
	}
}

func TestSameRegistrableDomain(t *testing.T) {
	cases := []struct {
		addr, site string
		want       bool
	}{
		{"a@shop.example.co.uk", "https://www.example.co.uk/x", true},
		{"a@other.co.uk", "https://example.co.uk", false},
		{"a@example.com", "", false},
		{"a@example.com", "http://192.0.2.1", false},
		{"nomail", "https://example.com", false},
	}
	for _, c := range cases {
		if got := sameRegistrable(c.addr, c.site); got != c.want {
			t.Errorf("sameRegistrable(%q, %q) = %v", c.addr, c.site, got)
		}
	}
}

func TestRefusedDomains(t *testing.T) {
	if !refused("gmail.com", nil) || !refused("mail.gmail.com", nil) {
		t.Error("shipped domain and its subdomain must be refused")
	}
	if refused("notgmail.com", nil) {
		t.Error("suffix match must respect the label boundary")
	}
	if refused("example.net", nil) || !refused("example.net", []string{"example.net"}) {
		t.Error("extra domains add to the list")
	}
	if !websiteRefused("https://foo.wixsite.com", nil) {
		t.Error("refused website host must be refused")
	}
	if websiteRefused("https://www.example.com", nil) {
		t.Error("ordinary website refused")
	}
	for _, d := range refusedDomains {
		if strings.Contains(d, "@") || d != strings.ToLower(d) {
			t.Errorf("bad refused entry %q", d)
		}
	}
}

func TestMaskAddr(t *testing.T) {
	if got := maskAddr("jo@example.com"); got != "j••••@example.com" {
		t.Errorf("maskAddr = %q", got)
	}
	for _, bad := range []string{"", "@example.com", "jo@", "nomail"} {
		if got := maskAddr(bad); got != "" {
			t.Errorf("maskAddr(%q) = %q", bad, got)
		}
	}
}
