package main

import (
	"encoding/json"
	"net/url"
)

// checkinURL is the online check-in link: the same string in the pre-arrival
// email, on the guest's pages (origin "") and on the desk.
func checkinURL(origin, tok string) string {
	return origin + pathCheckIn + "?" + qToken + "=" + url.QueryEscape(tok)
}

// checkinLinker signs check-in links for one request. The settings and the
// signing key are read once; any failure there means no link (fail open).
type checkinLinker struct {
	on         bool // a registration form is chosen and the key was read
	days       int  // checkin_days_before: how long before arrival the email goes out
	key        []byte
	today      string // hotel date, YYYY-MM-DD
	origin     string // site origin, read on first use
	originRead bool
}

// newCheckinLinker reads the check-in settings and the signing key.
func newCheckinLinker(today string) *checkinLinker {
	l := &checkinLinker{today: today}
	cs, ok := loadCheckinSettings()
	if !ok || cs.Preset == "off" {
		return l
	}
	key, err := hmacSecret()
	if err != nil {
		return l
	}
	l.on, l.days, l.key = true, cs.DaysBefore, key
	return l
}

// eligible is the rule of checkinView.usable: confirmed or arrived, and today
// not after the check-out day.
func (l *checkinLinker) eligible(secret, status, checkOut string) bool {
	return l.on && secret != "" && (status == "confirmed" || status == "arrived") && l.today <= checkOut
}

// path is the link relative to the site, for the guest's pages; "" when the
// booking has no usable check-in link.
func (l *checkinLinker) path(secret, status, checkOut string) string {
	if !l.eligible(secret, status, checkOut) {
		return ""
	}
	return checkinURL("", signCode(l.key, kindCheckin, secret))
}

// url is the absolute link for the desk: the booking's own origin, else the
// site's (read once); "" when the origin is not known.
func (l *checkinLinker) url(secret, status, checkOut, bookingOrigin string) string {
	if !l.eligible(secret, status, checkOut) {
		return ""
	}
	origin := originOf(bookingOrigin)
	if origin == "" {
		if !l.originRead {
			l.origin, l.originRead = siteOrigin(), true
		}
		origin = l.origin
	}
	if origin == "" {
		return ""
	}
	return checkinURL(origin, signCode(l.key, kindCheckin, secret))
}

// secretRow is what the desk reads to sign a link. It is never marshalled.
type secretRow struct {
	Secret   string `json:"secret"`
	Origin   string `json:"site_origin"`
	Status   string `json:"status"`
	CheckOut string `json:"check_out"`
}

// checkinSecrets reads the signing inputs of the given bookings in one query.
func checkinSecrets(ids []int64) (map[int64]secretRow, error) {
	out := map[int64]secretRow{}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	var rows map[string]secretRow
	if err := dbJSON(`SELECT COALESCE(jsonb_object_agg(id::text, jsonb_build_object('secret', secret, 'site_origin', site_origin,
  'status', status, 'check_out', to_char(check_out, 'YYYY-MM-DD'))), '{}'::jsonb)
FROM stay_bookings WHERE id IN (SELECT value::bigint FROM jsonb_array_elements_text($1::jsonb))`, &rows, string(list)); err != nil {
		return nil, err
	}
	for k, r := range rows {
		var id int64
		if json.Unmarshal([]byte(k), &id) == nil {
			out[id] = r
		}
	}
	return out, nil
}
