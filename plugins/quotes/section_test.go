package main

import (
	"html/template"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// renderSection renders section-<name> with the given content.
func renderSection(t *testing.T, name string, content map[string]any) string {
	t.Helper()
	file := "sections/" + name + ".html"
	tpl, err := template.New(filepath.Base(file)).ParseFiles(file)
	if err != nil {
		t.Fatalf("%s does not parse: %v", file, err)
	}
	var sb strings.Builder
	if err := tpl.ExecuteTemplate(&sb, "section-"+name, map[string]any{"Content": content}); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

// The host refuses a whole plugin template pack that breaks its markup rules,
// so every section is checked against the same banned list here.
func TestSectionsAvoidBannedMarkup(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sections found: %v", err)
	}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		for _, bad := range []string{"<textarea", "<script", "<meta", "<iframe", "<svg", "<link", "<object", "<embed", "<base", "<noscript",
			"<dialog", "<template", "<title", "<math", "formaction", "http-equiv", "srcdoc", "xlink:href", "javascript:", "data:", "vbscript:"} {
			if strings.Contains(strings.ToLower(src), bad) {
				t.Errorf("%s contains %q", file, bad)
			}
		}
		if regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(src) {
			t.Errorf("%s has an on* attribute", file)
		}
		define := "section-" + strings.TrimSuffix(filepath.Base(file), ".html")
		if !strings.Contains(src, `{{define "`+define+`"}}`) {
			t.Errorf("%s does not define %s", file, define)
		}
		// Printing actions sit in text or whole quoted attribute values only.
		if regexp.MustCompile(`<[a-z][^>"']*\{\{`).MatchString(src) {
			t.Errorf("%s: an action sits inside a tag outside quotes", file)
		}
		// Only the contract's CSS hooks are used.
		for _, m := range regexp.MustCompile(`class="([^"]*)"`).FindAllStringSubmatch(src, -1) {
			for _, c := range strings.Fields(m[1]) {
				if !strings.HasPrefix(c, "hm-quotes-") {
					t.Errorf("%s: class %q is not a contract class", file, c)
				}
			}
		}
	}
}

// sectionContent is the Content of the brief fixture in a state.
func sectionContent(t *testing.T, state string, mutate func(*clientQuote, *settings)) map[string]any {
	t.Helper()
	cq := &clientQuote{ID: 7, Ref: "Q-1042", RequestStatus: "quoted", CustomerName: "Priya Shah", CustomerEmail: "priya@example.com",
		Latest: briefVersion()}
	cq.Latest.ValidUntil, cq.Latest.Notice = "2027-01-14", "Your right to cancel <b>within</b> 14 days.\nThe form is below."
	s := settings{EarlyStartRequest: true, EarlyStartText: defaultEarlyStartText}
	if mutate != nil {
		mutate(cq, &s)
	}
	return quoteContent(cq, s, strings.Repeat("t", 43), state, cq.Latest, time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC), "Europe/London")
}

func formActions(html string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`<form[^>]*action="([^"]*)"`).FindAllStringSubmatch(html, -1) {
		out = append(out, m[1])
	}
	return out
}

func TestSectionRendersEveryState(t *testing.T) {
	pending := func(cq *clientQuote, _ *settings) {
		cq.Acceptance = &acceptanceRow{ID: 3, State: "pending", Ticked: []int{4}}
	}
	cases := map[string]struct {
		content map[string]any
		forms   int
	}{
		"quote":    {sectionContent(t, "", nil), 1},
		"accept":   {sectionContent(t, "accept", nil), 1},
		"ask":      {sectionContent(t, "ask", nil), 1},
		"decline":  {sectionContent(t, "decline", nil), 1},
		"nopay":    {sectionContent(t, "", pending), 1},
		"pay":      {sectionContent(t, "", func(cq *clientQuote, s *settings) { pending(cq, s); cq.Payment = livePayment() }), 0},
		"accepted": {sectionContent(t, "", func(cq *clientQuote, _ *settings) { cq.RequestStatus = "accepted" }), 0},
		"bad_link": {badLinkContent(), 0},
	}
	for name, c := range cases {
		out := renderSection(t, "quotes_quote", c.content)
		acts := formActions(out)
		if len(acts) != c.forms {
			t.Errorf("%s: %d forms, want %d", name, len(acts), c.forms)
		}
		for _, a := range acts {
			if !strings.HasPrefix(a, "/p/quotes/q/") {
				t.Errorf("%s: form action %q", name, a)
			}
		}
		if strings.Contains(out, "<script") {
			t.Errorf("%s: script in the output", name)
		}
		if c.content["state"] != name {
			t.Errorf("%s: state = %v", name, c.content["state"])
		}
	}
}

func livePayment() *paymentRow {
	return &paymentRow{Status: "pending", CheckoutURL: "https://checkout.stripe.com/c/pay/cs_test_1", AmountMinor: 171360,
		Currency: "GBP", ExpiresAt: "2027-01-10T12:50:00Z"}
}

