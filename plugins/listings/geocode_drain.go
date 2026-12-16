package main

import (
	"strconv"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	drainBudget = 8500 * time.Millisecond // the cron timeout is 10000 (plugin.json)
	drainMax    = 6
	drainGap    = 1100 * time.Millisecond // at least 1 request a second (Nominatim policy)
	fetchMaxMS  = 3000
	minLeft     = time.Second // no new request with less time left
	maxAttempts = 5

	keyGeocodeLast = "geocode_last"
	keyOfficePoint = "office_point"
	keyOfficeHash  = "office_hash"
	officeSubject  = "office"
)

// sleep waits between two requests; tests replace it.
var sleep = time.Sleep

func init() { guest.OnCron("geocode", onGeocode) }

// queued is one lst_geocode_queue row.
type queued struct {
	Subject     string `json:"subject"`
	AddressHash string `json:"address_hash"`
	Address     string `json:"address"`
	UAHost      string `json:"ua_host"`
	Attempts    int    `json:"attempts"`
}

// onGeocode answers the due rows of the geocode queue within the cron budget.
// It is the only place that calls http.fetch, never fails and logs counts only
// (an address, a URL and a body can hold a name or the key).
func onGeocode(sdk.CronEvent) error {
	s, ok := readSettings()
	if !ok || s.Geocoder == "off" {
		return nil
	}
	deadline := now().Add(drainBudget)
	officeCheck(s)
	rows := dueRows(drainMax)
	d := drain{s: s, deadline: deadline}
	for _, r := range rows {
		if !d.one(r) {
			break
		}
	}
	if len(rows) > 0 {
		logLine("listings: geocoded " + strconv.Itoa(d.done) + ", waiting " + strconv.Itoa(len(rows)-d.done))
	}
	return nil
}

const dueSQL = `SELECT COALESCE(jsonb_agg(to_jsonb(x)), '[]'::jsonb) FROM (
SELECT subject, address_hash, address, ua_host, attempts FROM lst_geocode_queue WHERE next_at <= now() AND ` + notManualSQL + ` ORDER BY queued_at LIMIT $1) x`

func dueRows(limit int) []queued {
	var rows []queued
	if dbJSON(dueSQL, &rows, limit) != nil {
		return nil
	}
	return rows
}

// cachedPoint reads the cache entry of an address that still counts: a hit, or
// a miss younger than 24 hours. found is false when there is none.
func cachedPoint(hash string) (lat, lng *float64, found bool) {
	var row struct {
		Lat *float64 `json:"lat"`
		Lng *float64 `json:"lng"`
	}
	err := dbJSON(`SELECT jsonb_build_object('lat', latitude, 'lng', longitude) FROM lst_geocode
WHERE address_hash = $1 AND (latitude IS NOT NULL OR fetched_at > now() - interval '24 hours')`, &row, hash)
	if err != nil {
		return nil, nil, false
	}
	return row.Lat, row.Lng, true
}

// drain is the state of one cron run.
type drain struct {
	s        settings
	deadline time.Time
	last     time.Time // start of the latest request, zero before the first
	loaded   bool
	done     int // rows answered
}

// one handles a row. It returns false when the run must end.
func (d *drain) one(r queued) bool {
	if lat, lng, found := cachedPoint(r.AddressHash); found {
		d.drop(r, lat, lng)
		d.done++
		return true
	}
	host := r.UAHost
	if host == "" {
		host = d.s.SiteHost
	}
	if host == "" {
		_, _ = kvGet("ua_host", &host)
	}
	reqURL, headers, ok := geocodeRequest(d.s, r.Address, host)
	if !ok {
		// Waits for a key or a host. Step aside so it cannot hold the head of the queue.
		dbExecQuiet(`UPDATE lst_geocode_queue SET next_at = now() + interval '15 minutes' WHERE subject = $1 AND address_hash = $2`, r.Subject, r.AddressHash)
		return true
	}
	d.pace()
	left := d.deadline.Sub(now())
	if left < minLeft {
		return false
	}
	var res struct {
		Status    int    `json:"status"`
		Body      string `json:"body"`
		Truncated bool   `json:"truncated"`
	}
	err := callHost(sdk.FnHTTPFetch, map[string]any{
		"method": "GET", "url": reqURL, "headers": headers,
		"timeout_ms": int(min(fetchMaxMS*time.Millisecond, left-500*time.Millisecond) / time.Millisecond),
	}, &res)
	d.last = now()
	_ = kvSet(keyGeocodeLast, d.last.UTC().Format(time.RFC3339Nano))
	switch {
	case err == nil && res.Status == 429:
		dbExecQuiet(`UPDATE lst_geocode_queue SET next_at = now() + interval '5 minutes' WHERE subject = $1 AND address_hash = $2`, r.Subject, r.AddressHash)
		return false
	case err == nil && res.Status == 200 && !res.Truncated:
		if lat, lng, ok := parseGeocode(d.s.Geocoder, res.Body); ok {
			d.finish(r, &lat, &lng)
		} else {
			d.finish(r, nil, nil)
		}
		d.done++
	case r.Attempts+1 >= maxAttempts:
		d.finish(r, nil, nil)
		d.done++
	default:
		dbExecQuiet(`UPDATE lst_geocode_queue SET attempts = attempts + 1, next_at = now() + least(interval '5 minutes' * power(2, attempts), interval '24 hours') WHERE subject = $1 AND address_hash = $2`, r.Subject, r.AddressHash)
	}
	return true
}

