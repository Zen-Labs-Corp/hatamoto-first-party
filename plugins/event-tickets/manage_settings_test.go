package main

import (
	"strings"
	"testing"
)

func TestCancelHoursSetting(t *testing.T) {
	for name, c := range map[string]struct {
		raw   string
		on    bool
		hours int
	}{
		"unset":        {`{"currency":"EUR"}`, false, 0},
		"0":            {`{"currency":"EUR","cancel_hours":"0"}`, true, 0},
		"48":           {`{"currency":"EUR","cancel_hours":"48"}`, true, 48},
		"999":          {`{"currency":"EUR","cancel_hours":"999"}`, true, 999},
		"1000":         {`{"currency":"EUR","cancel_hours":"1000"}`, false, 0},
		"empty":        {`{"currency":"EUR","cancel_hours":""}`, false, 0},
		"negative":     {`{"currency":"EUR","cancel_hours":"-1"}`, false, 0},
		"number":       {`{"currency":"EUR","cancel_hours":48}`, true, 48},
		"number 0":     {`{"currency":"EUR","cancel_hours":0}`, true, 0},
		"number 1000":  {`{"currency":"EUR","cancel_hours":1000}`, false, 0},
		"num fraction": {`{"currency":"EUR","cancel_hours":1.5}`, false, 0},
		"num float":    {`{"currency":"EUR","cancel_hours":24.0}`, false, 0},
		"exponent":     {`{"currency":"EUR","cancel_hours":1e2}`, false, 0},
		"neg number":   {`{"currency":"EUR","cancel_hours":-1}`, false, 0},
		"null":         {`{"currency":"EUR","cancel_hours":null}`, false, 0},
		"fraction":     {`{"currency":"EUR","cancel_hours":"1.5"}`, false, 0},
		"inner space":  {`{"currency":"EUR","cancel_hours":"4 8"}`, false, 0},
	} {
		fakeSettings(t, c.raw, nil)
		got := loadSettings()
		if got.CancelOn != c.on || got.CancelHours != c.hours {
			t.Errorf("%s: on %v hours %d, want %v %d", name, got.CancelOn, got.CancelHours, c.on, c.hours)
		}
		if got.Currency != "EUR" {
			t.Errorf("%s: currency %q, other settings must still read", name, got.Currency)
		}
	}
}

func TestCancelRefundSetting(t *testing.T) {
	for name, c := range map[string]struct{ raw, want string }{
		"unset": {`{}`, "full"},
		"full":  {`{"cancel_refund":"full"}`, "full"},
		"bogus": {`{"cancel_refund":"bogus"}`, "full"},
		"none":  {`{"cancel_refund":"none"}`, "none"},
	} {
		fakeSettings(t, c.raw, nil)
		if got := loadSettings().CancelRefund; got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestContactLineSetting(t *testing.T) {
	for name, c := range map[string]struct{ raw, want string }{
		"unset":    {`{}`, ""},
		"trimmed":  {`{"contact_line":"  Call 555 0100  "}`, "Call 555 0100"},
		"200":      {`{"contact_line":"` + strings.Repeat("é", 200) + `"}`, strings.Repeat("é", 200)},
		"201":      {`{"contact_line":"` + strings.Repeat("é", 201) + `"}`, ""},
		"newline":  {`{"contact_line":"a\nb"}`, ""},
		"carriage": {`{"contact_line":"a\rb"}`, ""},
	} {
		fakeSettings(t, c.raw, nil)
		if got := loadSettings().ContactLine; got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
