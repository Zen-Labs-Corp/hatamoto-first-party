package main

import (
	"hatamoto.dev/sdk"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// renderDonateForm renders section-donate_form with the trust partial.
func renderDonateForm(t *testing.T, content map[string]any) string {
	t.Helper()
	tpl, err := template.ParseFiles("sections/donate_form.html", "partials/trust.html")
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := tpl.ExecuteTemplate(&sb, "section-donate_form", map[string]any{"Content": content}); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

// The host refuses a template pack that breaks its markup rules.
func TestSectionsAvoidBannedMarkup(t *testing.T) {
	files, _ := filepath.Glob("sections/*.html")
	more, _ := filepath.Glob("partials/*.html")
	files = append(files, more...)
	if len(files) < 2 {
		t.Fatalf("templates not found: %v", files)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := strings.ToLower(string(raw))
		for _, bad := range []string{"<textarea", "<script", "<style", "<meta", "<iframe", "<svg", "<link", "<object", "<embed", "<base", "<noscript",
			"<dialog", "<template", "<title", "<math", "formaction", "http-equiv", "srcdoc", "xlink:href", "javascript:", "data:", "vbscript:"} {
			if strings.Contains(src, bad) {
				t.Errorf("%s contains %q", file, bad)
			}
		}
		if regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(src) {
			t.Errorf("%s has an on* attribute", file)
		}
		if regexp.MustCompile(`<[a-z][^>"']*\{\{`).MatchString(src) {
			t.Errorf("%s: an action sits inside a tag outside quotes", file)
		}
	}
}

func sectionContent(view string, extra map[string]any) map[string]any {
	c := map[string]any{"view": view, "heading": "Make a gift", "trust": map[string]any{"registered_number": "1234567"}}
	for k, v := range extra {
		c[k] = v
	}
	return c
}

func TestDonateFormViews(t *testing.T) {
	cases := []struct {
		view  string
		extra map[string]any
		want  []string
	}{
		{"closed", nil, []string{"<h2>Make a gift</h2>", "Online giving opens soon.", "Registered number 1234567"}},
		{"continue", map[string]any{"amount_text": "£25", "pay_href": "https://checkout.stripe.com/c/pay/cs_1"},
			[]string{"You give £25 on Stripe's secure page.", `href="https://checkout.stripe.com/c/pay/cs_1" rel="noopener"`, "Continue to secure payment"}},
		{"thanks", map[string]any{"first_name": "Amira", "amount_text": "£25", "designation_label": "Where most needed", "email": "a@example.org"},
			[]string{"Thank you, Amira.", "Your £25 gift is on its way to Where most needed.", "Your receipt is on its way to a@example.org."}},
		{"thanks", map[string]any{"amount_text": "£25"}, []string{"<p>Thank you.</p>"}},
		{"processing", nil, []string{"Your payment is being processed; your receipt follows when it clears."}},
		{"notice", map[string]any{"title": "Payment not finished", "text": "Please start again."},
			[]string{"<h2>Payment not finished</h2>", "Please start again.", `href="/donate"`}},
	}
	for _, c := range cases {
		out := renderDonateForm(t, sectionContent(c.view, c.extra))
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Errorf("%s: missing %q in %s", c.view, w, out)
			}
		}
		if strings.Contains(out, "<form") {
			t.Errorf("%s: unexpected form", c.view)
		}
		if !strings.Contains(out, "Payments by Stripe; we never see your card.") {
			t.Errorf("%s: no trust line", c.view)
		}
	}
}

