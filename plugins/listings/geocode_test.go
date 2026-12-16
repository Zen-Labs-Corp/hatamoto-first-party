package main

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

var errTest = errors.New("test failure")

func geoSettings(provider, key string) settings {
	s := defaultSettings()
	s.Geocoder, s.GeocoderKey = provider, key
	return s
}

func TestGeocodeRequest(t *testing.T) {
	addr := "1 high st, a&b town"
	cases := []struct {
		provider, key, prefix, keyPart string
	}{
		{"nominatim", "", "https://nominatim.openstreetmap.org/search?format=jsonv2&limit=1&q=1+high+st%2C+a%26b+town", ""},
		{"maptiler", "k/1 2", "https://api.maptiler.com/geocoding/1%20high%20st%2C%20a&b%20town.json?limit=1&key=", "k%2F1+2"},
		{"geoapify", "k/1 2", "https://api.geoapify.com/v1/geocode/search?text=1+high+st%2C+a%26b+town&limit=1&format=json&apiKey=", "k%2F1+2"},
	}
	for _, c := range cases {
		u, h, ok := geocodeRequest(geoSettings(c.provider, c.key), addr, "example.test")
		if !ok || !strings.HasPrefix(u, c.prefix) || !strings.HasSuffix(u, c.keyPart) {
			t.Errorf("%s: ok %v url %q", c.provider, ok, u)
		}
		if _, err := url.Parse(u); err != nil {
			t.Errorf("%s: %v", c.provider, err)
		}
		if h["User-Agent"] != "hatamoto-listings/0.4 (+https://example.test)" || h["Accept"] != "application/json" {
			t.Errorf("%s: headers %v", c.provider, h)
		}
	}
}

func TestGeocodeRequestNotOk(t *testing.T) {
	for name, c := range map[string]struct {
		s            settings
		addr, uaHost string
	}{
		"maptiler no key": {geoSettings("maptiler", ""), "a", "h.test"},
		"geoapify no key": {geoSettings("geoapify", ""), "a", "h.test"},
		"off":             {geoSettings("off", ""), "a", "h.test"},
		"no host":         {geoSettings("nominatim", ""), "a", ""},
		"no address":      {geoSettings("nominatim", ""), "", "h.test"},
	} {
		if u, _, ok := geocodeRequest(c.s, c.addr, c.uaHost); ok || u != "" {
			t.Errorf("%s: ok %v url %q", name, ok, u)
		}
	}
}

func TestParseGeocode(t *testing.T) {
	cases := []struct {
		name, provider, body string
		lat, lng             float64
		ok                   bool
	}{
		{"nominatim", "nominatim", `[{"lat":"51.5","lon":"-0.12"}]`, 51.5, -0.12, true},
		{"maptiler", "maptiler", `{"features":[{"center":[-0.12,51.5]}]}`, 51.5, -0.12, true},
		{"geoapify", "geoapify", `{"results":[{"lat":51.5,"lon":-0.12}]}`, 51.5, -0.12, true},
		{"nominatim empty", "nominatim", `[]`, 0, 0, false},
		{"nominatim text", "nominatim", `[{"lat":"x","lon":"1"}]`, 0, 0, false},
		{"nominatim range", "nominatim", `[{"lat":"91","lon":"1"}]`, 0, 0, false},
		{"maptiler short", "maptiler", `{"features":[{"center":[1]}]}`, 0, 0, false},
		{"maptiler none", "maptiler", `{"features":[]}`, 0, 0, false},
		{"geoapify missing", "geoapify", `{"results":[{"lat":1}]}`, 0, 0, false},
		{"geoapify range", "geoapify", `{"results":[{"lat":1,"lon":181}]}`, 0, 0, false},
		{"junk", "nominatim", `<html>`, 0, 0, false},
		{"unknown", "other", `[]`, 0, 0, false},
	}
	for _, c := range cases {
		lat, lng, ok := parseGeocode(c.provider, c.body)
		if ok != c.ok || lat != c.lat || lng != c.lng {
			t.Errorf("%s: %v %v %v", c.name, lat, lng, ok)
		}
	}
}

