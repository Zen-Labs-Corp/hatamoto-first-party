package main

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"
)

// The routes the results work adds; the P1 route list stays as it was.
var (
	p3PublicRoutes = []string{"GET /r/{token}", "POST /r/{token}"}
	p3AdminRoutes  = []string{"GET /admin/results", "POST /admin/matches/{id}/result", "POST /admin/matches/{id}/resend",
		"GET /admin/tables", "POST /admin/tables", "POST /admin/deductions"}
	p3Routes = slices.Concat(p3AdminRoutes, p3PublicRoutes)
)

func p3Route(key string) bool { return slices.Contains(p3Routes, key) }

func TestResultsManifestPublicRoutes(t *testing.T) {
	m := loadManifest(t)
	var public []string
	for _, r := range m.Routes {
		key := r.Method + " " + r.Path
		if r.Public && key != "GET /calendar/{file}" {
			public = append(public, key)
			if len(r.Roles) != 0 {
				t.Errorf("%s is public and carries roles %v", key, r.Roles)
			}
			if _, ok := publicTable[key]; !ok {
				t.Errorf("%s is declared public but not in publicTable", key)
			}
			if _, ok := routeTable[key]; ok {
				t.Errorf("%s is public and in routeTable", key)
			}
		}
	}
	if !slices.Equal(public, p3PublicRoutes) {
		t.Fatalf("public routes %v, want %v", public, p3PublicRoutes)
	}
}

func TestResultsManifestAdminRoutes(t *testing.T) {
	m := loadManifest(t)
	for _, key := range p3AdminRoutes {
		found := false
		for _, r := range m.Routes {
			if r.Method+" "+r.Path == key {
				found = true
				if r.Public || !slices.Equal(r.Roles, []string{"owner", "editor"}) {
					t.Errorf("%s: public %v roles %v", key, r.Public, r.Roles)
				}
			}
		}
		if !found {
			t.Errorf("%s missing from plugin.json", key)
		}
		if rt, ok := routeTable[key]; !ok || rt.owner {
			t.Errorf("%s: in routeTable %v, owner %v", key, ok, rt.owner)
		}
	}
}

// p3Settings are the settings the results work adds; TestManifestSettings keeps the P1 list.
var p3Settings = []string{"office_email", "result_link_days", "result_mail_after_hours", "result_mail_morning"}

func p3Setting(key string) bool { return slices.Contains(p3Settings, key) }

func TestResultsManifestSettings(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var man struct {
		Settings struct {
			Properties map[string]struct {
				Default any `json:"default"`
			} `json:"properties"`
		} `json:"settings_schema"`
	}
	if err := json.Unmarshal(raw, &man); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range man.Settings.Properties {
		if p3Setting(k) {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	if !slices.Equal(keys, p3Settings) {
		t.Fatalf("result settings %v, want %v", keys, p3Settings)
	}
	p := man.Settings.Properties
	if p["result_mail_morning"].Default != true || p["result_mail_after_hours"].Default != float64(2) ||
		p["result_link_days"].Default != float64(2) || p["office_email"].Default != "" {
		t.Fatalf("defaults %+v", p)
	}
}

func TestResultsManifestMailCron(t *testing.T) {
	m := loadManifest(t)
	found := false
	for _, c := range m.Cron {
		if c.Name == "mail" {
			found = c.Every == "5m"
		}
	}
	if !found {
		t.Fatalf("cron %+v lacks mail every 5m", m.Cron)
	}
	if m.Limits.HookTimeoutsMS["on_cron_mail"] != 10000 {
		t.Fatalf("hook_timeouts_ms %v", m.Limits.HookTimeoutsMS)
	}
	// the 7 s send budget plus one slow call must fit the hook timeout
	if mailBudget >= 10*time.Second {
		t.Fatalf("mail budget %v does not fit the 10 s hook timeout", mailBudget)
	}
}
