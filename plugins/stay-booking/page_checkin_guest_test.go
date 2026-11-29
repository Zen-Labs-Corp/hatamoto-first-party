package main

import (
	"regexp"
	"strings"
	"testing"
)

const savedGuestDoc = `{"b":{"id":42,"code":"CA-4K7Q","status":"confirmed","guest_name":"Marta Lindqvist","check_in":"2027-06-12",
"check_out":"2027-06-15","adults":2,"currency":"EUR","balance_cents":600,"city_tax_cents":600},"room":"Courtyard Double","unit":"104",
"c":{"status":"partial"},"g":[{"no":1,"first_name":"Marta","surname":"Lindqvist","nationality":"Sweden","birth_date":"1988-03-04",
"masked":{"document_no":"•••••4821"},"has_sealed":true,"complete":true,"deleted":false}]}`

func guestPageHost(t *testing.T, settingsJSON string) *checkinHost {
	t.Helper()
	h := newCheckinHost(t)
	h.db = bookingDB(savedGuestDoc)
	h.settings = settingsJSON
	atDay(t, 2027, 6, 10)
	return h
}

func inputNames(html string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`<(?:input|select)\b[^>]*?\sname="([^"]*)"`).FindAllStringSubmatch(html, -1) {
		out = append(out, m[1])
	}
	return out
}

func TestCheckinFlowGuestPageES(t *testing.T) {
	h := guestPageHost(t, `{"checkin_preset":"es","retention_id_days":30}`)
	b := checkinGet(t, h, pathCheckIn, map[string]string{qStep: "guest", qGuest: "1"})
	if b.Type != "stay_checkin_guest" {
		t.Fatalf("block %+v", b)
	}
	html := renderSection(t, b.Type, b.Content)
	names := inputNames(html)
	// 3 hidden (t, step, guest) + 14 preset fields.
	if len(names) != 17 {
		t.Errorf("%d inputs: %v", len(names), names)
	}
	for _, want := range []string{"Guest 1 of 2", "Spain preset", "Spanish law asks hotels", "delete them 30 days after you leave", "Next: guest 2", "(•••••4821)", `value="Marta"`, `value="1988-03-04"`} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	// A sealed field never carries a value, the hint is text only.
	for _, key := range []string{"document_no", "support_no", "address_street", "phone", "email"} {
		if m := regexp.MustCompile(`name="` + key + `"[^>]*value="`).FindString(html); m != "" {
			t.Errorf("%s has a value attribute", key)
		}
	}
	if strings.Contains(html, "4821") && strings.Count(html, "4821") != 1 {
		t.Errorf("document tail shown %d times", strings.Count(html, "4821"))
	}
	if len(h.callsOf("data.open"))+len(h.callsOf("data.seal")) != 0 {
		t.Error("the page called the sealing host")
	}
}

func TestCheckinFlowGuestPageLastAdultAndBasic(t *testing.T) {
	h := guestPageHost(t, `{"checkin_preset":"basic","retention_id_days":7}`)
	b := checkinGet(t, h, pathCheckIn, map[string]string{qStep: "guest", qGuest: "2"})
	html := renderSection(t, b.Type, b.Content)
	if n := len(inputNames(html)); n != 7 { // 3 hidden + 4 basic
		t.Errorf("%d inputs", n)
	}
	for _, want := range []string{"Guest 2 of 2", "Next: review", "delete these details 7 days after you leave"} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(html, "preset") {
		t.Error("basic shows a preset label")
	}
}

func TestCheckinFlowGuestPageMessages(t *testing.T) {
	h := guestPageHost(t, `{"checkin_preset":"es"}`)
	for step, want := range map[string]string{
		"guest_missing": "marked required", "guest_retype": "type them all again", "guest_later": "bring the document to the desk",
	} {
		b := checkinGet(t, h, pathCheckIn, map[string]string{qStep: step, qGuest: "1"})
		if m, _ := b.Content["message"].(string); !strings.Contains(m, want) {
			t.Errorf("%s message %q", step, m)
		}
	}
}

func TestCheckinFlowGuestPageOutOfRange(t *testing.T) {
	h := guestPageHost(t, `{"checkin_preset":"es"}`)
	for _, g := range []string{"0", "3", "-1", "x", ""} {
		if b := checkinGet(t, h, pathCheckIn, map[string]string{qStep: "guest", qGuest: g}); b.Type != "stay_checkin_arrival" {
			t.Errorf("guest %q: block %s", g, b.Type)
		}
	}
}

func TestCheckinFlowGuestPresetOffShowsNoGuestPage(t *testing.T) {
	h := guestPageHost(t, `{"checkin_preset":"off"}`)
	if b := checkinGet(t, h, pathCheckIn, map[string]string{qStep: "guest", qGuest: "1"}); b.Type != "stay_checkin_arrival" {
		t.Errorf("block %s", b.Type)
	}
}

