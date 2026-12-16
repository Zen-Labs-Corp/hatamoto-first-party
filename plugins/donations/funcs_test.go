package main

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// callStat runs one template func with the given JSON arguments.
func callStat(t *testing.T, name string, args ...string) string {
	t.Helper()
	var raw []json.RawMessage
	for _, a := range args {
		raw = append(raw, json.RawMessage(a))
	}
	out, err := statFuncs[name](raw)
	if err != nil {
		t.Fatalf("%s returned an error: %v", name, err)
	}
	return out
}

func funcsHost(t *testing.T, attrs string) *fakeHost {
	h := entityHost(t, map[string]string{"/campaigns/roof": `{"schema_slug":"campaign","name":"Roof","status":"published","path":"/campaigns/roof","attributes":` + attrs + `}`})
	h.settings = `{"currency":"GBP"}`
	h.answer = func(call) (string, error) { return `{"raised":641000,"donors":212}`, nil }
	h.siteInfo = `{"time_zone":"UTC"}`
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC) }
	return h
}

func TestStatFuncs(t *testing.T) {
	funcsHost(t, `{"goal_amount":10000,"goal_ends_on":"2026-12-26"}`)
	for name, want := range map[string]string{"raised": "£6,410", "percent": "64", "donors": "212", "goal": "£10,000", "days_left": "10"} {
		if got := callStat(t, name, `"/campaigns/roof"`); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestStatFuncsNoGoal(t *testing.T) {
	funcsHost(t, `{"gift_examples":[]}`)
	for name, want := range map[string]string{"percent": "0", "goal": "", "days_left": "", "donors": "212"} {
		if got := callStat(t, name, `"/campaigns/roof"`); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestStatFuncPercentCappedAt100(t *testing.T) {
	funcsHost(t, `{"goal_amount":1000}`)
	if got := callStat(t, "percent", `"/campaigns/roof"`); got != "100" {
		t.Errorf("percent = %q", got)
	}
}

func TestStatFuncsBadArgs(t *testing.T) {
	h := funcsHost(t, `{"goal_amount":10000}`)
	for name := range statFuncs {
		for _, args := range [][]string{nil, {`"/campaigns/roof"`, `"x"`}, {`5`}, {`""`}, {`"/missing"`}} {
			if got := callStat(t, name, args...); got != "" {
				t.Errorf("%s(%v) = %q", name, args, got)
			}
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("bad args reached the database: %d calls", len(h.dbCalls()))
	}
}

func TestStatFuncsHostError(t *testing.T) {
	h := funcsHost(t, `{"goal_amount":10000}`)
	h.answer = func(call) (string, error) { return "", errors.New("db down") }
	for name := range statFuncs {
		if got := callStat(t, name, `"/campaigns/roof"`); got != "" {
			t.Errorf("%s = %q on a db error", name, got)
		}
	}
}
