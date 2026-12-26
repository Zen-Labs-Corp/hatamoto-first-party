package main

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestManifestPeopleSettings(t *testing.T) {
	m := loadManifest(t)
	var schema struct {
		Properties map[string]struct {
			Default json.RawMessage `json:"default"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(m.SettingsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"age_cutoff_month": "9", "age_cutoff_day": "1", "sensitive_roles": `["owner"]`,
		"people_retention_seasons": "2", "conduct_version": "0", "conduct_url": `""`,
	} {
		p, ok := schema.Properties[key]
		if !ok || string(p.Default) != want {
			t.Errorf("%s: declared %v, default %s, want %s", key, ok, p.Default, want)
		}
	}
	var groups []ageGroup
	if err := json.Unmarshal(schema.Properties["age_groups"].Default, &groups); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(groups, defaultAgeGroups()) {
		t.Errorf("age_groups default differs from defaultAgeGroups: %v", groups)
	}
}

func TestPeopleSettingsAccessors(t *testing.T) {
	var s settings
	if m, d := s.ageCutoff(); m != 9 || d != 1 {
		t.Errorf("cut-off default %d/%d", m, d)
	}
	s = settings{AgeCutoffMonth: 13, AgeCutoffDay: 40}
	if m, d := s.ageCutoff(); m != 9 || d != 1 {
		t.Errorf("cut-off clamp %d/%d", m, d)
	}
	s = settings{AgeCutoffMonth: 2, AgeCutoffDay: 31}
	if m, d := s.ageCutoff(); m != 2 || d != 31 {
		t.Errorf("cut-off kept %d/%d", m, d)
	}

	groups := settings{}.ageGroups()
	if len(groups) != 14 || groups[0].Name != "U7" || groups[1] != (ageGroup{"U8", 7, 7}) || groups[13].Name != "Masters" {
		t.Errorf("default groups %v", groups)
	}
	s = settings{AgeGroups: []ageGroup{{"", 1, 2}, {"Bad", 5, 4}, {"Low", -1, 3}, {"Mid", 4, 9}}}
	if got := s.ageGroups(); !reflect.DeepEqual(got, []ageGroup{{"Mid", 4, 9}}) {
		t.Errorf("groups %v", got)
	}
	s = settings{AgeGroups: []ageGroup{{"", 1, 2}}}
	if len(s.ageGroups()) != 14 {
		t.Error("only bad rows: defaults expected")
	}

	for in, want := range map[string][]string{
		"":       {"owner"},
		"editor": {"owner", "editor"},
		"admin":  {"owner"},
	} {
		var roles []string
		if in != "" {
			roles = []string{in}
		}
		if got := (settings{SensitiveRoles: roles}).sensitiveRoles(); !reflect.DeepEqual(got, want) {
			t.Errorf("roles %q = %v, want %v", in, got, want)
		}
	}
	if got := (settings{SensitiveRoles: []string{"editor", "editor", "admin"}}).sensitiveRoles(); !reflect.DeepEqual(got, []string{"owner", "editor"}) {
		t.Errorf("roles dedupe %v", got)
	}

	for in, want := range map[int]int{0: 2, -3: 2, 1: 1, 7: 7, 9: 7} {
		if got := (settings{PeopleRetentionSeasons: in}).peopleRetentionSeasons(); got != want {
			t.Errorf("seasons %d = %d, want %d", in, got, want)
		}
	}
	for in, want := range map[int]int{-1: 0, 0: 0, 5: 5, 1000: 999} {
		if got := (settings{ConductVersion: in}).conductVersion(); got != want {
			t.Errorf("conduct %d = %d, want %d", in, got, want)
		}
	}
}
