package main

import (
	"bytes"
	"html/template"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// renderData renders a section with the given whole data, as the host does.
func renderData(t *testing.T, typ string, data map[string]any) string {
	t.Helper()
	tpl, err := template.ParseFiles(append([]string{"sections/" + typ + ".html"}, partialFiles(t)...)...)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := tpl.ExecuteTemplate(&b, "section-"+typ, data); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func noScript(t *testing.T, out string) {
	t.Helper()
	if strings.Contains(strings.ToLower(out), "<script") || regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(out) || strings.Contains(out, "javascript:") {
		t.Errorf("script markup in %s", out)
	}
}

func TestGateSection(t *testing.T) {
	page := map[string]any{"Path": "/posts/x"}
	for name, c := range map[string]struct {
		content map[string]any
		want    string
		not     string
	}{
		"members":  {map[string]any{"entity_id": 7, "level": "members"}, "Join free", "See plans"},
		"paid":     {map[string]any{"entity_id": 7, "level": "paid"}, "See plans", "Join free"},
		"tiers":    {map[string]any{"entity_id": 7, "level": "tiers", "tiers": []any{"pro"}}, "See plans", "Join free"},
		"no level": {map[string]any{}, "See plans", "Join free"},
	} {
		out := renderData(t, "members_gate", map[string]any{"Content": c.content, "Page": page})
		wantText := "paying subscribers"
		if name == "members" {
			wantText = "for members"
		}
		// Members level: Join free signs up at once; the paid gates keep the plans page.
		primary := `href="/subscribe?from=%2fposts%2fx"`
		if name == "members" {
			primary = `href="/signin?join=1&from=%2fposts%2fx"`
		}
		for _, w := range []string{wantText, c.want, primary, `href="/signin?from=%2fposts%2fx"`} {
			if !strings.Contains(out, w) {
				t.Errorf("%s: missing %q in %s", name, w, out)
			}
		}
		if strings.Contains(out, c.not) || strings.Contains(out, "pro") {
			t.Errorf("%s: unexpected text in %s", name, out)
		}
		noScript(t, out)
	}
	src, err := os.ReadFile("sections/members_gate.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`\.Content\.(\w+)`).FindAllStringSubmatch(string(src), -1) {
		if !slices.Contains([]string{"level", "tiers", "signup_action", "plans", "media_id"}, m[1]) {
			t.Errorf("gate reads .Content.%s", m[1])
		}
	}
	if strings.Contains(string(src), "$c") || strings.Contains(string(src), "{{with") {
		t.Error("gate must address .Content.level and .Page.Path directly")
	}
}

func pricingSample(ready bool) map[string]any {
	return map[string]any{
		"payments_ready": ready, "email_needed": true, "show_free": true, "from": "/posts/a", "then": "Then EUR 90 a year.",
		"tiers": []map[string]any{
			{"slug": "pro", "name": "Pro", "monthly": "EUR 9 a month", "annual": "EUR 90 a year (EUR 7.50 a month)", "trial": "14 days free", "benefits": []string{"Archive", "Chat"}},
			{"slug": "team", "name": "Team", "monthly": "EUR 20 a month", "annual": "EUR 200 a year (EUR 16.66 a month)"},
		},
	}
}

func TestPricingSection(t *testing.T) {
	out := renderSection(t, "members_pricing", pricingSample(true))
	noScript(t, out)
	for _, w := range []string{`<form method="post" action="/p/members/checkout">`, "Continue to checkout", "EUR 90 a year", "14 days free", "<li>Archive</li>", `name="email"`, `href="/signin?join=1&from=%2fposts%2fa"`,
		"<h2>Choose a plan</h2>", "Then EUR 90 a year. Prices in your currency", "Already a subscriber?", `href="/signin?from=%2fposts%2fa"`} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in %s", w, out)
		}
	}
	if e, f := strings.Index(out, `name="email"`), strings.Index(out, `<fieldset class="hm-fs">`); e < 0 || f < 0 || e > f {
		t.Error("the email field is not before the Billing toggle")
	}
	if strings.Contains(out, "Annual") || !strings.Contains(out, ">Yearly</label>") {
		t.Error("the toggle is not Monthly / Yearly")
	}
	for _, group := range []string{"interval", "tier"} {
		n := 0
		for _, in := range regexp.MustCompile(`<input[^>]*>`).FindAllString(out, -1) {
			if strings.Contains(in, `name="`+group+`"`) && strings.Contains(in, " checked") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("radio group %s has %d checked", group, n)
		}
	}
	if !strings.Contains(out, `value="pro" checked`) || strings.Contains(out, `value="team" checked`) {
		t.Errorf("first tier is not the only default: %s", out)
	}
	c := pricingSample(true)
	c["email_needed"] = false
	if out := renderSection(t, "members_pricing", c); strings.Contains(out, `name="email"`) {
		t.Errorf("signed-in payer is asked for an email: %s", out)
	} else if strings.Contains(out, "Already a subscriber?") {
		t.Errorf("signed-in payer is offered sign-in: %s", out)
	}
	c["then"] = nil
	if out := renderSection(t, "members_pricing", c); strings.Contains(out, "Then EUR") {
		t.Errorf("footnote without content: %s", out)
	}
	out = renderSection(t, "members_pricing", pricingSample(false))
	for _, w := range []string{"Payments are not set up yet.", "Monthly", "Yearly", "Free", "Pro", "Team", "EUR 9 a month", "EUR 90 a year", "14 days free", "<li>Archive</li>"} {
		if !strings.Contains(out, w) {
			t.Errorf("not ready: missing %q in %s", w, out)
		}
	}
	for _, w := range []string{"<form", `name="email"`, `name="tier"`, "<button", "Continue to checkout"} {
		if strings.Contains(out, w) {
			t.Errorf("not ready: unexpected %q in %s", w, out)
		}
	}
	noScript(t, out)
}

