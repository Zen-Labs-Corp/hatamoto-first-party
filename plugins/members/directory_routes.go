package main

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"hatamoto.dev/sdk"
)

// The listing form posts to POST /prefs with a `directory` field: the plugin
// is at the SDK's 64-route limit, so the directory shares the route (as the
// certificate name does) instead of declaring /directory/profile and
// /directory/withdraw. serveDirectory is called by servePrefs once the CSRF
// token and the session are checked.

const listingBack = pathAccount + "#listing"

var phoneRe = regexp.MustCompile(`^[0-9 +().-]{3,40}$`)

// serveDirectory answers a /prefs post whose directory field is "profile"
// (save my listing) or "withdraw" (consent withdrawn, listing removed).
func serveDirectory(form url.Values, sess *session) sdk.HTTPResponse {
	// Withdrawing needs neither a current plan nor the directory switched on.
	if form.Get("directory") == "withdraw" {
		if err := withdrawListing(sess.MemberID); err != nil {
			logWarn("directory: withdraw " + hostCode(err))
			return plain(http.StatusServiceUnavailable, "try again later")
		}
		logEvent(sess.MemberID, "prefs", "listing_withdrawn")
		return see(listingBack)
	}
	s, err := loadSettings()
	if err != nil {
		logWarn("directory: settings " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if !s.DirectoryEnabled {
		return plain(http.StatusNotFound, "not found")
	}
	if form.Get("directory") != "profile" {
		return plain(http.StatusBadRequest, "bad request")
	}
	if !canList(directoryViewer(sess, s)) {
		return see(pathAccount + "?listing=not_eligible#listing")
	}
	name := strings.TrimSpace(form.Get("listing_name"))
	if name == "" || len([]rune(name)) > 120 {
		return plain(http.StatusBadRequest, "bad request")
	}
	values, ok := listingValues(form, normaliseFields(s.DirectoryFields))
	if !ok {
		return plain(http.StatusBadRequest, "bad request")
	}
	switch err := saveListing(sess.MemberID, name, values, form.Get("consent") == "1", s); {
	case errors.Is(err, errConsentNeeded), errors.Is(err, errListingName):
		return plain(http.StatusBadRequest, "bad request")
	case err != nil:
		logWarn("directory: save " + hostCode(err))
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	logEvent(sess.MemberID, "prefs", "listing_saved")
	return see(listingBack)
}

// listingValues reads and checks the posted v_<key> values against the
// field list. Empty values are dropped; a value that breaks its field's rule
// refuses the whole form.
func listingValues(form url.Values, d dirFields) ([]listingValue, bool) {
	var out []listingValue
	for _, f := range d.listing() {
		var seen []string
		for _, raw := range form["v_"+f.Key] {
			v := strings.TrimSpace(raw)
			if v == "" {
				continue
			}
			v, ok := cleanListingValue(f, v)
			if !ok {
				return nil, false
			}
			if !slices.Contains(seen, v) {
				seen = append(seen, v)
			}
		}
		if len(seen) > 1 && f.Kind != "multi_select" {
			return nil, false
		}
		for _, v := range seen {
			out = append(out, listingValue{Key: f.Key, Value: v})
		}
	}
	return out, true
}

// cleanListingValue applies the rule of a field's kind.
func cleanListingValue(f directoryField, v string) (string, bool) {
	n := len([]rune(v))
	switch f.Kind {
	case "text":
		return v, n <= 300
	case "long_text":
		return v, n <= 2000
	case "url":
		return v, n <= 300 && httpURL(v)
	case "email":
		e, ok := normEmail(v)
		return e, ok
	case "phone":
		return v, phoneRe.MatchString(v)
	case "select", "multi_select":
		return v, slices.Contains(f.Options, v)
	}
	return "", false
}
