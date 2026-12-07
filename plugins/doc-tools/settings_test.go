package main

import (
	"encoding/json"
	"errors"
	"testing"
)

func settingsHost(t *testing.T, raw string) {
	t.Helper()
	newFakeHost(t, func(_ call, out any) error { return json.Unmarshal([]byte(raw), out) })
}

func TestLoadConfigDefaultsAndClamps(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want config
	}{
		{"empty", `{}`, config{"doc", 180, true}},
		{"zero days", `{"feedback_retention_days":0}`, config{"doc", 180, true}},
		{"too many days", `{"feedback_retention_days":731}`, config{"doc", 180, true}},
		{"edges", `{"feedback_retention_days":730}`, config{"doc", 730, true}},
		{"bad slug", `{"schema_slug":"Doc!"}`, config{"doc", 180, true}},
		{"underscore slug", `{"schema_slug":"a_b"}`, config{"doc", 180, true}},
		{"good slug", `{"schema_slug":"guide","feedback_retention_days":30}`, config{"guide", 30, true}},
		{"comment off", `{"feedback_comment":false}`, config{"doc", 180, false}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			settingsHost(t, tc.raw)
			if got := loadConfig(); got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestLoadConfigHostError(t *testing.T) {
	newFakeHost(t, func(call, any) error { return errors.New("down") })
	if got := loadConfig(); got != (config{"doc", 180, true}) {
		t.Fatalf("got %+v", got)
	}
}