func TestDonateFormManageFormView(t *testing.T) {
	out := renderDonateForm(t, sectionContent("manage_form", map[string]any{"title": "Manage your gifts", "action": "/p/donations/manage/link"}))
	for _, w := range []string{"<h2>Manage your gifts</h2>", `action="/p/donations/manage/link"`, `for="manage_email"`, `for="manage_website"`, "Send me a link"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
}

func TestDonateFormView(t *testing.T) {
	out := renderDonateForm(t, sectionContent("form", map[string]any{
		"freqs":           []map[string]any{{"value": "monthly", "label": "Monthly", "href": "/donate?freq=monthly", "current": true}, {"value": "yearly", "label": "Yearly", "href": "/donate?freq=yearly", "current": false}},
		"freq":            "monthly",
		"presets":         []map[string]any{{"value": "10", "text": "£10", "label": "", "checked": false, "per": " a month", "sum": "£120 a year"}, {"value": "25", "text": "£25", "label": "feeds a family", "checked": true}},
		"currency_symbol": "£",
		"designation":     map[string]any{"value": "most_needed", "label": "Where most needed"},
		"change_href":     "/donate",
	}))
	for _, w := range []string{`<form method="post" action="/p/donations/checkout">`, "Amount", `type="radio"`, `<strong aria-current="true">Monthly</strong>`, `<a href="/donate?freq=yearly">Yearly</a>`, `<input type="hidden" name="freq" value="monthly">`, "£10 a month (£120 a year)", `value="other"`,
		`for="other_amount">Other amount £`, "Your gift goes to: Where most needed", `name="for" value="most_needed"`, `>change</a>`,
		`type="email" required autocomplete="email"`, "Email, for your receipt", "In memory of (optional)",
		"Send me news about our work (you can stop any time)", `<div hidden>`, `tabindex="-1"`, "£25 feeds a family",
		"Continue to secure payment", "checkout.stripe.com · card, Apple Pay, Google Pay"} {
		if !strings.Contains(out, w) {
			t.Errorf("form: missing %q", w)
		}
	}
	if strings.Contains(out, `type="radio" name="freq"`) {
		t.Error("frequency is still a radio group")
	}
	// the checkbox is not ticked
	if cb := regexp.MustCompile(`<input[^>]*type="checkbox"[^>]*>`).FindString(out); cb == "" || strings.Contains(cb, "checked") {
		t.Errorf("checkbox missing or ticked: %q", cb)
	}
	// every radio sits inside a label
	radios := strings.Count(out, `type="radio"`)
	wrapped := len(regexp.MustCompile(`<label><input type="radio"`).FindAllString(out, -1))
	if radios == 0 || radios != wrapped {
		t.Errorf("radios %d, wrapped in a label %d", radios, wrapped)
	}
	// every id has a label for
	for _, m := range regexp.MustCompile(`<input[^>]*\sid="([^"]+)"`).FindAllStringSubmatch(out, -1) {
		if !strings.Contains(out, `for="`+m[1]+`"`) {
			t.Errorf("input id %q has no label for", m[1])
		}
	}
}

func TestTrustPartial(t *testing.T) {
	tpl, err := template.ParseFiles("partials/trust.html")
	if err != nil {
		t.Fatal(err)
	}
	run := func(data any) string {
		var sb strings.Builder
		if err := tpl.ExecuteTemplate(&sb, "plugin/donations/trust", data); err != nil {
			t.Fatal(err)
		}
		return sb.String()
	}
	if got, want := run(nil), `<p class="donations-trust">Payments by Stripe; we never see your card.</p>`; got != want {
		t.Errorf("nil: got %q", got)
	}
	if got := run(map[string]any{"registered_number": "1234567"}); !strings.Contains(got, "Registered number 1234567") {
		t.Errorf("number: got %q", got)
	}
}

func TestDonateFormFallbackNote(t *testing.T) {
	form := func(note string) string {
		return renderDonateForm(t, sectionContent("form", map[string]any{
			"freq": "monthly", "designation": map[string]any{"value": "", "label": "Where most needed", "note": note}, "change_href": "/donate",
		}))
	}
	if out := form(msgForFallback); !strings.Contains(out, `<p class="donations-note">`+msgForFallback+`</p>`) {
		t.Errorf("note missing: %s", out)
	}
	if out := form(""); strings.Contains(out, "donations-note") {
		t.Errorf("empty note rendered: %s", out)
	}
}

func TestDonateFormInlineView(t *testing.T) {
	out := renderDonateForm(t, map[string]any{"heading": "Help now", "intro": "Every gift counts.", "designation": "/campaigns/a", "default_freq": "yearly"})
	for _, w := range []string{"<h2>Help now</h2>", "Every gift counts.", `<form method="get" action="/donate">`, `name="for" value="/campaigns/a"`,
		`name="freq" value="yearly" checked`, `name="freq" value="monthly">`, `name="freq" value="one_off">`, `name="amount"`, "Payments by Stripe; we never see your card."} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
	if strings.Contains(out, "/p/donations/checkout") || strings.Contains(out, "Registered number") {
		t.Errorf("inline form must not post to checkout or show a trust number: %s", out)
	}
}

func TestDonateFormInlineViewDefaults(t *testing.T) {
	out := renderDonateForm(t, map[string]any{})
	for _, w := range []string{"<h2>Make a gift</h2>", `name="freq" value="monthly" checked`, `name="for" value=""`} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
	if strings.Count(out, "checked") != 1 {
		t.Errorf("want one checked radio: %s", out)
	}
	for _, m := range regexp.MustCompile(`<input[^>]*\sid="([^"]+)"`).FindAllStringSubmatch(out, -1) {
		if !strings.Contains(out, `for="`+m[1]+`"`) {
			t.Errorf("input id %q has no label for", m[1])
		}
	}
}

func TestDonateFormThanksTotalLine(t *testing.T) {
	base := map[string]any{"amount_text": "£25", "designation_label": "Roof", "email": "a@example.org"}
	if out := renderDonateForm(t, sectionContent("thanks", base)); strings.Contains(out, "raised so far") {
		t.Errorf("line shown without a total: %s", out)
	}
	base["designation_total"] = "£6,410"
	if out := renderDonateForm(t, sectionContent("thanks", base)); !strings.Contains(out, "<p>£6,410 raised so far for Roof.</p>") {
		t.Errorf("line missing: %s", out)
	}
}

func giftAidForm(t *testing.T, edit func(*settings)) string {
	t.Helper()
	s := defaultSettings()
	edit(&s)
	return renderDonateForm(t, formContent(sdk.PageContext{Path: "/donate", Query: map[string]string{"freq": "monthly"}}, s))
}

func TestDonateFormGiftAidOff(t *testing.T) {
	for name, edit := range map[string]func(*settings){
		"default":    func(*settings) {},
		"EUR":        func(s *settings) { s.GiftAidEnabled, s.Currency = true, "EUR" },
		"switch off": func(s *settings) { s.GiftAidEnabled = false },
	} {
		out := giftAidForm(t, edit)
		for _, no := range []string{"Gift Aid", `name="gift_aid"`, `name="house"`, `name="postcode"`} {
			if strings.Contains(out, no) {
				t.Errorf("%s: form holds %q", name, no)
			}
		}
	}
}

func TestDonateFormGiftAidOn(t *testing.T) {
	out := giftAidForm(t, func(s *settings) { s.GiftAidEnabled = true })
	for _, w := range []string{"Gift Aid (UK)", `name="gift_aid"`, "Add Gift Aid", "We claim 25p from HMRC for every £1 you give",
		`name="house"`, `name="postcode"`, "I want to Gift Aid this gift and any gifts I make in the future", "£120 a year, plus £30 Gift Aid"} {
		if !strings.Contains(out, w) {
			t.Errorf("form lacks %q", w)
		}
	}
	for _, m := range regexp.MustCompile(`<input[^>]*\sid="([^"]+)"`).FindAllStringSubmatch(out, -1) {
		if !strings.Contains(out, `for="`+m[1]+`"`) {
			t.Errorf("input id %q has no label for", m[1])
		}
	}
	out = giftAidForm(t, func(s *settings) { s.GiftAidEnabled, s.GiftAidText = true, "<script>x</script>" })
	if strings.Contains(out, "<script>") || !strings.Contains(out, "&lt;script&gt;") {
		t.Error("owner wording is not escaped")
	}
}