func TestUAHostOf(t *testing.T) {
	for in, want := range map[string]string{
		"https://example.test/x": "example.test",
		"https://example.test":   "example.test",
		"http://example.test/x":  "",
		"":                       "",
		"/x":                     "",
	} {
		if got := uaHostOf(in); got != want {
			t.Errorf("uaHostOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func addressEntity(attrs map[string]any) entityDTO {
	return entityDTO{ID: "e1", SchemaSlug: "listing", URL: "https://example.test/p/e1", Attributes: attrs}
}

func TestEnqueueGeocode(t *testing.T) {
	h := newFakeHost(t)
	e := addressEntity(map[string]any{"address_line": " 1 High St ", "town": "Bath", "postcode": "BA1  1AA"})
	enqueueGeocode(e, defaultSettings())
	if len(h.calls) != 1 || h.calls[0].sql != enqueueSQL {
		t.Fatalf("calls = %+v", h.calls)
	}
	norm := "1 high st, bath, ba1 1aa"
	a := h.calls[0].args
	if len(a) != 4 || a[0] != "e1" || a[1] != addressHash(norm) || a[2] != norm || a[3] != "example.test" {
		t.Errorf("args = %v", a)
	}
	if len(h.kvSets) != 1 || h.kvSets[0] != "ua_host" {
		t.Errorf("kv sets = %v", h.kvSets)
	}
}

func TestEnqueueGeocodeFallsBackToSiteHost(t *testing.T) {
	h := newFakeHost(t)
	s := defaultSettings()
	s.SiteHost = "site.test"
	e := addressEntity(map[string]any{"town": "Bath"})
	e.URL = "http://insecure.test/x"
	enqueueGeocode(e, s)
	if len(h.calls) != 1 || h.calls[0].args[3] != "site.test" || len(h.kvSets) != 0 {
		t.Fatalf("calls = %+v kv %v", h.calls, h.kvSets)
	}
}

func TestEnqueueGeocodeManualPinDequeues(t *testing.T) {
	h := newFakeHost(t)
	e := addressEntity(map[string]any{"town": "Bath", "latitude": 51.4, "longitude": "-2.3"})
	enqueueGeocode(e, defaultSettings())
	if len(h.calls) != 1 || h.calls[0].sql != unqueueSQL || h.calls[0].args[0] != "e1" {
		t.Fatalf("calls = %+v", h.calls)
	}
	// one coordinate alone is not a pin
	h.calls = nil
	enqueueGeocode(addressEntity(map[string]any{"town": "Bath", "latitude": 51.4}), defaultSettings())
	if len(h.calls) != 1 || h.calls[0].sql != enqueueSQL {
		t.Fatalf("calls = %+v", h.calls)
	}
}

func TestEnqueueGeocodeManualPinDequeuesWhenGeocoderOff(t *testing.T) {
	h := newFakeHost(t)
	off := defaultSettings()
	off.Geocoder = "off"
	enqueueGeocode(addressEntity(map[string]any{"town": "Bath", "latitude": 51.4, "longitude": "-2.3"}), off)
	if len(h.calls) != 1 || h.calls[0].sql != unqueueSQL {
		t.Fatalf("calls = %+v", h.calls)
	}
}

func TestEnqueueGeocodeSkips(t *testing.T) {
	h := newFakeHost(t)
	off := defaultSettings()
	off.Geocoder = "off"
	enqueueGeocode(addressEntity(map[string]any{"town": "Bath"}), off)
	enqueueGeocode(addressEntity(map[string]any{"price": 1}), defaultSettings())
	if len(h.calls) != 0 || len(h.kvCalls) != 0 {
		t.Errorf("calls %+v kv %+v", h.calls, h.kvCalls)
	}
}

func TestEnqueueGeocodeDBErrorLogsID(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errTest }
	enqueueGeocode(addressEntity(map[string]any{"town": "Bath"}), defaultSettings())
	if len(h.logs) != 1 || !strings.Contains(h.logs[0], "e1") || strings.Contains(strings.ToLower(h.logs[0]), "bath") {
		t.Errorf("logs = %v", h.logs)
	}
}
