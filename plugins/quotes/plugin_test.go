package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestManifestNameAndSDK(t *testing.T) {
	raw, err := os.ReadFile("plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		SDK     string `json:"sdk"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.Name != "quotes" || m.Version != "0.5.1" || m.SDK != "^0.36" {
		t.Fatalf("manifest = %+v", m)
	}
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mod), "hatamoto.dev/sdk v0.36.0") {
		t.Fatal("go.mod does not require hatamoto.dev/sdk v0.36.0")
	}
}
