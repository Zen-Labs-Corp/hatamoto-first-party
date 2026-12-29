package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSettingsImportDefaults(t *testing.T) {
	for mode, want := range map[string]string{"": "dry", "dry": "dry", "off": "off", "other": "dry"} {
		if got := (settings{ReconcileMode: mode}).reconcileMode(); got != want {
			t.Errorf("mode %q -> %q, want %q", mode, got, want)
		}
	}
	for slug, want := range map[string]string{"pro": "pro", "a-b": "a-b", "Pro!": "", "-x": "", "": "", strings.Repeat("a", 41): ""} {
		if got := (settings{ImportDefaultTier: slug}).defaultTier(); got != want {
			t.Errorf("tier %q -> %q, want %q", slug, got, want)
		}
	}
}

func TestSettingsOrderYears(t *testing.T) {
	for in, want := range map[int]int{-1: 10, 0: 10, 1: 1, 3: 3, 12: 12, 13: 12, 99: 12} {
		if got := (settings{OrderRetentionYears: in}).orderYears(); got != want {
			t.Errorf("order_retention_years %d -> %d, want %d", in, got, want)
		}
	}
}

func TestSettingsSigninPerAddress(t *testing.T) {
	i := func(n int) *int { return &n }
	for in, want := range map[*int]int{nil: 30, i(-1): 30, i(0): 0, i(1): 1, i(50): 50, i(1000): 1000, i(5000): 1000} {
		if got := (settings{SigninPerAddressHour: in}).signinPerAddress(); got != want {
			t.Errorf("signin_per_address_hour %v -> %d, want %d", in, got, want)
		}
	}
}

func TestSettingsDues(t *testing.T) {
	i := func(n int) *int { return &n }
	b := func(v bool) *bool { return &v }
	if !(settings{}).freeSignup() || !(settings{FreeSignup: b(true)}).freeSignup() || (settings{FreeSignup: b(false)}).freeSignup() {
		t.Error("free_signup")
	}
	for in, want := range map[int]int{-1: 30, 0: 30, 6: 30, 7: 7, 45: 45, 90: 90, 91: 30} {
		if got := (settings{InvoiceDaysUntilDue: i(in)}).invoiceDays(); got != want {
			t.Errorf("invoice_days_until_due %d -> %d, want %d", in, got, want)
		}
	}
	if (settings{}).invoiceDays() != 30 {
		t.Error("invoice days unset")
	}
	for in, want := range map[string]string{"": "until_due", "until_due": "until_due", "none": "none", "x": "until_due"} {
		if got := (settings{InvoiceFirstAccess: in}).firstAccess(); got != want {
			t.Errorf("invoice_first_access %q -> %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"": "prorate", "prorate": "prorate", "full": "full", "x": "prorate"} {
		if got := (settings{FirstPayment: in}).firstPayment(); got != want {
			t.Errorf("first_payment %q -> %q, want %q", in, got, want)
		}
	}
	for in, want := range map[int]int{-1: 30, 0: 0, 1: 1, 90: 90, 91: 30} {
		if got := (settings{RenewalReminderDays: i(in)}).reminderDays(); got != want {
			t.Errorf("renewal_reminder_days %d -> %d, want %d", in, got, want)
		}
	}
	if (settings{}).reminderDays() != 30 {
		t.Error("reminder days unset")
	}
}

func TestSettingsDirectoryDefaults(t *testing.T) {
	var zero settings
	if zero.DirectoryEnabled || zero.dirMode() != "public" || !zero.dirApproval() || zero.dirConsentVersion() != 1 || zero.dirPageSize() != 24 {
		t.Errorf("defaults: %+v", zero)
	}
	if zero.dirConsentText() != defaultDirConsent || (settings{DirectoryConsentText: "  "}).dirConsentText() != defaultDirConsent {
		t.Error("an empty consent text must fall back to the neutral sentence")
	}
	if got := (settings{DirectoryConsentText: " Mine "}).dirConsentText(); got != "Mine" {
		t.Errorf("consent text %q", got)
	}
	off := false
	if (settings{DirectoryApproval: &off}).dirApproval() {
		t.Error("approval switched off must stay off")
	}
	for in, want := range map[string]string{"": "public", "public": "public", "members": "members", "x": "public"} {
		if got := (settings{DirectoryMode: in}).dirMode(); got != want {
			t.Errorf("mode %q -> %q, want %q", in, got, want)
		}
	}
	for in, want := range map[int]int{-1: 1, 0: 1, 1: 1, 5: 5} {
		if got := (settings{DirectoryConsentVersion: in}).dirConsentVersion(); got != want {
			t.Errorf("consent version %d -> %d, want %d", in, got, want)
		}
	}
	for in, want := range map[int]int{-3: 24, 0: 24, 1: 1, 30: 30, 48: 48, 49: 48, 500: 48} {
		if got := (settings{DirectoryPageSize: in}).dirPageSize(); got != want {
			t.Errorf("page size %d -> %d, want %d", in, got, want)
		}
	}
}

func TestSettingsSignInEnabled(t *testing.T) {
	for in, want := range map[string]bool{`{}`: true, `{"sign_in_enabled":false}`: false, `{"sign_in_enabled":true}`: true} {
		var s settings
		if err := json.Unmarshal([]byte(in), &s); err != nil {
			t.Fatal(err)
		}
		if got := s.signInEnabled(); got != want {
			t.Errorf("%s -> %v, want %v", in, got, want)
		}
	}
}