func TestSectionQuoteFormPostsVersionAndTicks(t *testing.T) {
	out := renderSection(t, "quotes_quote", sectionContent(t, "", nil))
	for _, want := range []string{`name="t"`, `name="v" value="2"`, `name="tick" value="4" checked`, `name="tick" value="5">`,
		`name="op" value="update"`, `name="op" value="review"`, "VAT 20%", "£8,568", "&#43;£340", "Valid to 14 Jan", "Deposit to book: 20%, £1,713.60. Price held until 14 January."} {
		if !strings.Contains(out, want) {
			t.Errorf("quote output lacks %q", want)
		}
	}
}

func TestSectionAcceptPanel(t *testing.T) {
	out := renderSection(t, "quotes_quote", sectionContent(t, "accept", nil))
	for _, want := range []string{`name="op" value="accept"`, `name="v" value="2"`, `name="name" maxlength="200" required`, `name="terms" required`,
		`name="early_start"`, defaultEarlyStartText, "Accept and pay £1,713.60 deposit", "We never see your card",
		`<div class="hm-quotes-notice">Your right to cancel &lt;b&gt;within&lt;/b&gt; 14 days.` + "\nThe form is below.</div>"} {
		if !strings.Contains(out, want) {
			t.Errorf("accept output lacks %q", want)
		}
	}
	// Without the early-start request nothing about it shows.
	out = renderSection(t, "quotes_quote", sectionContent(t, "accept", func(_ *clientQuote, s *settings) { s.EarlyStartRequest = false }))
	if strings.Contains(out, "early_start") || strings.Contains(out, defaultEarlyStartText) {
		t.Error("early start shown while the setting is off")
	}
	// With no notice, no notice box.
	out = renderSection(t, "quotes_quote", sectionContent(t, "accept", func(cq *clientQuote, _ *settings) { cq.Latest.Notice = "" }))
	if strings.Contains(out, `class="hm-quotes-notice"`) {
		t.Error("an empty notice was shown")
	}
}

func TestSectionPayAndAccepted(t *testing.T) {
	out := renderSection(t, "quotes_quote", sectionContent(t, "", func(cq *clientQuote, _ *settings) {
		cq.Acceptance, cq.Payment = &acceptanceRow{State: "pending", Ticked: []int{4}}, livePayment()
	}))
	if !strings.Contains(out, `<a class="hm-quotes-button hm-quotes-primary" href="https://checkout.stripe.com/c/pay/cs_test_1" rel="noopener">Pay £1,713.60 on Stripe</a>`) {
		t.Errorf("no pay link in %s", out)
	}
	out = renderSection(t, "quotes_quote", sectionContent(t, "", func(cq *clientQuote, _ *settings) {
		cq.RequestStatus = "accepted"
		cq.Acceptance = &acceptanceRow{State: "accepted", Ticked: []int{4}, TypedName: "Sam <Lee>", AcceptedAt: "2027-01-09T10:30:00Z", PaidAt: "2027-01-09T10:35:00Z"}
	}))
	for _, want := range []string{"Quote accepted", "You&#39;re booked in, Priya.", "Signed Sam &lt;Lee&gt;", "Accepted 9 Jan, 10:30", "Deposit of £1,713.60 received. Receipt sent to priya@example.com.",
		"Balance £6,854.40 on completion", "Quote Q-1042, version 2", ">Print or save this quote</a>", `href="/p/quotes/q/print?t=`} {
		if !strings.Contains(out, want) {
			t.Errorf("accepted output lacks %q", want)
		}
	}
}

func TestSectionLinksCarryTheToken(t *testing.T) {
	c := sectionContent(t, "", nil)
	for _, k := range []string{"href_ask", "href_decline", "href_accept", "href_current"} {
		u, err := url.Parse(c[k].(string))
		if err != nil || u.Path != "/quote" || u.Query().Get("t") != strings.Repeat("t", 43) {
			t.Errorf("%s = %v", k, c[k])
		}
	}
}

func TestSectionDeclinedAndExpiredHideTheQuote(t *testing.T) {
	for name, mutate := range map[string]func(*clientQuote, *settings){
		"declined": func(cq *clientQuote, _ *settings) { cq.RequestStatus, cq.LostReason = "lost", "Declined: too dear" },
		"expired":  func(cq *clientQuote, _ *settings) { cq.RequestStatus, cq.LostReason = "lost", "expired" },
		"closed":   func(cq *clientQuote, _ *settings) { cq.RequestStatus, cq.LostReason = "lost", "other" },
	} {
		c := sectionContent(t, "", mutate)
		if c["state"] != name {
			t.Fatalf("%s: state = %v", name, c["state"])
		}
		out := renderSection(t, "quotes_quote", c)
		for _, bad := range []string{"<table", "Deposit", "Price held", "Total", "Q-1042", "<form"} {
			if strings.Contains(out, bad) {
				t.Errorf("%s page shows %q", name, bad)
			}
		}
		if !strings.Contains(out, "<h2>") || !strings.Contains(out, "contact us") {
			t.Errorf("%s page lacks the banner or the contact line: %s", name, out)
		}
	}
}
