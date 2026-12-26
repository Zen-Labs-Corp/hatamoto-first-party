package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"time"

	"hatamoto.dev/sdk"
)

const (
	maxAlertsPerEmail = 10
	signedFormMaxAge  = 24 * time.Hour
	globalSignupDay   = 500 // sign-ups a day when the host gives no visitor key
)

// seeOther answers 303 to a same-site path.
func seeOther(path string) sdk.HTTPResponse {
	return sdk.HTTPResponse{Status: http.StatusSeeOther, Headers: map[string]string{"Location": path, "Cache-Control": "no-store"}}
}

// alertsBack is the alerts page with a status word or a view token in t.
func alertsBack(s settings, t string) sdk.HTTPResponse {
	return seeOther(alertsPathOf(s) + "?t=" + url.QueryEscape(t))
}

// alertsMessageID is the id of the status line of the alerts section; a sign-up
// result lands on it so the page scrolls to the message and focuses it.
const alertsMessageID = "lst-alerts-message"

// alertsResult is alertsBack for a sign-up outcome, with the fragment of the message.
func alertsResult(s settings, word string) sdk.HTTPResponse {
	r := alertsBack(s, word)
	r.Headers["Location"] += "#" + alertsMessageID
	return r
}

// formBody reads a form post of at most 16 KiB.
func formBody(r sdk.HTTPRequest) (url.Values, bool) {
	if r.BodyB64 != "" || len(r.Body) > maxBodyBytes {
		return nil, false
	}
	v, err := url.ParseQuery(r.Body)
	return v, err == nil
}

// limitHit counts one use of a key today and reports whether it is still
// under max. Only the keyed hash is stored.
func limitHit(kind, keyHash string, max int) (bool, error) {
	n, err := dbExecN(`INSERT INTO lst_alert_limits (key_hash, kind, day, count) VALUES ($1, $2, current_date, 1)
 ON CONFLICT (kind, key_hash, day) DO UPDATE SET count = lst_alert_limits.count + 1 WHERE lst_alert_limits.count < $3`, keyHash, kind, max)
	return n > 0, err
}

// serveAlertSignup is POST /alerts: the sign-up form of a search. Every refusal
// that depends on the email answers like success, so the form cannot be used
// to find out which addresses have alerts.
func serveAlertSignup(r sdk.HTTPRequest) sdk.HTTPResponse {
	form, ok := formBody(r)
	if !ok {
		return plain(http.StatusBadRequest, "bad request")
	}
	key, err := hmacSecret()
	if err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	raw, ok := verifyFilters(key, form.Get("s"))
	var f alertFilters
	if !ok || json.Unmarshal(raw, &f) != nil || f.V != alertSnapshotV {
		return plain(http.StatusBadRequest, "bad request")
	}
	if age := now().Sub(time.Unix(f.IAT, 0)); age > signedFormMaxAge || age < -time.Minute {
		return plain(http.StatusBadRequest, "bad request")
	}
	s := loadSettings()
	freq := form.Get("frequency")
	if freq == "" {
		freq = s.AlertFrequency
	}
	if !slices.Contains([]string{"instant", "daily", "weekly"}, freq) {
		return plain(http.StatusBadRequest, "bad request")
	}
	email := form.Get("email")
	if !validEmail(email) {
		return alertsResult(s, "sent")
	}
	origin := siteOrigin(s)
	if origin == "" {
		logLine("listings: alert sign-up refused, the site address is not set (Settings > General)")
		return alertsResult(s, "no_address")
	}
	if r.AddrKey == "" && r.NetKey == "" {
		// No key from the host: one shared bucket keeps a single client from
		// mailing the whole world.
		under, err := limitHit("glob", keyedHash(key, "glob", ""), globalSignupDay)
		if err != nil {
			return plain(http.StatusServiceUnavailable, "unavailable")
		}
		if !under {
			return alertsResult(s, "limit")
		}
	}
	for _, l := range []struct {
		kind, value string
		max         int
	}{{"addr", r.AddrKey, s.PerVisitorDay}, {"net", r.NetKey, s.PerNetworkDay}} {
		if l.value == "" {
			continue // no grant: only this limit is skipped
		}
		under, err := limitHit(l.kind, keyedHash(key, l.kind, l.value), l.max)
		if err != nil {
			return plain(http.StatusServiceUnavailable, "unavailable")
		}
		if !under {
			return alertsResult(s, "limit")
		}
	}
	tok, err := newToken()
	if err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	// One statement: no pending alert of this mailbox in the last 24 hours and
	// fewer than ten alerts in all.
	created, err := dbExecN(`INSERT INTO lst_alerts (email, email_hash, filters, frequency, token)
 SELECT $1, $2, $3::jsonb, $4, $5
 WHERE NOT EXISTS (SELECT 1 FROM lst_alerts WHERE email_hash = $2 AND status = 'pending' AND created_at > now() - interval '24 hours')
 AND (SELECT count(*) FROM lst_alerts WHERE email_hash = $2) < $6`,
		email, mailboxHash(key, email), string(raw), freq, tok, maxAlertsPerEmail)
	if err != nil {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	if created == 0 {
		return alertsResult(s, "sent")
	}
	// A spent alert budget or a refusal by the mail quota leaves confirm_sent_at
	// null: cron sends it later.
	if alertRoom() <= 0 {
		return alertsResult(s, "sent")
	}
	if err := sendMail(alertConfirmMail(origin, alertRef{Email: email, Token: tok, Site: siteName(origin)})); err != nil {
		logMailStep("alert confirm", err)
	} else {
		countAlertMail()
		if err := dbExec(`UPDATE lst_alerts SET confirm_sent_at = now() WHERE token = $1`, tok); err != nil {
			logLine("listings alert confirm time not stored")
		}
	}
	return alertsResult(s, "sent")
}
