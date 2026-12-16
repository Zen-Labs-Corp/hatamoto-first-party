package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// The manage flow lets a donor with running gifts reach Stripe's billing
// portal. The donor proves the address by a mailed single-use link; the answer
// to asking for one never says whether the address is known.

const (
	pathManage     = "/donate/manage"
	manageTTL      = 1800 // seconds a link or session token lives
	manageRateCap  = 30   // link requests per window, site-wide
	manageIPCap    = 5    // link requests per address per window
	manageRateTTL  = 600  // seconds, the window and the per-address marker
	msgManageSent  = "If we have monthly gifts for that address, a link is on its way."
	msgManageEmail = "Enter your email address."
	msgManageBusy  = "Many requests right now. Please try again in a few minutes."

	manageDonorSQL = `SELECT jsonb_build_object('donor_id', COALESCE(max(d.id), 0), 'n', count(s.id))
FROM donors d LEFT JOIN subscriptions s ON s.donor_id = d.id AND s.status IN ('active', 'past_due') WHERE d.email_lc = lower($1::text)`
)

// randRead is the random source of tokens; tests swap it.
var randRead = rand.Read

var tokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// newToken is 32 random bytes as 43 base64url characters.
func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := randRead(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// tokenKey is the kv key of a token; kind is "link" or "sess". Only the hash
// of the token is stored.
func tokenKey(kind, tok string) string { return "manage:" + kind + ":" + sha256Hex(tok) }

// manageRateReached counts one link request in this 10-minute window.
func manageRateReached() (bool, error) {
	return counterReached("manage:rate:"+strconv.FormatInt(now().UTC().Unix()/manageRateTTL, 10), manageRateCap, manageRateTTL)
}

// serveManageLink is POST /manage/link. Whatever the address, the same
// database and kv calls run and the same page comes back; only the mail
// differs, and only for a donor with running gifts.
func serveManageLink(r sdk.HTTPRequest) sdk.HTTPResponse {
	if _, ok := loadSettings(); !ok {
		return messagePage(http.StatusServiceUnavailable, "Try again later", msgProvider, pathManage, "Back")
	}
	origin := siteOrigin()
	if origin == "" {
		logWarn(msgNoSiteLog)
		return messagePage(http.StatusServiceUnavailable, "Try again later", msgNoSite, pathManage, "Back")
	}
	v, code := parseForm(r, origin)
	if code != 0 {
		return plain(code, http.StatusText(code))
	}
	sent := messagePage(http.StatusOK, "Check your email", msgManageSent, pathManage, "Back")
	if formValue(v, "website") != "" { // the honeypot
		return sent
	}
	email := formValue(v, "email")
	if !emailRe.MatchString(email) {
		return messagePage(http.StatusBadRequest, "Check your email address", msgManageEmail, pathManage, "Back")
	}
	if capped, err := ipCapReached("manage:ip", r.AddrKey, manageIPCap); err != nil {
		logWarn("manage ip rate " + hostCode(err))
	} else if capped {
		return messagePage(http.StatusTooManyRequests, "Try again later", msgManageBusy, pathManage, "Back")
	}
	if capped, err := manageRateReached(); err != nil {
		logWarn("manage rate " + hostCode(err))
	} else if capped {
		return messagePage(http.StatusTooManyRequests, "Try again later", msgManageBusy, pathManage, "Back")
	}

	var who struct {
		DonorID int64 `json:"donor_id"`
		N       int   `json:"n"`
	}
	if err := dbJSON(manageDonorSQL, &who, email); err != nil {
		logWarn("manage lookup " + hostCode(err))
		return sent
	}
	addr := "manage:addr:" + sha256Hex(strings.ToLower(email))
	var marker struct {
		Found bool `json:"found"`
	}
	if err := callHost(sdk.FnKVGet, map[string]any{"key": addr}, &marker); err != nil {
		logWarn("manage marker " + hostCode(err))
	}
	if err := callHost(sdk.FnKVSet, map[string]any{"key": addr, "value": "1", "ttl_seconds": manageRateTTL}, nil); err != nil {
		logWarn("manage marker " + hostCode(err))
	}
	tok, err := newToken()
	if err != nil {
		logWarn("manage token")
		return sent
	}
	if err := callHost(sdk.FnKVSet, map[string]any{"key": tokenKey("link", tok),
		"value": map[string]int64{"donor_id": who.DonorID}, "ttl_seconds": manageTTL}, nil); err != nil {
		logWarn("manage token " + hostCode(err))
		return sent
	}
	if who.DonorID > 0 && who.N > 0 && !marker.Found {
		text := "Open this link to manage your gifts: " + origin + pathManage + "?t=" + tok +
			"\n\nThe link is valid for 30 minutes and works once. If you did not ask for it, ignore this email.\n"
		if err := sendMail(outMail{To: email, Subject: "Your link to manage your gifts", Text: text}); err != nil {
			logMailStep("manage link", err)
		}
	}
	return sent
}

// messagePage is a plain HTML page with one message and one link back. It has
// no script and no inline style; everything echoed is escaped.
func messagePage(status int, title, text, href, linkText string) sdk.HTTPResponse {
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	b.WriteString("<title>" + html.EscapeString(title) + "</title>\n</head>\n<body>\n<main>\n")
	b.WriteString("<h1>" + html.EscapeString(title) + "</h1>\n<p>" + html.EscapeString(text) + "</p>\n")
	b.WriteString("<p><a href=\"" + html.EscapeString(href) + "\">" + html.EscapeString(linkText) + "</a></p>\n</main>\n</body>\n</html>\n")
	return sdk.HTTPResponse{Status: status, Headers: map[string]string{
		"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store", "Referrer-Policy": "no-referrer"}, Body: b.String()}
}
