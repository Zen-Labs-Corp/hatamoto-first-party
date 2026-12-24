package main

import (
	"strings"
	"testing"
)

func TestSlotWindowSetting(t *testing.T) {
	for name, c := range map[string]struct {
		raw  string
		want int
	}{
		"unset": {`{}`, 180},
		"30":    {`{"slot_window_days":30}`, 30},
		"1":     {`{"slot_window_days":1}`, 1},
		"366":   {`{"slot_window_days":366}`, 366},
		"0":     {`{"slot_window_days":0}`, 180},
		"367":   {`{"slot_window_days":367}`, 180},
		"-1":    {`{"slot_window_days":-1}`, 180},
	} {
		fakeSettings(t, c.raw, nil)
		if got := loadSettings().slotWindow(); got != c.want {
			t.Errorf("%s: window %d, want %d", name, got, c.want)
		}
	}
}

func TestHoldMinutesSetting(t *testing.T) {
	for name, c := range map[string]struct {
		raw  string
		want int
	}{
		"unset": {`{}`, 5},
		"12":    {`{"hold_minutes":12}`, 12},
		"1":     {`{"hold_minutes":1}`, 1},
		"30":    {`{"hold_minutes":30}`, 30},
		"0":     {`{"hold_minutes":0}`, 5},
		"31":    {`{"hold_minutes":31}`, 5},
		"-1":    {`{"hold_minutes":-1}`, 5},
		"text":  {`{"hold_minutes":"x"}`, 5},
	} {
		fakeSettings(t, c.raw, nil)
		if got := loadSettings().holdMinutes(); got != c.want {
			t.Errorf("%s: hold %d, want %d", name, got, c.want)
		}
	}
}

func TestAlertEmailSetting(t *testing.T) {
	long := strings.Repeat("a", 250) + "@b.cd"
	for name, c := range map[string]struct{ raw, want string }{
		"unset":    {`{}`, ""},
		"valid":    {`{"alert_email":"owner@example.org"}`, "owner@example.org"},
		"trimmed":  {`{"alert_email":" owner@example.org "}`, "owner@example.org"},
		"no at":    {`{"alert_email":"nope"}`, ""},
		"no local": {`{"alert_email":"@example.org"}`, ""},
		"no host":  {`{"alert_email":"owner@"}`, ""},
		"space":    {`{"alert_email":"own er@example.org"}`, ""},
		"two ats":  {`{"alert_email":"a@b@example.org"}`, ""},
		"255":      {`{"alert_email":"` + long + `"}`, ""},
	} {
		fakeSettings(t, c.raw, nil)
		if got := loadSettings().AlertEmail; got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	if len(long) != 255 {
		t.Fatalf("long is %d bytes", len(long))
	}
	fakeSettings(t, `{"alert_email":"`+strings.Repeat("a", 249)+`@b.cd"}`, nil)
	if loadSettings().AlertEmail == "" {
		t.Error("254 bytes must be kept")
	}
}

func TestReviewURLSetting(t *testing.T) {
	for name, c := range map[string]struct{ raw, want string }{
		"unset":      {`{}`, ""},
		"https":      {`{"review_url":"https://reviews.example.org/walk?x=1"}`, "https://reviews.example.org/walk?x=1"},
		"trimmed":    {`{"review_url":" https://reviews.example.org/walk "}`, "https://reviews.example.org/walk"},
		"http":       {`{"review_url":"http://reviews.example.org/walk"}`, ""},
		"javascript": {`{"review_url":"javascript:alert(1)"}`, ""},
		"data":       {`{"review_url":"data:text/html,x"}`, ""},
		"no host":    {`{"review_url":"https://"}`, ""},
		"space":      {`{"review_url":"https://reviews.example.org/a b"}`, ""},
		"control":    {`{"review_url":"https://reviews.example.org/a\u0007b"}`, ""},
		"empty":      {`{"review_url":""}`, ""},
		"too long":   {`{"review_url":"https://example.org/` + strings.Repeat("a", 300) + `"}`, ""},
		"300":        {`{"review_url":"https://example.org/` + strings.Repeat("a", 300-len("https://example.org/")) + `"}`, "https://example.org/" + strings.Repeat("a", 300-len("https://example.org/"))},
	} {
		fakeSettings(t, c.raw, nil)
		if got := loadSettings().ReviewURL; got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestClientHoldSettings(t *testing.T) {
	get := func(s settings) [4]int {
		return [4]int{s.clientHolds(), s.clientHoldPlaces(), s.networkHolds(), s.networkHoldPlaces()}
	}
	for name, c := range map[string]struct {
		raw  string
		want [4]int
	}{
		"unset":    {`{}`, [4]int{2, 8, 6, 24}},
		"in range": {`{"client_holds":3,"client_hold_places":12,"network_holds":9,"network_hold_places":40}`, [4]int{3, 12, 9, 40}},
		"minimum":  {`{"client_holds":1,"client_hold_places":1,"network_holds":1,"network_hold_places":1}`, [4]int{1, 1, 1, 1}},
		"maximum":  {`{"client_holds":20,"client_hold_places":1000,"network_holds":100,"network_hold_places":10000}`, [4]int{20, 1000, 100, 10000}},
		"zero":     {`{"client_holds":0,"client_hold_places":0,"network_holds":0,"network_hold_places":0}`, [4]int{2, 8, 6, 24}},
		"negative": {`{"client_holds":-1,"client_hold_places":-1,"network_holds":-1,"network_hold_places":-1}`, [4]int{2, 8, 6, 24}},
		"over":     {`{"client_holds":21,"client_hold_places":1001,"network_holds":101,"network_hold_places":10001}`, [4]int{2, 8, 6, 24}},
	} {
		fakeSettings(t, c.raw, nil)
		if got := get(loadSettings()); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestCoarseHoldSettings(t *testing.T) {
	for name, c := range map[string]struct {
		raw  string
		want [2]int
	}{
		"unset":    {`{}`, [2]int{2, 12}},
		"in range": {`{"slot_holds":3,"site_holds":40}`, [2]int{3, 40}},
		"minimum":  {`{"slot_holds":1,"site_holds":1}`, [2]int{1, 1}},
		"maximum":  {`{"slot_holds":50,"site_holds":1000}`, [2]int{50, 1000}},
		"zero":     {`{"slot_holds":0,"site_holds":0}`, [2]int{2, 12}},
		"negative": {`{"slot_holds":-1,"site_holds":-1}`, [2]int{2, 12}},
		"over":     {`{"slot_holds":51,"site_holds":1001}`, [2]int{2, 12}},
	} {
		fakeSettings(t, c.raw, nil)
		s := loadSettings()
		if got := [2]int{s.slotHolds(), s.siteHolds()}; got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
