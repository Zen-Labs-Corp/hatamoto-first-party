package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// coreAcceptsGate mirrors the rules the core applies to an access.gate answer
// (it drops the whole answer on any broken one), so a test fails where the core
// would show the plain gate.
func coreAcceptsGate(g sdk.AccessGateValue) error {
	text := func(what, s string, max int) error {
		if s == "" || len(s) > max || !utf8.ValidString(s) || strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s %q: empty, too long or invalid", what, s)
		}
		for _, r := range s {
			if unicode.IsControl(r) || gateDangerous(r) {
				return fmt.Errorf("%s %q holds the refused rune %U", what, s, r)
			}
		}
		return nil
	}
	if n := len(g.Plans); n < 1 || n > sdk.MaxGatePlans {
		return fmt.Errorf("%d plans", n)
	}
	seen := map[string]bool{}
	recommended := 0
	for _, p := range g.Plans {
		if !tierSlugRe.MatchString(p.ID) || seen[p.ID] {
			return fmt.Errorf("plan id %q invalid or repeated", p.ID)
		}
		seen[p.ID] = true
		if err := text("name", p.Name, sdk.MaxGatePlanNameBytes); err != nil {
			return err
		}
		if p.Summary != "" {
			if err := text("summary", p.Summary, sdk.MaxGateSummaryBytes); err != nil {
				return err
			}
		}
		if len(p.Features) > sdk.MaxGatePlanFeatures {
			return fmt.Errorf("%d features", len(p.Features))
		}
		for _, f := range p.Features {
			if err := text("feature", f, sdk.MaxGateFeatureBytes); err != nil {
				return err
			}
		}
		if p.TrialDays < 0 || p.TrialDays > sdk.MaxGateTrialDays {
			return fmt.Errorf("trial %d", p.TrialDays)
		}
		if p.Free {
			if p.Monthly != nil || p.Yearly != nil || p.Currency != "" || p.TrialDays != 0 {
				return fmt.Errorf("free plan %q carries price data", p.ID)
			}
		} else {
			if p.Monthly == nil && p.Yearly == nil {
				return fmt.Errorf("paid plan %q has no price", p.ID)
			}
			for _, a := range []*int64{p.Monthly, p.Yearly} {
				if a != nil && (*a < 0 || *a > sdk.MaxGatePrice) {
					return fmt.Errorf("price %d", *a)
				}
			}
			if !regexp.MustCompile(`^[A-Za-z]{3}$`).MatchString(p.Currency) {
				return fmt.Errorf("currency %q", p.Currency)
			}
		}
		if p.Recommended {
			recommended++
		}
	}
	if recommended > 1 {
		return fmt.Errorf("%d recommended plans", recommended)
	}
	for _, a := range []string{g.CheckoutAction, g.SignupAction} {
		if a != "" && (!strings.HasPrefix(a, "/p/members/") || len(a) > sdk.MaxGateActionBytes) {
			return fmt.Errorf("action %q", a)
		}
	}
	if g.ViewerPlan != "" && !seen[g.ViewerPlan] {
		return fmt.Errorf("viewer plan %q is not listed", g.ViewerPlan)
	}
	return nil
}

func gateTier(slug, name string, monthly, annual *int64) tier {
	return tier{Slug: slug, Name: name, Currency: "USD", Monthly: monthly, Annual: annual}
}

// askGate drives the hook end to end and returns the answer.
func askGate(t *testing.T, h *fakeHost, in sdk.AccessGateValue) sdk.AccessGateValue {
	t.Helper()
	raw, _ := json.Marshal(in)
	h.calls = nil // what the test's own setup did is not the hook's
	out, err := guest.Handle(sdk.AccessGate.Export(), raw)
	if err != nil {
		t.Fatalf("filter returned an error: %v", err)
	}
	var got sdk.AccessGateValue
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func gateHost(t *testing.T, tiers ...tier) (*fakeHost, *model) {
	h := newFakeHost(t)
	h.settings = stripeOn
	m := h.useModel()
	useClock(t, t0)
	h.db[sqlListTiers] = func([]any) (string, int64, error) { return mustJSON(tiers), 0, nil }
	return h, m
}

func gateSession(t *testing.T, m *model, status string) string {
	t.Helper()
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: status})
	raw, _, err := createSession(1)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func assertGateReadOnly(t *testing.T, h *fakeHost) {
	t.Helper()
	for _, fn := range []string{sdk.FnDBExec, sdk.FnHTTPFetch, sdk.FnMailSend, sdk.FnKVSet} {
		if n := len(h.callsOf(fn)); n != 0 {
			t.Errorf("access.gate made %d %s calls", n, fn)
		}
	}
	for _, c := range h.calls {
		if strings.HasPrefix(c.fn, "entities.") {
			t.Errorf("access.gate called %s", c.fn)
		}
	}
}

