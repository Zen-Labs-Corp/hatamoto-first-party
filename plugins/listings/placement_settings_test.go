package main

import "testing"

func TestPlaceSettingsDefaults(t *testing.T) {
	p := readPlaceSettings(map[string]any{})
	want := placeSettings{HoldMinutes: 30, ReminderDays: 7, FeaturedCap: 3, TestModeNote: true}
	if p != want {
		t.Errorf("defaults = %+v, want %+v", p, want)
	}
	if p.stripeReady() {
		t.Error("empty keys are ready")
	}
}

func TestPlaceSettingsParse(t *testing.T) {
	p := readPlaceSettings(map[string]any{
		"stripe_secret_key": "sk_test_abcdefghij12", "stripe_webhook_secret": "whsec_abcdefghij12",
		"placement_hold_minutes": 45.0, "reminder_days": "10", "featured_cap": 6.0, "test_mode_note": false,
	})
	if p.HoldMinutes != 45 || p.ReminderDays != 10 || p.FeaturedCap != 6 || p.TestModeNote || !p.stripeReady() {
		t.Errorf("parsed = %+v", p)
	}
}

func TestPlaceSettingsInvalid(t *testing.T) {
	p := readPlaceSettings(map[string]any{
		"stripe_secret_key": "pk_test_abcdefghij12", "stripe_webhook_secret": "whsec_short",
		"placement_hold_minutes": 10.0, "featured_cap": 9.0, "reminder_days": 0.0,
	})
	if p.StripeKey != "" || p.WebhookSecret != "" {
		t.Error("invalid keys kept")
	}
	if p.HoldMinutes != 30 || p.FeaturedCap != 3 || p.ReminderDays != 7 {
		t.Errorf("out of range values kept: %+v", p)
	}
}

func TestPlaceSettingsTestMode(t *testing.T) {
	for key, want := range map[string]bool{
		"sk_test_abcdefghij12": true, "rk_test_abcdefghij12": true, "sk_live_abcdefghij12": false, "": false,
	} {
		if got := (placeSettings{StripeKey: key}).testMode(); got != want {
			t.Errorf("testMode(%q) = %v, want %v", key, got, want)
		}
	}
}

func TestStripeKeysAreWriteOnly(t *testing.T) {
	m := loadManifest(t)
	for _, k := range []string{"stripe_secret_key", "stripe_webhook_secret"} {
		raw, ok := m.Settings.Properties[k]
		if !ok {
			t.Fatalf("no %s setting", k)
		}
		if !raw.WriteOnly {
			t.Errorf("%s is not writeOnly", k)
		}
	}
}

// placementSettingKeys are the six paid placement settings of the manifest.
var placementSettingKeys = map[string]bool{
	"stripe_secret_key": true, "stripe_webhook_secret": true, "placement_hold_minutes": true,
	"reminder_days": true, "featured_cap": true, "test_mode_note": true,
}
