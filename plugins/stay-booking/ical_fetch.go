package main

import (
	"net/url"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// icalHosts are the channel hosts a feed may live on: the iCal part of the
// allowed_hosts of plugin.json (contract section 3). "*.x" means subdomains of
// x only.
var icalHosts = []string{"*.booking.com", "*.airbnb.com", "*.expedia.com", "*.vrbo.com", "calendar.google.com", "outlook.office365.com", "*.icloud.com"}

// maxFeedURL is the longest feed address kept.
const maxFeedURL = 2048

// feedHostOK reports whether host is one of icalHosts. The apex of a wildcard
// entry is not allowed.
func feedHostOK(host string) bool {
	host = strings.ToLower(host)
	for _, h := range icalHosts {
		if rest, wild := strings.CutPrefix(h, "*."); wild {
			if strings.HasSuffix(host, "."+rest) && len(host) > len(rest)+1 {
				return true
			}
		} else if host == h {
			return true
		}
	}
	return false
}

// feedURLOK reports whether raw is an https address on an allowed channel host
// without user info or port.
func feedURLOK(raw string) bool {
	if len(raw) > maxFeedURL {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.User == nil && u.Opaque == "" &&
		u.Host != "" && u.Host == u.Hostname() && feedHostOK(u.Hostname())
}

// fetchICal reads one feed. The reason is a short fixed text without the
// address, "" when body holds a calendar; "no time" means the budget ran out
// before the call started.
func fetchICal(rawURL string, dl deadline) (body, reason string) {
	if !feedURLOK(rawURL) {
		return "", "the address is not allowed"
	}
	ms := dl.left()
	if ms < minCallLeftMS {
		return "", reasonNoTime
	}
	var res struct {
		Status    int    `json:"status"`
		Body      string `json:"body"`
		Truncated bool   `json:"truncated"`
	}
	err := callHost(sdk.FnHTTPFetch, map[string]any{
		"method": "GET", "url": rawURL, "timeout_ms": min(ms, callTimeoutMS),
		"headers": map[string]string{"User-Agent": "hatamoto-stay-booking", "Accept": "text/calendar"},
	}, &res)
	switch {
	case err != nil:
		return "", "the address could not be fetched"
	case res.Truncated || len(res.Body) > maxFetchAnswer:
		return "", "the answer was too large"
	case res.Status != 200:
		return "", "the answer was status " + strconv.Itoa(res.Status)
	case !strings.Contains(res.Body, "BEGIN:VCALENDAR"):
		return "", "the answer was not a calendar"
	}
	return res.Body, ""
}

const reasonNoTime = "no time"
