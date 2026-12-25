package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestManifestHooksHaveExports checks that every hook the manifest makes core
// call has a //go:wasmexport line.
func TestManifestHooksHaveExports(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		PagePaths      []string          `json:"page_paths"`
		BuilderSources []json.RawMessage `json:"builder_sources"`
		Routes         []json.RawMessage `json:"routes"`
		Funcs          []string          `json:"funcs"`
		Limits         struct {
			HookTimeoutsMS map[string]int `json:"hook_timeouts_ms"`
		} `json:"limits"`
		Runs []json.RawMessage `json:"runs"`
		Cron []struct {
			Name string `json:"name"`
		} `json:"cron"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("exports_wasip1.go")
	if err != nil {
		t.Fatal(err)
	}
	has := func(name string) bool { return strings.Contains(string(src), "//go:wasmexport "+name+"\n") }

	want := []string{"on_entity_updated", "on_entity_published", "on_entity_deleted", "on_import_completed"}
	for _, c := range m.Cron {
		want = append(want, "on_cron_"+c.Name)
	}
	if len(m.Runs) > 0 {
		want = append(want, "on_run_step")
	}
	if len(m.PagePaths) > 0 {
		want = append(want, "filter_render_page")
	}
	if len(m.BuilderSources) > 0 {
		want = append(want, "filter_builder_data")
	}
	if len(m.Routes) > 0 {
		want = append(want, "http_handle")
	}
	for _, f := range m.Funcs {
		want = append(want, "func_"+f)
	}
	if _, ok := m.Limits.HookTimeoutsMS["jsonld.enrich"]; ok {
		want = append(want, "filter_jsonld_enrich")
	}
	for _, name := range want {
		if !has(name) {
			t.Errorf("exports_wasip1.go has no //go:wasmexport %s", name)
		}
	}
}
