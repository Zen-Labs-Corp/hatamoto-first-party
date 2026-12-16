package main

import (
	"strings"
	"testing"
)

func TestReadmeSections(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, h := range []string{"Use", "Settings", "Sections", "Payments", "Permissions", "Page paths", "Data kept", "Limits", "Build", "License"} {
		if !strings.Contains(readme, "\n## "+h+"\n") {
			t.Errorf("README has no %q section", h)
		}
	}
}

// Every permission is explained in the README.
func TestReadmeExplainsPermissions(t *testing.T) {
	m := loadManifest(t)
	_, after, ok := strings.Cut(readFile(t, "README.md"), "## Permissions")
	if !ok {
		t.Fatal("README has no Permissions section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	for _, p := range m.Permissions {
		if !strings.Contains(section, "- `"+p+"`") {
			t.Errorf("README Permissions does not explain %s", p)
		}
	}
}

func TestReadmeMentions(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, want := range []string{"TABLE_BOOKING_TEST_DATABASE_URL", "7+", "covers", "menu_board", "key_url", "/reserve", "diet:", "HMAC", "tb_slots", "booking_widget", "stripe/webhook", "checkout.session.completed", "no-show", "cancel_window_hours", "Private dining enquiries", "space_cards", "experience_cards", "tb_enquire_button", "tb_enquiries", "tb_area_holds", "retention_enquiry_months", "We reply within one working day. Nothing is booked or charged yet.", "23 hours", "exclusive", "Gift cards", "outstanding", "void", "retention_giftcard_years", "seated", "retention_booking_months", "walk-in", "guest:"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README does not mention %q", want)
		}
	}
}

func TestContractRows(t *testing.T) {
	contract := readFile(t, "CONTRACT.md")
	for _, want := range []string{"## Built so far", "`experience_cards`", "`GET /admin/status`", "/admin/setup/{kind}/{id}/delete", "001_setup.sql", "tb_combo_tables", "`GET /admin/menus`", "`menu_items`", "002_engine.sql", "`GET /slots`", "tb_table_claims", "003_payments.sql", "`POST /book/pay`", "tb_payments", "`POST /enquire`", "`GET /admin/enquiries`", "`POST /admin/enquiries/{id}/deposit`", "004_spaces.sql", "tb_enquiries", "tb_area_holds", "`tb_enquire_button`", "retention_enquiry_months", "005_giftcards.sql", "tb_gift_cards", "`POST /gift-cards/buy`", "`GET /admin/desk`", "`GET /admin/exports/bookings.csv`", "006_desk.sql", "tb_table_blocks", "table_blocks"} {
		if !strings.Contains(contract, want) {
			t.Errorf("CONTRACT.md does not mention %q", want)
		}
	}
	before, _, _ := strings.Cut(contract, "## Built so far")
	n := 0
	for _, line := range strings.Split(before, "\n") {
		if strings.HasPrefix(line, "- **C") {
			n++
		}
	}
	if n != 8 {
		t.Errorf("CONTRACT.md has %d decision lines before Built so far, want 8", n)
	}
	for _, name := range []string{"CONTRACT.md", "README.md"} {
		text := readFile(t, name)
		for _, bad := range []string{".p" + "i/", "Goland" + "Projects", "/ho" + "me/", "\u2013", "\u2014"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s contains %q", name, bad)
			}
		}
	}
}