func checkPricingFieldsets(t *testing.T, out string) {
	t.Helper()
	if n := strings.Count(out, "<fieldset"); n != 2 {
		t.Errorf("%d fieldsets, want 2", n)
	}
	if n := strings.Count(out, "<legend"); n != 2 {
		t.Errorf("%d legends, want 2", n)
	}
	outer := strings.Index(out, `<fieldset class="hm-fs"><legend class="hm-vh">Billing</legend>`)
	inner := strings.Index(out, `<fieldset class="hm-fs hm-tiers"><legend class="hm-vh">Plan</legend>`)
	if outer < 0 || inner < outer {
		t.Fatalf("fieldset structure wrong: %s", out)
	}
	between := out[outer:inner]
	for _, w := range []string{`id="hm-int-m"`, `id="hm-int-y"`} {
		if !strings.Contains(between, w) {
			t.Errorf("%s is not between the Billing legend and the tiers fieldset", w)
		}
	}
	if !strings.Contains(out, "#hm-int-y:checked ~ .hm-tiers") {
		t.Errorf("sibling price swap CSS is gone")
	}
}

func TestPricingFieldsets(t *testing.T) {
	for _, ready := range []bool{true, false} {
		checkPricingFieldsets(t, renderSection(t, "members_pricing", pricingSample(ready)))
	}
}

func TestSubscribeFill(t *testing.T) {
	h, _ := site(t)
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `"}`
	m := h.useTiers()
	cap1 := 1
	for _, tt := range []tier{
		{Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(900), Annual: i64(9000), TrialDays: 14, Benefits: "Archive\n\n Chat "},
		{Slug: "old", Name: "Old", Currency: "EUR", Monthly: i64(100), Archived: true},
		{Slug: "full", Name: "Full", Currency: "EUR", Monthly: i64(300), Founding: true, FoundingCap: &cap1},
	} {
		tt.ID = int64(len(m.rows) + 1)
		m.rows = append(m.rows, &tt)
	}
	h.db[sqlFoundingTaken] = func([]any) (string, int64, error) { return `{"n":1}`, 0, nil }

	// A block of the type is filled, a missing one is appended.
	in := pageAt("/subscribe", map[string]string{"from": "/posts/a"}, nil)
	in.Blocks = append(in.Blocks, sdk.Block{ID: "kit", Type: "members_pricing", Title: "Plans"})
	out, err := pageFilter(in)
	if err != nil {
		t.Fatal(err)
	}
	b := blockOf(t, out, "members_pricing")
	if b.ID != "kit" || b.Title != "Plans" || len(out.Blocks) != 2 {
		t.Fatalf("not filled in place: %+v", out.Blocks)
	}
	tiers := b.Content["tiers"].([]map[string]any)
	if len(tiers) != 1 || tiers[0]["slug"] != "pro" || tiers[0]["annual"] != "EUR 90 a year (EUR 7.50 a month)" || tiers[0]["trial"] != "14 days free" {
		t.Fatalf("tiers: %+v", tiers)
	}
	if got := tiers[0]["benefits"].([]string); len(got) != 2 || got[1] != "Chat" {
		t.Fatalf("benefits: %v", got)
	}
	if b.Content["then"] != "Then EUR 90 a year." {
		t.Fatalf("then: %v", b.Content["then"])
	}
	if b.Content["payments_ready"] != true || b.Content["email_needed"] != true || b.Content["from"] != "/posts/a" {
		t.Fatalf("content: %+v", b.Content)
	}
	out, _ = pageFilter(pageAt("/subscribe", nil, nil))
	if b := blockOf(t, out, "members_pricing"); b.ID != mainBlockID || b.Content["from"] != "/" || len(out.Blocks) != 2 {
		t.Fatalf("not appended: %+v", out.Blocks)
	}

	// No trial on the first tier: no footnote.
	m.rows[0].TrialDays = 0
	out, _ = pageFilter(pageAt("/subscribe", nil, nil))
	if b := blockOf(t, out, "members_pricing"); b.Content["then"] != nil {
		t.Fatalf("then without a trial: %v", b.Content["then"])
	}
	m.rows[0].TrialDays = 14
	m.rows[0].Annual = nil
	out, _ = pageFilter(pageAt("/subscribe", nil, nil))
	if b := blockOf(t, out, "members_pricing"); b.Content["then"] != nil {
		t.Fatalf("then without an annual price: %v", b.Content["then"])
	}

	// Fail open: the tiers cannot be read.
	h.db[sqlListTiers] = func([]any) (string, int64, error) { return "", 0, &sdk.HostError{Code: sdk.ErrUnavailable} }
	in = pageAt("/subscribe", nil, nil)
	if out, err := pageFilter(in); err != nil || len(out.Blocks) != 1 {
		t.Fatalf("not failing open: %+v %v", out.Blocks, err)
	}
}
