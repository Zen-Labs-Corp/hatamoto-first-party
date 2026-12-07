package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestGCRetention(t *testing.T) {
	for name, tc := range map[string]struct {
		settings string
		days     float64
	}{
		"default":  {`{}`, 180},
		"30 days":  {`{"feedback_retention_days":30}`, 30},
		"zero":     {`{"feedback_retention_days":0}`, 180},
		"too long": {`{"feedback_retention_days":9999}`, 180},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeHost(t, func(c call, out any) error {
				if c.Fn == "settings.get" {
					return json.Unmarshal([]byte(tc.settings), out)
				}
				return json.Unmarshal([]byte(`{"rows_affected":3}`), out)
			})
			if err := runGC(sdk.CronEvent{}); err != nil {
				t.Fatal(err)
			}
			if got := f.sqls(); len(got) != 1 || got[0] != sqlGC {
				t.Fatalf("sqls %v", got)
			}
			for _, c := range f.calls {
				if c.Fn == "db.exec" && (len(c.params()) != 1 || c.params()[0] != tc.days) {
					t.Fatalf("args %v, want [%v]", c.params(), tc.days)
				}
			}
		})
	}
}

func TestGCDBErrorIsLogged(t *testing.T) {
	f := newFakeHost(t, func(c call, out any) error {
		if c.Fn == "db.exec" {
			return errors.New("down")
		}
		return nil
	})
	if err := runGC(sdk.CronEvent{}); err != nil {
		t.Fatalf("a failed run must not fail the cron: %v", err)
	}
	var logged bool
	for _, c := range f.calls {
		if c.Fn == "log" && strings.Contains(c.Args["message"].(string), "gc failed") {
			logged = true
		}
	}
	if !logged {
		t.Fatal("failure not logged")
	}
}
