package main

import (
	"strings"
	"testing"
)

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
	readme := readFile(t, "README.md")
	if !strings.HasPrefix(readme, "# service-booking\n\n"+loadManifest(t).Description+"\n") {
		t.Error("README does not start with the plugin name and the manifest description")
	}
	for _, h := range []string{"Use", "Settings", "Permissions", "Data kept", "Limits", "Build", "License"} {
		if !strings.Contains(readme, "\n## "+h+"\n") {
			t.Errorf("README has no %q section", h)
		}
	}
}

// Every permission is explained in the README.
func TestReadmeExplainsPermissions(t *testing.T) {
	section := readmeSection(t, "Permissions")
	for _, p := range loadManifest(t).Permissions {
		if !strings.Contains(section, "- `"+p+"`") {
			t.Errorf("README Permissions does not explain %s", p)
		}
	}
}

func TestReadmeSettings(t *testing.T) {
	section := readmeSection(t, "Settings")
	for k := range loadManifest(t).Settings.Properties {
		if !strings.Contains(section, "`"+k+"`") {
			t.Errorf("README Settings does not mention %s", k)
		}
	}
}

func TestReadmePagePaths(t *testing.T) {
	readme := readFile(t, "README.md")
	paths := loadManifest(t).PagePaths
	if len(paths) != 6 {
		t.Fatalf("%d page paths, want 6", len(paths))
	}
	for _, p := range paths {
		if !strings.Contains(readme, "`"+p+"`") {
			t.Errorf("README does not mention the page path %s", p)
		}
	}
}

func TestReadmeDataKept(t *testing.T) {
	section := readmeSection(t, "Data kept")
	for _, want := range []string{"| Field |", "retention_client_months", "retention_test_months", "retention_voucher_years"} {
		if !strings.Contains(section, want) {
			t.Errorf("Data kept does not contain %q", want)
		}
	}
}

// The menu sections, the price rule, the order and the refresh time are
// documented.
func TestReadmeMenu(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, want := range []string{"service_menu", "team_grid", "book_button", "section-dispatch", "/appointments?service=", "Order", "from", "15 seconds"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README does not mention %q", want)
		}
	}
	if strings.Contains(readme, "render nothing yet") {
		t.Error("README still says the template functions render nothing")
	}
}

// The Stripe setup names the webhook path and all five events the handler reads.
func TestReadmePayments(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, want := range []string{"### Payments", "/p/service-booking/stripe/webhook", "`checkout.session.completed`", "`checkout.session.expired`",
		"`payment_intent.succeeded`", "`payment_intent.payment_failed`", "`charge.refunded`", "`stripe_secret_key`", "`stripe_webhook_secret`"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README does not mention %s", want)
		}
	}
	if strings.Contains(readme, "(online payments)") || strings.Contains(readme, "until online payment ships") || strings.Contains(readme, "no online payment yet") {
		t.Error("README still says online payment is not shipped")
	}
}

// The visits part is explained: the section, the four settings and the data it keeps.
func TestReadmeVisits(t *testing.T) {
	for _, want := range []string{"### Visits at the customer's address", "### After-visit email", "`area_type`", "`travel_minutes`", "`after_visit_email`", "`review_url`"} {
		if !strings.Contains(readFile(t, "README.md"), want) {
			t.Errorf("README does not mention %s", want)
		}
	}
	data := readmeSection(t, "Data kept")
	for _, want := range []string{"Visit address, postcode and access notes", "never logs it"} {
		if !strings.Contains(data, want) {
			t.Errorf("Data kept does not mention %q", want)
		}
	}
	if limits := readmeSection(t, "Limits"); !strings.Contains(limits, "6 arrival windows") {
		t.Error("Limits does not mention the arrival windows")
	}
}

func TestChangelogVersion(t *testing.T) {
	if want := "## " + loadManifest(t).Version; !strings.Contains(readFile(t, "CHANGELOG.md"), want) {
		t.Errorf("CHANGELOG.md has no %q", want)
	}
}

// The repository is public: no planning or machine-specific text in what ships.
func TestPublicTextNeutral(t *testing.T) {
	banned := []string{".p" + "i/", "Goland" + "Projects", "/ho" + "me/", "brief", "prompt.md"}
	for _, f := range []string{"README.md", "CHANGELOG.md", "ui/index.html", "ui/app.css", "ui/app.js"} {
		src := strings.ToLower(readFile(t, f))
		for _, b := range banned {
			if strings.Contains(src, strings.ToLower(b)) {
				t.Errorf("%s contains %q", f, b)
			}
		}
	}
}

func TestReadmeBookFlow(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, want := range []string{"`/appointments`", "`/my-appointment`", "`reminder_hours`", "`sbk_test_records`", "Call to book", "site address"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README does not mention %s", want)
		}
	}
	if strings.Contains(readme, "render nothing until online booking ships") {
		t.Error("README still says the booking pages render nothing")
	}
	for _, m := range []string{"Use", "Data kept", "Limits"} {
		_ = readmeSection(t, m)
	}
	if !strings.Contains(readmeSection(t, "Data kept"), "`sbk_test_records`") {
		t.Error("Data kept does not list the test records table")
	}
}

// The gift voucher section names the pages, the retention and the codes, and
// the data table no longer calls the voucher data a later version.
func TestReadmeVouchers(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, want := range []string{"### Gift vouchers", "`/gift-vouchers`", "`/voucher`", "`retention_voucher_years`", "`voucher_amounts`", "`voucher_validity_months`"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README does not mention %s", want)
		}
	}
	for _, line := range strings.Split(readme, "\n") {
		if strings.HasPrefix(line, "| Voucher buyer and recipient") && strings.Contains(line, "later version") {
			t.Error("the voucher data row still says later version")
		}
	}
	if strings.Contains(readme, "Gift vouchers and the front desk come in later versions") || strings.Contains(readme, "There are no gift vouchers yet") {
		t.Error("README still says gift vouchers are not shipped")
	}
}

// The video, form and follow-up features are explained.
func TestReadmeVideoAndForms(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, want := range []string{"### Video appointments, discreet messages and forms", "`discreet_messages`", "`ask_birth_date`", "`intake_link_key`", "`accepting_new`", "`video_link`", "`only_after`"} {
		if !strings.Contains(readme, want) && !strings.Contains(readme, strings.ToLower(want)) {
			t.Errorf("README does not mention %s", want)
		}
	}
}
