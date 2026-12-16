package main

import (
	"net/url"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/publicsuffix"
)

// refusedDomains are free-mail, social and site-builder hosts that never
// receive a claim code. Plain domains; a match is "equal or subdomain of".
var refusedDomains = []string{
	"gmail.com", "googlemail.com", "yahoo.com", "yahoo.co.uk", "ymail.com",
	"hotmail.com", "hotmail.co.uk", "outlook.com", "live.com", "msn.com",
	"icloud.com", "me.com", "mac.com", "aol.com", "proton.me", "protonmail.com",
	"gmx.com", "gmx.net", "gmx.de", "web.de", "mail.com", "yandex.com",
	"zoho.com", "fastmail.com", "facebook.com", "instagram.com",
	"linkedin.com", "twitter.com", "x.com", "tiktok.com", "google.com",
	"wixsite.com", "wix.com", "squarespace.com", "weebly.com",
	"wordpress.com", "blogspot.com", "godaddysites.com", "webflow.io",
	"carrd.co", "linktr.ee", "business.site", "github.io", "netlify.app",
	"vercel.app",
}

// hostOnly lower-cases a host and strips a trailing dot and a port.
func hostOnly(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if i := strings.LastIndex(host, ":"); i >= 0 && !strings.Contains(host[i:], "]") {
		host = host[:i]
	}
	return strings.TrimSuffix(host, ".")
}

// registrableDomain returns the eTLD+1 of host, or "" for an IP, a public
// suffix alone, a single label or any parse error.
func registrableDomain(host string) string {
	host = hostOnly(host)
	if host == "" || !strings.Contains(host, ".") {
		return ""
	}
	d, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return ""
	}
	return d
}

// websiteHost extracts the lower-case host of an http(s) URL or bare host.
func websiteHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return hostOnly(u.Host)
}

// websiteDomain is the registrable domain of a website URL ("" when none).
func websiteDomain(raw string) string {
	return registrableDomain(websiteHost(raw))
}

// emailDomain returns the lower-case part after the last "@".
func emailDomain(addr string) string {
	i := strings.LastIndex(addr, "@")
	if i < 0 {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(addr[i+1:]))
}

// refused reports whether domain equals or is a subdomain of a shipped or
// extra refused domain.
func refused(domain string, extra []string) bool {
	domain = hostOnly(domain)
	if domain == "" {
		return false
	}
	for _, list := range [][]string{refusedDomains, extra} {
		for _, d := range list {
			if d != "" && (domain == d || strings.HasSuffix(domain, "."+d)) {
				return true
			}
		}
	}
	return false
}

// websiteRefused reports whether the website host itself is refused.
func websiteRefused(raw string, extra []string) bool {
	h := websiteHost(raw)
	return h != "" && (refused(h, extra) || refused(registrableDomain(h), extra))
}

// sameRegistrable reports whether the address's registrable domain equals the
// website's (and both exist).
func sameRegistrable(addr, website string) bool {
	w := websiteDomain(website)
	return w != "" && registrableDomain(emailDomain(addr)) == w
}

// maskAddr shows the first rune and the domain: "j••••@example.com".
func maskAddr(addr string) string {
	i := strings.LastIndex(addr, "@")
	if i < 1 || i == len(addr)-1 {
		return ""
	}
	r, _ := utf8.DecodeRuneInString(addr)
	return string(r) + "••••@" + addr[i+1:]
}
