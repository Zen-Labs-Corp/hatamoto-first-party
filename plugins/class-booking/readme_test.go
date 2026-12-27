package main

import (
	"regexp"
	"strings"
	"testing"
)

// readmeSection is the text under "## name" up to the next "## ".
func readmeSection(t *testing.T, name string) string {
	t.Helper()
	_, after, ok := strings.Cut(readFile(t, "README.md"), "\n## "+name+"\n")
	if !ok {
		t.Fatalf("README has no %q section", name)
	}
	section, _, _ := strings.Cut(after, "\n## ")
	return section
}

func TestReadmeSections(t *testing.T) {
	for _, h := range []string{"Use", "Settings", "Permissions", "Data kept", "Limits", "Build", "License"} {
		readmeSection(t, h)
	}
	if !strings.Contains(readmeSection(t, "Use"), "Time zone") {
		t.Error("README Use does not tell the owner to set the time zone")
	}
	if !strings.Contains(readFile(t, "README.md"), m(t).Description) {
		t.Error("README does not carry the manifest description")
	}
}

func m(t *testing.T) manifestFile { return loadManifest(t) }

// TestReadmeSettings: every settings key has its line.
func TestReadmeSettings(t *testing.T) {
	section := readmeSection(t, "Settings")
	for k := range m(t).Settings.Properties {
		if !strings.Contains(section, "- `"+k+"`:") {
			t.Errorf("README Settings has no line for %s", k)
		}
	}
}

// TestReadmeExplainsPermissions: every permission has a line, and no other.
func TestReadmeExplainsPermissions(t *testing.T) {
	section := readmeSection(t, "Permissions")
	want := map[string]bool{}
	for _, p := range m(t).Permissions {
		want[p] = true
		if !strings.Contains(section, "- `"+p+"`:") {
			t.Errorf("README Permissions does not explain %s", p)
		}
	}
	for _, got := range regexp.MustCompile("(?m)^- `([a-z.]+)`:").FindAllStringSubmatch(section, -1) {
		if !want[got[1]] {
			t.Errorf("README explains %s, which the manifest does not request", got[1])
		}
	}
	for _, want := range []string{"api.stripe.com", "stripe-signature"} {
		if !strings.Contains(section, want) {
			t.Errorf("README Permissions does not mention %s", want)
		}
	}
}

// TestReadmeStripeSetup: the owner is told the webhook address, every event
// to select, and to start with test keys.
func TestReadmeStripeSetup(t *testing.T) {
	section := readmeSection(t, "Stripe setup")
	for _, want := range []string{"/p/class-booking/stripe/webhook", "test keys", "customer portal", "whsec_", "live keys"} {
		if !strings.Contains(section, want) {
			t.Errorf("README Stripe setup does not say %q", want)
		}
	}
	for typ := range hookTypes {
		if !strings.Contains(section, "`"+typ+"`") {
			t.Errorf("README Stripe setup lacks the event %s", typ)
		}
	}
}

// TestReadmeConsumerRules: renewal terms, cancelling and receipts are explained.
func TestReadmeConsumerRules(t *testing.T) {
	section := readmeSection(t, "Limits")
	for _, want := range []string{"renew", "cancel", "receipt"} {
		if !strings.Contains(strings.ToLower(section), want) {
			t.Errorf("README Limits does not say %q", want)
		}
	}
}

func TestReadmeNeutral(t *testing.T) {
	text := readFile(t, "README.md")
	for _, bad := range []string{"local" + "host", "/ho" + "me/", ".p" + "i/", "Goland" + "Projects", "g" + "mail", "brief"} {
		if strings.Contains(text, bad) {
			t.Errorf("README contains %q", bad)
		}
	}
}

// TestReadmeDataKept: each kind of personal data has its reason and its
// retention in the README (ISC-9).
func TestReadmeDataKept(t *testing.T) {
	section := readmeSection(t, "Data kept")
	for _, want := range []string{
		"name, email address and an optional phone number", "Terms acceptances", "attendance", "Credits ledger", "Purchases",
		"Stripe customer and subscription ids", "never receives, stores or logs card data", "hashed", "30 days", "90 days",
		"`retention_months`", "24", "anonymised", "48 hours", "Delete my account", "Audit log",
		"Stripe checkout", "payment intent", "invoice", "cancels the customer's Stripe subscriptions",
		"desk sale", "cash or card", "last activity", "active or past due", "export",
		"first name and date of birth", "never on a public page",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("README Data kept does not say %q", want)
		}
	}
	// One line per table that can hold personal data, each with a reason.
	for _, field := range []string{"Customers", "Attendees", "Register", "Instructor emails", "Terms acceptances", "Bookings and attendance", "Credits ledger", "Purchases", "Memberships", "Sign-in tokens", "Auth sessions", "Webhook events", "Mail queue", "Rate counters", "Mail templates", "Audit log", "Customer export"} {
		if !strings.Contains(section, "- **"+field+"**:") {
			t.Errorf("README Data kept has no line for %s", field)
		}
	}
}

// TestReadmeClaimsNothingLater: the release has online booking and payment but
// the front desk, with reports still to come.
func TestReadmeClaimsNothingLater(t *testing.T) {
	use := readmeSection(t, "Use")
	if !strings.Contains(use, "come in later releases") {
		t.Error("README Use does not say what later releases bring")
	}
	if strings.Contains(use, "sends no email in this release") {
		t.Error("README Use still says the plugin sends no email")
	}
	if strings.Contains(readFile(t, "README.md"), "still ships in a later release") {
		t.Error("README still says the retention job is not shipped")
	}
}

// TestReadmeDesk: Use names every desk screen word and says who may add anyway.
func TestReadmeDesk(t *testing.T) {
	use := readmeSection(t, "Use")
	for _, want := range []string{"Front desk", "Customers", "Check in", "No-show", "Walk-in", "Paid at desk", "Export CSV", "Cancel session", "Cover instructor", "owner (not an editor) can choose **Add anyway**"} {
		if !strings.Contains(use, want) {
			t.Errorf("README Use does not say %q", want)
		}
	}
}

// TestReadmeRegisterLink: the register link is explained with its limits.
func TestReadmeRegisterLink(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, want := range []string{"/register", "register_link_hours_before", "first name and last initial", "without JavaScript", "end of the class's day"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README does not say %q", want)
		}
	}
}
