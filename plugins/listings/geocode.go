package main

import (
	"encoding/json"
	"net/url"
	"strconv"
)

// The geocoder turns a saved address into a point. This file builds and reads
// provider requests and queues addresses; only the cron drain
// (geocode_drain.go) sends them.

const (
	uaBase = "hatamoto-listings/0.4"

	nominatimBase = "https://nominatim.openstreetmap.org/search?format=jsonv2&limit=1&q="
	maptilerBase  = "https://api.maptiler.com/geocoding/"
	geoapifyBase  = "https://api.geoapify.com/v1/geocode/search?text="
)

// geocodeRequest builds the provider URL and headers for an address. ok is
// false when the geocoder is off, the provider needs a key and none is set,
// or there is no host to name in the User-Agent header.
func geocodeRequest(s settings, addr, uaHost string) (reqURL string, headers map[string]string, ok bool) {
	if addr == "" || uaHost == "" {
		return "", nil, false
	}
	switch s.Geocoder {
	case "nominatim":
		reqURL = nominatimBase + url.QueryEscape(addr)
	case "maptiler":
		if s.GeocoderKey == "" {
			return "", nil, false
		}
		reqURL = maptilerBase + url.PathEscape(addr) + ".json?limit=1&key=" + url.QueryEscape(s.GeocoderKey)
	case "geoapify":
		if s.GeocoderKey == "" {
			return "", nil, false
		}
		reqURL = geoapifyBase + url.QueryEscape(addr) + "&limit=1&format=json&apiKey=" + url.QueryEscape(s.GeocoderKey)
	default:
		return "", nil, false
	}
	return reqURL, map[string]string{
		"User-Agent": uaBase + " (+https://" + uaHost + ")",
		"Accept":     "application/json",
	}, true
}

// parseGeocode reads the first hit of a provider answer. ok is false for no
// hit, bad JSON or a point out of range.
func parseGeocode(provider, body string) (lat, lng float64, ok bool) {
	var la, lo float64
	switch provider {
	case "nominatim":
		var hits []struct {
			Lat string `json:"lat"`
			Lon string `json:"lon"`
		}
		if json.Unmarshal([]byte(body), &hits) != nil || len(hits) == 0 {
			return 0, 0, false
		}
		var err1, err2 error
		la, err1 = strconv.ParseFloat(hits[0].Lat, 64)
		lo, err2 = strconv.ParseFloat(hits[0].Lon, 64)
		if err1 != nil || err2 != nil {
			return 0, 0, false
		}
	case "maptiler":
		var res struct {
			Features []struct {
				Center []float64 `json:"center"`
			} `json:"features"`
		}
		if json.Unmarshal([]byte(body), &res) != nil || len(res.Features) == 0 || len(res.Features[0].Center) < 2 {
			return 0, 0, false
		}
		lo, la = res.Features[0].Center[0], res.Features[0].Center[1]
	case "geoapify":
		var res struct {
			Results []struct {
				Lat *float64 `json:"lat"`
				Lon *float64 `json:"lon"`
			} `json:"results"`
		}
		if json.Unmarshal([]byte(body), &res) != nil || len(res.Results) == 0 || res.Results[0].Lat == nil || res.Results[0].Lon == nil {
			return 0, 0, false
		}
		la, lo = *res.Results[0].Lat, *res.Results[0].Lon
	default:
		return 0, 0, false
	}
	if !(la >= -90 && la <= 90 && lo >= -180 && lo <= 180) {
		return 0, 0, false
	}
	return la, lo, true
}

// uaHostOf is the host of an https origin, "" for anything else.
func uaHostOf(entityURL string) string {
	u, err := url.Parse(entityURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return ""
	}
	return u.Hostname()
}

const enqueueSQL = `INSERT INTO lst_geocode_queue (subject, address_hash, address, ua_host, attempts, next_at, queued_at)
SELECT $1, $2, $3, $4, 0, now(), now()
WHERE NOT EXISTS (SELECT 1 FROM lst_geocode WHERE address_hash = $2 AND (latitude IS NOT NULL OR fetched_at > now() - interval '24 hours'))
ON CONFLICT (subject) DO UPDATE SET address_hash = EXCLUDED.address_hash, address = EXCLUDED.address, ua_host = EXCLUDED.ua_host, attempts = 0, next_at = now()`

const unqueueSQL = `DELETE FROM lst_geocode_queue WHERE subject = $1`

// enqueueGeocode queues the address of a saved entry for the cron drain. An
// entry with both manual coordinates, no address or a geocoder that is off is
// not queued (and loses a row queued earlier). Failures are logged by id only.
func enqueueGeocode(e entityDTO, s settings) {
	if s.Geocoder == "off" {
		return
	}
	manual := coord(e.Attributes[s.attr("latitude_attr")], 90) != nil && coord(e.Attributes[s.attr("longitude_attr")], 180) != nil
	if manual {
		if dbExec(unqueueSQL, e.ID) != nil {
			logID("listings: geocode queue failed", e.ID)
		}
		return
	}
	addr := entryAddress(e.Attributes, s)
	if addr == "" {
		return
	}
	host := uaHostOf(e.URL)
	if host != "" {
		if kvSet("ua_host", host) != nil {
			logID("listings: geocode host not saved", e.ID)
		}
	} else {
		host = s.SiteHost
	}
	if dbExec(enqueueSQL, e.ID, addressHash(addr), addr, host) != nil {
		logID("listings: geocode queue failed", e.ID)
	}
}
