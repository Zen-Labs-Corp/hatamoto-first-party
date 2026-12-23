package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

// TestDefaultsMatchManifest keeps the Go fallback and the manifest default
// from drifting apart.
func TestDefaultsMatchManifest(t *testing.T) {
	var m struct {
		Settings struct {
			Properties struct {
				RequestForms struct {
					Default json.RawMessage `json:"default"`
				} `json:"request_forms"`
			} `json:"properties"`
		} `json:"settings_schema"`
	}
	if err := json.Unmarshal([]byte(readFile(t, "plugin.json")), &m); err != nil {
		t.Fatal(err)
	}
	var want, got any
	if err := json.Unmarshal(m.Settings.Properties.RequestForms.Default, &want); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(defaultRequestForms)
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	// Roles the default leaves unmapped marshal as "": drop them to compare.
	prune(got)
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("Go default %v differs from the manifest default %v", got, want)
	}
}

func prune(v any) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			prune(e)
		}
	case map[string]any:
		for k, e := range x {
			if e == "" || e == nil {
				delete(x, k)
				continue
			}
			prune(e)
		}
	}
}

func TestFormFor(t *testing.T) {
	newFakeHost(t).settings = "{}"
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := s.formFor("quote-request"); !ok || f.Map.Email != "email" || len(f.Map.Photos) != 3 {
		t.Fatalf("quote-request = %+v %v", f, ok)
	}
	if _, ok := s.formFor("contact"); ok {
		t.Fatal("contact must not be watched by default")
	}
	if s.RetentionOpenMonths != 12 || s.RetentionAcceptedYears != 6 {
		t.Fatalf("retention = %d %d", s.RetentionOpenMonths, s.RetentionAcceptedYears)
	}
}

func TestLoadSettingsCustomAndMalformed(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"request_forms":[{"form":"x","map":{"email":"mail","photos":["p"]}}],"notify_email":"a@b.c"}`
	s, err := loadSettings()
	if err != nil || len(s.RequestForms) != 1 || s.RequestForms[0].Map.Email != "mail" || s.NotifyEmail != "a@b.c" {
		t.Fatalf("custom = %+v %v", s, err)
	}
	if got := s.RequestForms[0].Map.mapped(); !got["mail"] || !got["p"] || len(got) != 2 {
		t.Fatalf("mapped = %v", got)
	}
	for _, bad := range []string{`"text"`, `5`, `["a","b"]`, `{"a":1}`, `null`, `[null]`} {
		h.settings = `{"request_forms":` + bad + `}`
		s, err := loadSettings()
		if err != nil || !reflect.DeepEqual(s.RequestForms, defaultRequestForms) {
			t.Errorf("request_forms %s -> %+v %v, want defaults", bad, s.RequestForms, err)
		}
	}
	h.settings = `{"request_forms":[]}`
	if s, err := loadSettings(); err != nil || len(s.RequestForms) != 0 {
		t.Errorf("explicit empty list -> %+v %v, want none", s.RequestForms, err)
	}
}

func TestLoadSettingsHostError(t *testing.T) {
	h := newFakeHost(t)
	h.settings = ""
	if _, err := loadSettings(); err == nil {
		t.Fatal("a settings.get error must be returned")
	}
}
