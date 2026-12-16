package main

import (
	"html/template"
	"os"
	"path/filepath"
	"testing"
)

// Core vets each plugin template in a scratch set that knows only the plugin's
// own funcs (plugin_listings_<func> for each entry of plugin.json "funcs") and
// "t" (PLUGIN_API.md, Template functions; render/pluginreg.go snapshotGen). A
// theme-only func such as fromJSON or dict is unknown there and rejects every
// template of the plugin, so each file must parse with that set alone.
func TestTemplatesParseWithCoreAllowedFuncs(t *testing.T) {
	funcs := template.FuncMap{"t": func(...any) string { return "" }}
	for _, name := range loadManifest(t).Funcs {
		funcs["plugin_listings_"+name] = func(...any) string { return "" }
	}
	var files []string
	for _, glob := range []string{"sections/*.html", "partials/*.html"} {
		m, err := filepath.Glob(glob)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	if len(files) < 8 {
		t.Fatalf("found %d templates, want every section and partial", len(files))
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := template.New(filepath.Base(file)).Funcs(funcs).Parse(string(raw)); err != nil {
			t.Errorf("%s is rejected by core's plugin template vetting: %v", file, err)
		}
	}
}