// pace waits until drainGap after the previous request, which may have been
// made by an earlier run (the kv stamp) or another instance.
func (d *drain) pace() {
	if !d.loaded {
		d.loaded = true
		var stamp string
		if found, err := kvGet(keyGeocodeLast, &stamp); err == nil && found {
			if t, err := time.Parse(time.RFC3339Nano, stamp); err == nil && t.Before(now().Add(drainGap)) {
				d.last = t
			}
		}
	}
	if d.last.IsZero() {
		return
	}
	if wait := drainGap - now().Sub(d.last); wait > 0 {
		sleep(wait)
	}
}

// finish caches the answer (nil = no hit) and drops the row.
func (d *drain) finish(r queued, lat, lng *float64) {
	dbExecQuiet(`INSERT INTO lst_geocode (address_hash, latitude, longitude, provider, fetched_at)
VALUES ($1, $2::double precision, $3::double precision, $4, now())
ON CONFLICT (address_hash) DO UPDATE SET latitude = EXCLUDED.latitude, longitude = EXCLUDED.longitude, provider = EXCLUDED.provider, fetched_at = now()`,
		r.AddressHash, lat, lng, d.s.Geocoder)
	d.drop(r, lat, lng)
}

// drop removes an answered row; the office row also sets the office point.
func (d *drain) drop(r queued, lat, lng *float64) {
	dbExecQuiet(`DELETE FROM lst_geocode_queue WHERE subject = $1 AND address_hash = $2`, r.Subject, r.AddressHash)
	if r.Subject == officeSubject {
		setOffice(r.AddressHash, lat, lng)
	}
}

// dbExecQuiet runs a statement and logs a failure without its detail.
func dbExecQuiet(sql string, args ...any) {
	if dbExec(sql, args...) != nil {
		logLine("listings: geocode write failed")
	}
}

// setOffice stores the office point (or removes it for a miss) and the hash it
// answers, so an unchanged address is not looked up again.
func setOffice(hash string, lat, lng *float64) {
	if lat != nil && lng != nil {
		_ = kvSet(keyOfficePoint, map[string]float64{"lat": *lat, "lng": *lng})
	} else {
		_ = callHost(sdk.FnKVDelete, map[string]any{"key": keyOfficePoint}, nil)
	}
	_ = kvSet(keyOfficeHash, hash)
}

// officeCheck follows the office_address setting: a changed address is taken
// from the cache or queued under the subject "office".
func officeCheck(s settings) {
	h := addressHash(normAddress(s.OfficeAddress))
	var cur string
	found, err := kvGet(keyOfficeHash, &cur)
	if err == nil && cur == h && (found || h == "") {
		return
	}
	if h == "" {
		_ = callHost(sdk.FnKVDelete, map[string]any{"key": keyOfficePoint}, nil)
		_ = callHost(sdk.FnKVDelete, map[string]any{"key": keyOfficeHash}, nil)
		dbExecQuiet(unqueueSQL, officeSubject)
		return
	}
	if lat, lng, found := cachedPoint(h); found {
		setOffice(h, lat, lng)
		dbExecQuiet(unqueueSQL, officeSubject)
		return
	}
	host := s.SiteHost
	if host == "" {
		_, _ = kvGet("ua_host", &host)
	}
	dbExecQuiet(`INSERT INTO lst_geocode_queue (subject, address_hash, address, ua_host, attempts, next_at, queued_at)
VALUES ($1, $2, $3, $4, 0, now(), now())
ON CONFLICT (subject) DO UPDATE SET address_hash = EXCLUDED.address_hash, address = EXCLUDED.address, ua_host = EXCLUDED.ua_host, attempts = 0, next_at = now()
WHERE lst_geocode_queue.address_hash <> EXCLUDED.address_hash`, officeSubject, h, normAddress(s.OfficeAddress), host)
}