func TestAccessGateViewer(t *testing.T) {
	day := 24 * time.Hour
	pro := gateTier("pro", "Pro", i64(500), i64(5000))
	cases := []struct {
		name       string
		status     string // "" = no cookie
		plan       planState
		signedIn   bool
		viewerPlan string
	}{
		{name: "anonymous"},
		{name: "pending member", status: "pending"},
		{name: "free member", status: "active", signedIn: true, viewerPlan: "free"},
		{name: "paid holder", status: "active", plan: planState{Tier: "pro", Status: "active"}, signedIn: true, viewerPlan: "pro"},
		{name: "comp holder", status: "active", plan: planState{CompTier: "pro"}, signedIn: true, viewerPlan: "pro"},
		{name: "canceled past the period end", status: "active", plan: planState{Tier: "pro", Status: "canceled", PeriodEnd: at(t0.Add(-day))}, signedIn: true, viewerPlan: "free"},
		{name: "canceled inside the period", status: "active", plan: planState{Tier: "pro", Status: "canceled", PeriodEnd: at(t0.Add(day))}, signedIn: true, viewerPlan: "pro"},
		{name: "past due beyond grace", status: "active", plan: planState{Tier: "pro", Status: "past_due", PastDueSince: at(t0.Add(-30 * day))}, signedIn: true, viewerPlan: "free"},
		{name: "archived subscription plus a listed comp", status: "active", plan: planState{Tier: "gone", Status: "active", CompTier: "pro"}, signedIn: true, viewerPlan: "pro"},
		{name: "holder of a tier that is not offered", status: "active", plan: planState{Tier: "gone", Status: "active"}, signedIn: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, m := gateHost(t, pro)
			cookie := ""
			if c.status != "" {
				cookie = gateSession(t, m, c.status)
				m.plans[1] = c.plan
			}
			got := askGate(t, h, sdk.AccessGateValue{
				Cookies:  map[string]string{"s": cookie},
				Required: sdk.AccessRequirement{Level: sdk.AccessPaid},
			})
			if err := coreAcceptsGate(got); err != nil {
				t.Fatal(err)
			}
			if got.SignedIn != c.signedIn || got.ViewerPlan != c.viewerPlan {
				t.Fatalf("signed_in %v viewer %q, want %v %q", got.SignedIn, got.ViewerPlan, c.signedIn, c.viewerPlan)
			}
			if got.CheckoutAction != "/p/members/checkout" || got.SignupAction != "/p/members/signup" {
				t.Fatalf("actions %q %q", got.CheckoutAction, got.SignupAction)
			}
			if len(got.Plans) != 2 || got.Plans[0].ID != "free" || !got.Plans[0].Free || got.Plans[1].ID != "pro" || !got.Plans[1].Recommended {
				t.Fatalf("plans %+v", got.Plans)
			}
			assertGateReadOnly(t, h)
			assertNoSecrets(t, h.logs, cookie)
		})
	}
}

func TestAccessGateTouchesNoEntryData(t *testing.T) {
	h, m := gateHost(t, gateTier("pro", "Pro", i64(500), nil))
	cookie := gateSession(t, m, "active")
	got := askGate(t, h, sdk.AccessGateValue{
		Cookies:  map[string]string{"s": cookie, "ref": "x"},
		Entity:   sdk.EntityRef{ID: "7"},
		Required: sdk.AccessRequirement{Level: sdk.AccessTiers, Tiers: []string{"pro"}},
	})
	if len(got.Cookies) != 0 || got.Entity != (sdk.EntityRef{}) || got.Required.Level != "" || got.Required.Tiers != nil {
		t.Fatalf("the answer echoes the input: %+v", got)
	}
	assertGateReadOnly(t, h)
}

