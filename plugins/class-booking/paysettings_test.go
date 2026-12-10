package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestHoldMinutesDefaultAndClamp(t *testing.T) {
	h := newFakeHost(t)
	for _, c := range []struct {
		doc  string
		want int
	}{{`{}`, 30}, {`{"hold_minutes":29}`, 30}, {`{"hold_minutes":121}`, 30}, {`{"hold_minutes":45}`, 45}, {`{"hold_minutes":120}`, 120}} {
		h.settings = c.doc
		s, _ := loadSettings()
		if s.HoldMinutes != c.want {
			t.Errorf("%s: HoldMinutes = %d, want %d", c.doc, s.HoldMinutes, c.want)
		}
	}
}

func TestHoldUntil(t *testing.T) {
	at := time.Date(2030, 1, 1, 10, 0, 0, 0, time.UTC)
	if got := holdUntil(settings{HoldMinutes: 30}, at); !got.Equal(at.Add(35 * time.Minute)) {
		t.Errorf("holdUntil = %v", got)
	}
}

func TestStripeConfigReady(t *testing.T) {
	h := newFakeHost(t)
	for _, c := range []struct {
		name, doc string
		ready     bool
	}{
		{"both", `{"stripe_secret_key":"sk_test_fakekey001","stripe_webhook_secret":"whsec_fakehook01"}`, true},
		{"key only", `{"stripe_secret_key":"sk_test_fakekey001"}`, false},
		{"secret only", `{"stripe_webhook_secret":"whsec_fakehook01"}`, false},
		{"bad key", `{"stripe_secret_key":"pk_test_fakekey001","stripe_webhook_secret":"whsec_fakehook01"}`, false},
		{"bad secret", `{"stripe_secret_key":"sk_test_fakekey001","stripe_webhook_secret":"nope"}`, false},
		{"empty", `{}`, false},
		{"not json", `[1]`, false},
	} {
		h.settings = c.doc
		cfg, err := loadStripeConfig()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if cfg.ready() != c.ready {
			t.Errorf("%s: ready = %v, want %v", c.name, cfg.ready(), c.ready)
		}
	}
}

func TestStripeConfigMode(t *testing.T) {
	for key, want := range map[string]string{
		"sk_test_fakekey001": "test", "rk_test_fakekey001": "test",
		"sk_live_fakekey001": "live", "rk_live_fakekey001": "live", "": "",
	} {
		if got := (stripeConfig{SecretKey: key}).mode(); got != want {
			t.Errorf("mode(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestStripeConfigNeverPrints(t *testing.T) {
	c := stripeConfig{SecretKey: "sk_test_fakekey001", WebhookSecret: "whsec_fakehook01"}
	b, _ := json.Marshal(c)
	for _, out := range []string{fmt.Sprintf("%v", c), fmt.Sprintf("%+v", c), fmt.Sprintf("%#v", c), fmt.Sprintf("%s", c), string(b),
		fmt.Sprintf("%v", &c)} {
		if strings.Contains(out, "fakekey") || strings.Contains(out, "fakehook") {
			t.Errorf("secret printed: %s", out)
		}
	}
}