func TestCheckinFlowGermanyShowsRequiredOnlyForForeigners(t *testing.T) {
	h := guestPageHost(t, `{"checkin_preset":"de","de_foreign_only":true}`)
	req := func(html, key string) (marked bool, present bool) {
		f := regexp.MustCompile(`<(?:input|select)\b[^>]*\sname="` + key + `"[^>]*>`).FindString(html)
		return strings.Contains(f, "required"), f != ""
	}
	page := func(guest string) string {
		b := checkinGet(t, h, pathCheckIn, map[string]string{qStep: "guest", qGuest: guest})
		return renderSection(t, b.Type, b.Content)
	}
	// Nationality not saved yet (guest 2): a German guest must be able to submit,
	// so nothing is marked, and the label says who needs the field.
	html := page("2")
	if marked, present := req(html, "address_street"); marked || !present {
		t.Errorf("unknown nationality: marked %v present %v", marked, present)
	}
	if !strings.Contains(html, "required for guests from abroad") {
		t.Error("the page does not say the fields are for guests from abroad")
	}
	// Saved as Swedish: the server requires the fields, so the page marks them.
	noBlob := strings.Replace(savedGuestDoc, `"has_sealed":true`, `"has_sealed":false`, 1)
	h.db = bookingDB(noBlob)
	html = page("1")
	for _, key := range []string{"address_street", "document_type"} {
		if marked, _ := req(html, key); !marked {
			t.Errorf("foreign guest: %s not marked required", key)
		}
	}
	if strings.Contains(html, "required for guests from abroad") {
		t.Error("a known foreign guest still sees the hint")
	}
	// Saved as German: the extra fields are not asked at all.
	h.db = bookingDB(strings.Replace(noBlob, "Sweden", "Germany", 1))
	if _, present := req(page("1"), "address_street"); present {
		t.Error("a German guest is asked for the address")
	}
}

func TestCheckinFlowCardPage(t *testing.T) {
	h := guestPageHost(t, `{"checkin_preset":"es","city_tax_collect":"hotel","currency":"EUR"}`)
	b := checkinGet(t, h, pathCheckIn, map[string]string{qStep: "card"})
	if b.Type != "stay_checkin_card" {
		t.Fatalf("block %s", b.Type)
	}
	html := renderSection(t, b.Type, b.Content)
	for _, want := range []string{"Registration card", "Marta Lindqvist", "Courtyard Double", "Balance due", "City tax at the hotel", `action="/p/stay-booking/checkin/sign"`, `name="signed_name"`, `name="agree"`} {
		if !strings.Contains(html, want) {
			t.Errorf("card lacks %q", want)
		}
	}
	if regexp.MustCompile(`(?i)document|4821|passport`).MatchString(html) {
		t.Error("the card shows document data")
	}
	// Online city tax is not the hotel's to collect: no line for it.
	h.settings = `{"checkin_preset":"es","city_tax_collect":"online"}`
	b = checkinGet(t, h, pathCheckIn, map[string]string{qStep: "card_missing"})
	html = renderSection(t, b.Type, b.Content)
	if strings.Contains(html, "City tax") || !strings.Contains(html, "type your full name") {
		t.Errorf("online tax or message wrong: %s", html)
	}
}

func TestCheckinFlowGuestPageSavedSealedFieldsNotRequired(t *testing.T) {
	h := guestPageHost(t, `{"checkin_preset":"es"}`)
	field := func(html, key string) string {
		return regexp.MustCompile(`<(?:input|select)\b[^>]*\sname="` + key + `"[^>]*>`).FindString(html)
	}
	page := func(guest string) string {
		b := checkinGet(t, h, pathCheckIn, map[string]string{qStep: "guest", qGuest: guest})
		return renderSection(t, b.Type, b.Content)
	}
	saved := page("1") // has a sealed blob: leaving the sealed fields empty keeps them
	for _, key := range []string{"document_no", "document_type", "sex", "address_street", "phone"} {
		if f := field(saved, key); f == "" || strings.Contains(f, "required") {
			t.Errorf("saved guest, %s: %q", key, f)
		}
	}
	if f := field(saved, "surname"); !strings.Contains(f, "required") {
		t.Errorf("a plain field lost required: %q", f)
	}
	fresh := page("2") // nothing saved yet: the sealed fields are still required
	for _, key := range []string{"document_no", "document_type"} {
		if f := field(fresh, key); !strings.Contains(f, "required") {
			t.Errorf("new guest, %s not required: %q", key, f)
		}
	}
}
