package main

import (
	"os"
	"strings"
	"testing"
)

// TestAssetsVendored pins the vendored map libraries and their licences.
func TestAssetsVendored(t *testing.T) {
	lic := readFile(t, "assets/leaflet/LICENSE")
	if !strings.HasPrefix(lic, "BSD 2-Clause License") {
		t.Error("assets/leaflet/LICENSE is not the BSD-2 licence")
	}
	if !strings.Contains(readFile(t, "assets/leaflet/leaflet.js"), "Leaflet 1.9.4") {
		t.Error("leaflet.js is not 1.9.4")
	}
	if !strings.Contains(readFile(t, "assets/leaflet/markercluster/LICENSE"), "Permission is hereby granted") {
		t.Error("markercluster licence missing")
	}
	for _, f := range []string{
		"assets/leaflet/leaflet.css",
		"assets/leaflet/markercluster/leaflet.markercluster.js",
		"assets/leaflet/markercluster/MarkerCluster.css",
		"assets/leaflet/markercluster/MarkerCluster.Default.css",
	} {
		if _, err := os.Stat(f); err != nil {
			t.Error(err)
		}
	}
}

// TestNoGlobalAssets: plugin.js and plugin.css would load on every public page.
func TestNoGlobalAssets(t *testing.T) {
	for _, f := range []string{"assets/plugin.js", "assets/plugin.css"} {
		if _, err := os.Stat(f); err == nil {
			t.Errorf("%s must not ship: core links it on every page", f)
		}
	}
}

// TestMapJSSafe keeps map.js and post.js strict-CSP safe and map.css free of fetches.
func TestMapJSSafe(t *testing.T) {
	js := readFile(t, "assets/map.js")
	for _, bad := range []string{"innerHTML", "eval(", "new Function", "javascript:", "onclick"} {
		if strings.Contains(js, bad) {
			t.Errorf("assets/map.js contains %q", bad)
		}
	}
	post := readFile(t, "assets/post.js")
	for _, bad := range []string{"innerHTML", "eval(", "new Function", "javascript:", "onclick", "fetch", "XMLHttpRequest", "http"} {
		if strings.Contains(post, bad) {
			t.Errorf("assets/post.js contains %q", bad)
		}
	}
	css := readFile(t, "assets/map.css")
	for _, bad := range []string{"url(", "data:", "@import"} {
		if strings.Contains(css, bad) {
			t.Errorf("assets/map.css contains %q", bad)
		}
	}
}
