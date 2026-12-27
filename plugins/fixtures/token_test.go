package main

import (
	"encoding/base64"
	"encoding/json"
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

// keyHost fakes kv and the fx_secrets table. secrets is the table; kv the legacy store.
type keyHost struct {
	kv, secrets map[string]string
	kvErr       error
	kvSets      int
	dbCalls     int
}

func fakeKeyHost(t *testing.T, kv map[string]string, kvErr error) *keyHost {
	t.Helper()
	cachedKey = nil
	h := &keyHost{kv: kv, secrets: map[string]string{}, kvErr: kvErr}
	old := callHost
	t.Cleanup(func() { callHost = old; cachedKey = nil })
	callHost = func(fn string, args, out any) error {
		switch fn {
		case sdk.FnKVGet, sdk.FnKVSet:
			if h.kvErr != nil {
				return h.kvErr
			}
			a := args.(map[string]string)
			if fn == sdk.FnKVSet {
				h.kvSets++
				h.kv[a["key"]] = a["value"]
				return nil
			}
			v, ok := h.kv[a["key"]]
			*out.(*kvValue) = kvValue{Found: ok, Value: v}
		case sdk.FnDBQuery:
			h.dbCalls++
			a := args.(map[string]any)
			sql, params := a["sql"].(string), a["args"].([]any)
			name := params[0].(string)
			if sql == sqlResultKey {
				if _, ok := h.secrets[name]; !ok {
					h.secrets[name] = params[1].(string)
				}
			}
			rows := [][]string{}
			if v, ok := h.secrets[name]; ok {
				rows = [][]string{{`"` + v + `"`}}
			}
			raw := `{"rows":[`
			for i, r := range rows {
				if i > 0 {
					raw += ","
				}
				raw += `[` + r[0] + `]`
			}
			return json.Unmarshal([]byte(raw+`]}`), out)
		default:
			t.Fatalf("unexpected host call %s", fn)
		}
		return nil
	}
	return h
}

func TestResultTokenKeyFirstUse(t *testing.T) {
	h := fakeKeyHost(t, map[string]string{}, nil)
	key, err := resultKey()
	if err != nil || len(key) != 32 || len(h.secrets) != 1 || h.kvSets != 0 {
		t.Fatalf("first use: key %d bytes, secrets %d, kv sets %d, err %v", len(key), len(h.secrets), h.kvSets, err)
	}
	// A fresh instance reads the stored key and writes nothing.
	cachedKey = nil
	again, err := resultKey()
	if err != nil || string(again) != string(key) {
		t.Fatalf("second use: same %v, err %v", string(again) == string(key), err)
	}
	// Cached: no further host call.
	calls := h.dbCalls
	if _, err := resultKey(); err != nil || h.dbCalls != calls {
		t.Fatalf("cached key made %d host calls, err %v", h.dbCalls-calls, err)
	}

	h = fakeKeyHost(t, map[string]string{}, errors.New("host down"))
	if _, err := resultKey(); err == nil {
		t.Fatal("plain kv error returned a key")
	}
	if cachedKey != nil {
		t.Fatal("failed lookup cached a key")
	}
	h = fakeKeyHost(t, map[string]string{resultKeyName: "short"}, nil)
	if _, err := resultKey(); err == nil {
		t.Fatal("unusable kv key accepted")
	}
	h = fakeKeyHost(t, map[string]string{}, nil)
	h.secrets[resultKeyName] = "short"
	if _, err := resultKey(); err == nil {
		t.Fatal("unusable stored key accepted")
	}
}

func TestResultKeyAdoptsKV(t *testing.T) {
	legacy := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	h := fakeKeyHost(t, map[string]string{resultKeyName: legacy}, nil)
	key, err := resultKey()
	if err != nil || string(key) != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("key %q, err %v", key, err)
	}
	if h.secrets[resultKeyName] != legacy || h.kv[resultKeyName] != legacy || h.kvSets != 0 {
		t.Fatal("kv key must be copied to fx_secrets and stay in kv")
	}
}

func TestResultKeyKVErrorDoesNotStoreFreshKey(t *testing.T) {
	legacy := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	h := fakeKeyHost(t, map[string]string{resultKeyName: legacy}, &sdk.HostError{Code: sdk.ErrUnavailable})
	if _, err := resultKey(); err == nil {
		t.Fatal("kv failure returned a key")
	}
	if len(h.secrets) != 0 || cachedKey != nil {
		t.Fatalf("kv failure stored a key: secrets %d", len(h.secrets))
	}
	h.kvErr = nil // the next call retries and adopts the kv key
	key, err := resultKey()
	if err != nil || string(key) != "0123456789abcdef0123456789abcdef" || h.secrets[resultKeyName] != legacy {
		t.Fatalf("retry: key %q, err %v", key, err)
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