func TestAccessGateRecommended(t *testing.T) {
	tiers := []tier{gateTier("basic", "Basic", i64(100), nil), gateTier("pro", "Pro", i64(500), nil)}
	cases := []struct {
		name string
		req  sdk.AccessRequirement
		want string
	}{
		{"paid: first paid", sdk.AccessRequirement{Level: sdk.AccessPaid}, "basic"},
		{"members: first paid", sdk.AccessRequirement{Level: sdk.AccessMembers}, "basic"},
		{"tiers: the required one", sdk.AccessRequirement{Level: sdk.AccessTiers, Tiers: []string{"pro"}}, "pro"},
		{"tiers: none offered, none recommended", sdk.AccessRequirement{Level: sdk.AccessTiers, Tiers: []string{"gone"}}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, _ := gateHost(t, tiers...)
			got := askGate(t, h, sdk.AccessGateValue{Required: c.req})
			if err := coreAcceptsGate(got); err != nil {
				t.Fatal(err)
			}
			for _, p := range got.Plans {
				if p.Recommended != (p.ID == c.want) {
					t.Fatalf("recommended on %q, want %q", p.ID, c.want)
				}
			}
		})
	}
}

func TestAccessGateHostileTiers(t *testing.T) {
	var many []tier
	for i := range 9 {
		many = append(many, gateTier(fmt.Sprintf("t%d", i), fmt.Sprintf("Tier %d", i), i64(100), nil))
	}
	long := gateTier("long", strings.Repeat("é", 60), i64(100), nil) // 120 bytes
	long.Benefits = strings.Repeat("x", 200) + "\n" + strings.Repeat("ü", 100)
	bidi := gateTier("bidi", "Pr\u202eo\u200b", i64(100), nil)
	bidi.Benefits = "\u2066hidden\u2069\n\u200b\n  \n\x07bell\nok"
	lines := gateTier("lines", "Lines", i64(100), nil)
	lines.Benefits = strings.Repeat("line\n", 20)
	trial := gateTier("trial", "Trial", i64(100), nil)
	trial.TrialDays = 400
	rich := gateTier("rich", "Rich", i64(100_000_001), i64(-1))
	blank := gateTier("blank", " \u200b ", i64(100), nil)
	badCur := gateTier("cur", "Cur", i64(100), nil)
	badCur.Currency = "EURO"
	lower := gateTier("lower", "Lower", i64(100), nil)
	lower.Currency = "eur"
	badSlug := gateTier("Bad_Slug", "Bad", i64(100), nil)
	freeTier := gateTier("free", "Free forever", i64(100), nil)
	capped := gateTier("capped", "Capped", i64(100_000_000), nil)

	cases := []struct {
		name  string
		tiers []tier
		check func(t *testing.T, g sdk.AccessGateValue)
	}{
		{"nine tiers", many, func(t *testing.T, g sdk.AccessGateValue) {
			if len(g.Plans) != 8 || g.Plans[0].ID != "free" || g.Plans[7].ID != "t6" {
				t.Fatalf("plans %+v", g.Plans)
			}
		}},
		{"long text", []tier{long}, func(t *testing.T, g sdk.AccessGateValue) {
			p := g.Plans[1]
			if len(p.Name) != 80 || len(p.Features) != 2 || len(p.Features[0]) != 160 || len(p.Features[1]) != 160 {
				t.Fatalf("name %d bytes, features %q", len(p.Name), p.Features)
			}
		}},
		{"bidi and invisible runes", []tier{bidi}, func(t *testing.T, g sdk.AccessGateValue) {
			p := g.Plans[1]
			if p.Name != "Pro" || len(p.Features) != 3 || p.Features[0] != "hidden" || p.Features[1] != "bell" || p.Features[2] != "ok" {
				t.Fatalf("plan %+v", p)
			}
		}},
		{"20 benefit lines", []tier{lines}, func(t *testing.T, g sdk.AccessGateValue) {
			if len(g.Plans[1].Features) != 12 {
				t.Fatalf("%d features", len(g.Plans[1].Features))
			}
		}},
		{"trial of 400 days", []tier{trial}, func(t *testing.T, g sdk.AccessGateValue) {
			if g.Plans[1].TrialDays != 0 {
				t.Fatalf("trial %d", g.Plans[1].TrialDays)
			}
		}},
		{"amounts out of range", []tier{rich, capped}, func(t *testing.T, g sdk.AccessGateValue) {
			if len(g.Plans) != 2 || g.Plans[1].ID != "capped" || *g.Plans[1].Monthly != 100_000_000 {
				t.Fatalf("plans %+v", g.Plans)
			}
		}},
		{"unusable tiers are skipped", []tier{blank, badCur, badSlug, rich, lower}, func(t *testing.T, g sdk.AccessGateValue) {
			if len(g.Plans) != 2 || g.Plans[1].ID != "lower" || g.Plans[1].Currency != "EUR" {
				t.Fatalf("plans %+v", g.Plans)
			}
		}},
		{"a tier slugged free", []tier{freeTier}, func(t *testing.T, g sdk.AccessGateValue) {
			if len(g.Plans) != 1 || g.Plans[0].ID != "free" || g.Plans[0].Free || g.Plans[0].Monthly == nil {
				t.Fatalf("plans %+v", g.Plans)
			}
			if g.ViewerPlan != "" {
				t.Fatalf("viewer %q", g.ViewerPlan)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, m := gateHost(t, c.tiers...)
			cookie := gateSession(t, m, "active")
			got := askGate(t, h, sdk.AccessGateValue{Cookies: map[string]string{"s": cookie}, Required: sdk.AccessRequirement{Level: sdk.AccessPaid}})
			if err := coreAcceptsGate(got); err != nil {
				t.Fatalf("the core would refuse this answer: %v", err)
			}
			c.check(t, got)
		})
	}
}

func TestAccessGateFailsOpen(t *testing.T) {
	in := sdk.AccessGateValue{Cookies: map[string]string{"s": "abc"}, Entity: sdk.EntityRef{ID: "3"}, Required: sdk.AccessRequirement{Level: sdk.AccessPaid}}
	cases := []struct {
		name  string
		setup func(h *fakeHost, m *model) string
	}{
		{"tiers cannot be read", func(h *fakeHost, m *model) string {
			h.hostErr[sdk.FnDBQuery] = &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
			return ""
		}},
		{"nothing to offer", func(h *fakeHost, m *model) string {
			h.db[sqlListTiers] = func([]any) (string, int64, error) { return "[]", 0, nil }
			return ""
		}},
		{"plan cannot be read", func(h *fakeHost, m *model) string {
			h.db[sqlPlanOf] = func([]any) (string, int64, error) {
				return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
			}
			return gateSession(t, m, "active")
		}},
		{"settings cannot be read", func(h *fakeHost, m *model) string {
			h.hostErr[sdk.FnSettingsGet] = &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
			return gateSession(t, m, "active")
		}},
		{"sign-in is off", func(h *fakeHost, m *model) string {
			h.settings = `{"sign_in_enabled":false,"stripe_secret_key":"` + testStripeKey + `"}`
			return ""
		}},
		{"payments not set up", func(h *fakeHost, m *model) string {
			h.settings = `{}`
			return ""
		}},
		{"panic", func(h *fakeHost, m *model) string {
			h.db[sqlListTiers] = func([]any) (string, int64, error) { panic("boom") }
			return ""
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, m := gateHost(t, gateTier("pro", "Pro", i64(500), nil))
			cookie := c.setup(h, m)
			in := in
			if cookie != "" {
				in.Cookies = map[string]string{"s": cookie}
			}
			got := askGate(t, h, in)
			if len(got.Plans) != 0 || got.SignedIn || got.ViewerPlan != "" || got.CheckoutAction != "" || got.SignupAction != "" {
				t.Fatalf("half-built answer: %+v", got)
			}
			if got.Entity.ID != "3" || got.Required.Level != sdk.AccessPaid {
				t.Fatalf("input not returned unchanged: %+v", got)
			}
			assertGateReadOnly(t, h)
			assertNoSecrets(t, h.logs, cookie, "abc")
		})
	}
}

// TestAccessGateNothingToBuyForAnyEntry pins the members side of the refusal
// the host logs for an answer without plans: with nothing to buy (payments
// off, or tiers that have no price yet) the answer is the input, for an entry
// of any type, so the gate renders plain.
func TestAccessGateNothingToBuyForAnyEntry(t *testing.T) {
	in := sdk.AccessGateValue{
		Entity:   sdk.EntityRef{ID: "ep1", SchemaSlug: "episode"},
		Required: sdk.AccessRequirement{Level: sdk.AccessPaid},
	}
	cases := map[string]func(h *fakeHost){
		"payments off": func(h *fakeHost) { h.settings = `{}` },
		"tiers without prices": func(h *fakeHost) {
			h.db[sqlListTiers] = func([]any) (string, int64, error) {
				return mustJSON([]tier{gateTier("pro", "Pro", nil, nil)}), 0, nil
			}
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			h, _ := gateHost(t, gateTier("pro", "Pro", i64(500), nil))
			setup(h)
			got := askGate(t, h, in)
			if len(got.Plans) != 0 || got.CheckoutAction != "" || got.SignupAction != "" || got.SignedIn {
				t.Fatalf("answer with nothing to buy: %+v", got)
			}
			if got.Entity != in.Entity || got.Required.Level != in.Required.Level {
				t.Fatalf("input not returned unchanged: %+v", got)
			}
		})
	}
}
