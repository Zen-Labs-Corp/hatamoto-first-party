package main

import (
	"encoding/json"
	"testing"

	"hatamoto.dev/sdk"
)

// pagesHost answers entities.get from a path -> url map; other paths are not found.
func pagesHost(t *testing.T, pages map[string]string) *fakeHost {
	h := newFakeHost(t)
	h.entities = func(fn string, args map[string]any) (string, error) {
		p, _ := args["path"].(string)
		if u, ok := pages[p]; ok {
			return `{"id":"p1","url":"` + u + `"}`, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "not found"}
	}
	return h
}

func TestSiteOriginUsesRememberedAlertsPage(t *testing.T) {
	h := pagesHost(t, map[string]string{"/job-alerts": "https://site.example/job-alerts"})
	h.kv[keyAlertsPage] = json.RawMessage(`"/job-alerts"`)
	if got := siteOrigin(defaultSettings()); got != "https://site.example" {
		t.Errorf("origin %q", got)
	}
}

func TestSiteOriginFallsBackToRoot(t *testing.T) {
	pagesHost(t, map[string]string{"/": "https://site.example/"})
	if got := siteOrigin(defaultSettings()); got != "https://site.example" {
		t.Errorf("origin %q", got)
	}
	pagesHost(t, map[string]string{})
	if got := siteOrigin(defaultSettings()); got != "" {
		t.Errorf("origin %q, want empty", got)
	}
}

func TestSiteOriginFallsBackToRememberedDashboard(t *testing.T) {
	h := pagesHost(t, map[string]string{"/account": "https://site.example/account"})
	h.kv[keyReviewDash] = json.RawMessage(`"/account"`)
	if got := siteOrigin(defaultSettings()); got != "https://site.example" {
		t.Errorf("origin %q", got)
	}
}

func TestAlertsPathOfOwnerSettingWins(t *testing.T) {
	h := newFakeHost(t)
	h.kv[keyAlertsPage] = json.RawMessage(`"/job-alerts"`)
	s := defaultSettings()
	if got := alertsPathOf(s); got != "/job-alerts" {
		t.Errorf("default setting: %q", got)
	}
	s.AlertsPath = "/my-alerts"
	if got := alertsPathOf(s); got != "/my-alerts" {
		t.Errorf("owner setting: %q", got)
	}
}

func TestRememberAlertsPathWritesOnce(t *testing.T) {
	h := newFakeHost(t)
	rememberAlertsPath("/job-alerts")
	rememberAlertsPath("/job-alerts")
	rememberAlertsPath("//x")
	rememberAlertsPath("bad")
	if len(h.kvSets) != 1 || h.kvSets[0] != keyAlertsPage {
		t.Errorf("kv sets %v", h.kvSets)
	}
}
