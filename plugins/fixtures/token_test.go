package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	sdk "hatamoto.dev/sdk"
)

var tokenTestKey = []byte("0123456789abcdef0123456789abcdef")

func TestResultTokenVerify(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	exp := now.Add(48 * time.Hour)
	good := signResult(tokenTestKey, 7, 3, exp)
	parts := strings.Split(good, ".")
	flip := func(s string) string {
		b := []byte(s)
		if b[0] == 'A' {
			b[0] = 'B'
		} else {
			b[0] = 'A'
		}
		return string(b)
	}
	tests := []struct {
		name string
		tok  string
		now  time.Time
		ok   bool
	}{
		{"valid", good, now, true},
		{"altered mac", parts[0] + "." + parts[1] + "." + parts[2] + "." + flip(parts[3]), now, false},
		{"other match", "8." + parts[1] + "." + parts[2] + "." + parts[3], now, false},
		{"other side", parts[0] + ".4." + parts[2] + "." + parts[3], now, false},
		{"expired", good, exp.Add(time.Second), false},
		{"expires at the second", good, exp, false},
		{"three parts", strings.Join(parts[:3], "."), now, false},
		{"five parts", good + ".1", now, false},
		{"non numeric", "x." + parts[1] + "." + parts[2] + "." + parts[3], now, false},
		{"negative", "-7." + parts[1] + "." + parts[2] + "." + parts[3], now, false},
		{"plus sign", "+7." + parts[1] + "." + parts[2] + "." + parts[3], now, false},
		{"zero", "0." + parts[1] + "." + parts[2] + "." + parts[3], now, false},
		{"empty", "", now, false},
		{"very long", good + strings.Repeat("a", 500), now, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c, ok := parseResultToken(tokenTestKey, tc.tok, tc.now)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
			if ok && (c.MatchID != 7 || c.SideID != 3 || !c.Expires.Equal(exp)) {
				t.Fatalf("claim %+v", c)
			}
		})
	}
	if _, ok := parseResultToken([]byte("another key another key another!"), good, now); ok {
		t.Fatal("token verified under another key")
	}
}

func TestResultTokenExpiry(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Skip("no tz data")
	}
	tests := []struct {
		name    string
		kickoff time.Time
		loc     *time.Location
		days    int
		want    time.Time
	}{
		{"saturday plus two", time.Date(2026, 12, 12, 14, 0, 0, 0, london), london, 2, time.Date(2026, 12, 14, 23, 59, 59, 0, london)},
		{"clocks go back", time.Date(2026, 10, 24, 14, 0, 0, 0, london), london, 2, time.Date(2026, 10, 26, 23, 59, 59, 0, london)},
		{"late kickoff in utc", time.Date(2026, 12, 12, 23, 30, 0, 0, time.UTC), london, 1, time.Date(2026, 12, 13, 23, 59, 59, 0, london)},
		{"utc", time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC), time.UTC, 2, time.Date(2026, 12, 14, 23, 59, 59, 0, time.UTC)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := linkExpiry(tc.kickoff, tc.loc, tc.days)
			if !got.Equal(tc.want) {
				t.Fatalf("expiry %v, want %v", got, tc.want)
			}
		})
	}
	got := linkExpiry(time.Date(2026, 10, 24, 14, 0, 0, 0, london), london, 2)
	if got.Weekday() != time.Monday || got.UTC().Hour() != 23 {
		t.Fatalf("across the clock change: %v (%v)", got, got.UTC())
	}
}

func fakeKV(t *testing.T, store map[string]string, kvErr error) (sets *int) {
	t.Helper()
	cachedKey = nil
	old := callHost
	t.Cleanup(func() { callHost = old; cachedKey = nil })
	sets = new(int)
	callHost = func(fn string, args, out any) error {
		if kvErr != nil {
			return kvErr
		}
		a := args.(map[string]string)
		switch fn {
		case sdk.FnKVGet:
			v, ok := store[a["key"]]
			*out.(*kvValue) = kvValue{Found: ok, Value: v}
		case sdk.FnKVSet:
			*sets++
			store[a["key"]] = a["value"]
		default:
			t.Fatalf("unexpected host call %s", fn)
		}
		return nil
	}
	return sets
}

func TestResultTokenKeyFirstUse(t *testing.T) {
	store := map[string]string{}
	sets := fakeKV(t, store, nil)
	key, err := resultKey()
	if err != nil || len(key) != 32 || *sets != 1 {
		t.Fatalf("first use: key %d bytes, sets %d, err %v", len(key), *sets, err)
	}
	// A fresh instance reads the stored key and writes nothing.
	cachedKey = nil
	again, err := resultKey()
	if err != nil || string(again) != string(key) || *sets != 1 {
		t.Fatalf("second use: same %v, sets %d, err %v", string(again) == string(key), *sets, err)
	}

	sets = fakeKV(t, map[string]string{}, errors.New("host down"))
	if _, err := resultKey(); err == nil {
		t.Fatal("kv error returned a key")
	}
	if cachedKey != nil {
		t.Fatal("failed lookup cached a key")
	}
	fakeKV(t, map[string]string{resultKeyName: "short"}, nil)
	if _, err := resultKey(); err == nil {
		t.Fatal("unusable stored key accepted")
	}
}

func TestResultTokenFormToken(t *testing.T) {
	a := formToken(tokenTestKey, "1.2.3.abc")
	if a != formToken(tokenTestKey, "1.2.3.abc") {
		t.Fatal("same token, different form token")
	}
	if a == formToken(tokenTestKey, "1.2.3.abd") {
		t.Fatal("other token, same form token")
	}
	if a == formToken([]byte("another key another key another!"), "1.2.3.abc") {
		t.Fatal("other key, same form token")
	}
	if h := tokenHash("1.2.3.abc"); len(h) != 64 {
		t.Fatalf("hash length %d", len(h))
	}
}
