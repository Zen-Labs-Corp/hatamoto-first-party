package main

import (
	"strings"
	"testing"
)

func ip(n int) *int       { return &n }
func sp(s string) *string { return &s }

func TestProductValidate(t *testing.T) {
	long := strings.Repeat("a", 121)
	cases := []struct {
		name string
		in   productInput
		cur  string
		want string // "" = ok, else a part of the message
	}{
		{"drop-in", productInput{Name: "Sample Drop-in", Kind: "drop-in", PriceCents: 2200, AppliesTo: "all"}, "EUR", ""},
		{"drop-in with validity", productInput{Name: "D", Kind: "drop-in", Credits: ip(1), ValidityDays: ip(30), PriceCents: 2200, AppliesTo: "all"}, "EUR", ""},
		{"drop-in two credits", productInput{Name: "D", Kind: "drop-in", Credits: ip(2), PriceCents: 2200, AppliesTo: "all"}, "EUR", "one class"},
		{"pack", productInput{Name: "Sample Pack", Kind: "pack", Credits: ip(5), ValidityDays: ip(90), PriceCents: 10000, AppliesTo: "all"}, "EUR", ""},
		{"pack one credit", productInput{Name: "P", Kind: "pack", Credits: ip(1), ValidityDays: ip(90), PriceCents: 100, AppliesTo: "all"}, "EUR", "2 to 1000"},
		{"pack without validity", productInput{Name: "P", Kind: "pack", Credits: ip(5), PriceCents: 100, AppliesTo: "all"}, "EUR", "validity"},
		{"pack with allowance", productInput{Name: "P", Kind: "pack", Credits: ip(5), ValidityDays: ip(9), AllowanceCount: ip(1), AllowancePeriod: sp("week"), PriceCents: 100, AppliesTo: "all"}, "EUR", "only a membership"},
		{"intro", productInput{Name: "Intro", Kind: "intro", Credits: ip(3), ValidityDays: ip(21), PriceCents: 3900, AppliesTo: "all"}, "EUR", ""},
		{"intro without validity", productInput{Name: "Intro", Kind: "intro", Credits: ip(3), PriceCents: 3900, AppliesTo: "all"}, "EUR", "validity"},
		{"unlimited membership", productInput{Name: "M", Kind: "membership", PriceCents: 15900, AppliesTo: "all"}, "EUR", ""},
		{"limited membership", productInput{Name: "M", Kind: "membership", AllowanceCount: ip(8), AllowancePeriod: sp("month"), PriceCents: 11900, AppliesTo: "all"}, "EUR", ""},
		{"membership half a limit", productInput{Name: "M", Kind: "membership", AllowanceCount: ip(8), PriceCents: 11900, AppliesTo: "all"}, "EUR", "limit"},
		{"membership bad period", productInput{Name: "M", Kind: "membership", AllowanceCount: ip(8), AllowancePeriod: sp("year"), PriceCents: 11900, AppliesTo: "all"}, "EUR", "limit"},
		{"membership with credits", productInput{Name: "M", Kind: "membership", Credits: ip(8), PriceCents: 11900, AppliesTo: "all"}, "EUR", "no classes"},
		{"room refused", productInput{Name: "D", Kind: "drop-in", PriceCents: 100, AppliesTo: "room:3"}, "EUR", "rooms are not supported yet"},
		{"category", productInput{Name: "D", Kind: "drop-in", PriceCents: 100, AppliesTo: "category:Sample Class"}, "EUR", ""},
		{"empty category", productInput{Name: "D", Kind: "drop-in", PriceCents: 100, AppliesTo: "category:"}, "EUR", "category"},
		{"other applies_to", productInput{Name: "D", Kind: "drop-in", PriceCents: 100, AppliesTo: "everything"}, "EUR", "applies to"},
		{"unknown kind", productInput{Name: "D", Kind: "gift", PriceCents: 100, AppliesTo: "all"}, "EUR", "choose"},
		{"empty name", productInput{Name: "  ", Kind: "drop-in", PriceCents: 100, AppliesTo: "all"}, "EUR", "name"},
		{"long name", productInput{Name: long, Kind: "drop-in", PriceCents: 100, AppliesTo: "all"}, "EUR", "name"},
		{"control in name", productInput{Name: "a\nb", Kind: "drop-in", PriceCents: 100, AppliesTo: "all"}, "EUR", "name"},
		{"zero price", productInput{Name: "D", Kind: "drop-in", PriceCents: 0, AppliesTo: "all"}, "EUR", "price"},
		{"huge price", productInput{Name: "D", Kind: "drop-in", PriceCents: 100000000, AppliesTo: "all"}, "EUR", "price"},
		{"KWD thousandths", productInput{Name: "D", Kind: "drop-in", PriceCents: 1235, AppliesTo: "all"}, "KWD", "thousandths"},
		{"plan", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", MemberInfo: "Door code\nWifi",
			Includes:  []planGrant{{Kind: "day", Quantity: ip(6)}, {Kind: "hour", Quantity: ip(4), RolloverCap: ip(2)}},
			Discounts: []planDiscount{{AppliesTo: "room", Percent: 30}, {AppliesTo: "day", Percent: 100}}}, "EUR", ""},
		{"plan unlimited", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", Includes: []planGrant{{Kind: "day"}}}, "EUR", ""},
		{"plan unknown kind", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", Includes: []planGrant{{Kind: "session", Quantity: ip(1)}}}, "EUR", "desk days or room hours"},
		{"plan kind twice", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", Includes: []planGrant{{Kind: "day", Quantity: ip(1)}, {Kind: "day", Quantity: ip(2)}}}, "EUR", "once each"},
		{"plan zero", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", Includes: []planGrant{{Kind: "day", Quantity: ip(0)}}}, "EUR", "1 to 10000"},
		{"plan too many", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", Includes: []planGrant{{Kind: "hour", Quantity: ip(10001)}}}, "EUR", "1 to 10000"},
		{"plan bad cap", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", Includes: []planGrant{{Kind: "hour", Quantity: ip(4), RolloverCap: ip(-1)}}}, "EUR", "carry over"},
		{"plan unlimited with cap", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", Includes: []planGrant{{Kind: "hour", RolloverCap: ip(1)}}}, "EUR", "carry over"},
		{"discount 0", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", Discounts: []planDiscount{{AppliesTo: "room", Percent: 0}}}, "EUR", "1 to 100"},
		{"discount 101", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", Discounts: []planDiscount{{AppliesTo: "day", Percent: 101}}}, "EUR", "1 to 100"},
		{"discount twice", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", Discounts: []planDiscount{{AppliesTo: "day", Percent: 5}, {AppliesTo: "day", Percent: 6}}}, "EUR", "once"},
		{"discount for classes", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", Discounts: []planDiscount{{AppliesTo: "class", Percent: 5}}}, "EUR", "rooms or day passes"},
		{"info too long", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", MemberInfo: strings.Repeat("a", 2001)}, "EUR", "2000"},
		{"info control", productInput{Name: "M", Kind: "membership", PriceCents: 100, AppliesTo: "all", MemberInfo: "a\x00b"}, "EUR", "plain text"},
		{"pack with includes", productInput{Name: "P", Kind: "pack", Credits: ip(5), ValidityDays: ip(9), PriceCents: 100, AppliesTo: "all", Includes: []planGrant{{Kind: "day", Quantity: ip(1)}}}, "EUR", "only a membership"},
		{"drop-in with info", productInput{Name: "D", Kind: "drop-in", PriceCents: 100, AppliesTo: "all", MemberInfo: "x"}, "EUR", "only a membership"},
		{"KWD ok", productInput{Name: "D", Kind: "drop-in", PriceCents: 1230, AppliesTo: "all"}, "KWD", ""},
	}
	for _, c := range cases {
		in := c.in
		got := in.validate(c.cur)
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: message %q, want %q", c.name, got, c.want)
		}
	}
	in := productInput{Name: "D", Kind: "drop-in", PriceCents: 100, AppliesTo: "all"}
	if in.validate("EUR") != "" || in.Credits == nil || *in.Credits != 1 {
		t.Errorf("a drop-in without credits must get 1: %+v", in.Credits)
	}
}

// A plan never changes the Stripe Price key.
func TestPriceKeyIgnoresPlan(t *testing.T) {
	a := product{PriceCents: 19000, Currency: "EUR", Kind: "membership"}
	b := a
	b.Includes = []planGrant{{Kind: "day", Quantity: ip(6)}}
	b.Discounts = []planDiscount{{AppliesTo: "room", Percent: 30}}
	b.MemberInfo = "x"
	if priceKey(a) != priceKey(b) {
		t.Error("priceKey reads the plan")
	}
	if strings.Contains(priceKeySQL, "member_info") || strings.Contains(priceKeySQL, "cb_plan_grants") {
		t.Error("priceKeySQL reads the plan")
	}
}

func TestPriceKey(t *testing.T) {
	for _, c := range []struct {
		p    product
		want string
	}{
		{product{PriceCents: 1900, Currency: "EUR", Kind: "drop-in"}, "1900:EUR:once"},
		{product{PriceCents: 11900, Currency: "EUR", Kind: "membership"}, "11900:EUR:month"},
		{product{PriceCents: 3900, Currency: "USD", Kind: "intro"}, "3900:USD:once"},
	} {
		if got := priceKey(c.p); got != c.want {
			t.Errorf("priceKey = %q, want %q", got, c.want)
		}
	}
	// the SQL expression spells the same three parts in the same order
	for _, part := range []string{"pr.price_cents || ':' || pr.currency || ':' ||", "WHEN 'membership' THEN 'month' ELSE 'once'"} {
		if !strings.Contains(priceKeySQL, part) {
			t.Errorf("priceKeySQL lacks %q", part)
		}
	}
}

func TestSellable(t *testing.T) {
	good := product{Kind: "pack", PriceCents: 1000, Currency: "EUR", AppliesTo: "all", Active: true,
		StripePriceID: sp("price_1"), StripePriceKey: "1000:EUR:once"}
	if !good.sellable() {
		t.Fatal("a synced active product must be sellable")
	}
	for name, mod := range map[string]func(p *product){
		"stale key":   func(p *product) { p.PriceCents = 1100 },
		"no price id": func(p *product) { p.StripePriceID = nil },
		"empty id":    func(p *product) { p.StripePriceID = sp("") },
		"inactive":    func(p *product) { p.Active = false },
		"room":        func(p *product) { p.AppliesTo = "room:2" },
		"currency":    func(p *product) { p.Currency = "USD" },
	} {
		p := good
		mod(&p)
		if p.sellable() {
			t.Errorf("%s: must not be sellable", name)
		}
	}
}

func TestPlanTerms(t *testing.T) {
	for _, c := range []struct {
		p    product
		want string
	}{
		{product{Kind: "drop-in", Credits: ip(1)}, "one class"},
		{product{Kind: "drop-in", Credits: ip(1), ValidityDays: ip(14)}, "one class, valid 14 days"},
		{product{Kind: "pack", Credits: ip(5), ValidityDays: ip(90)}, "5 classes, valid 3 months"},
		{product{Kind: "pack", Credits: ip(10), ValidityDays: ip(180)}, "10 classes, valid 6 months"},
		{product{Kind: "pack", Credits: ip(10), ValidityDays: ip(45)}, "10 classes, valid 45 days"},
		{product{Kind: "pack", Credits: ip(2), ValidityDays: ip(30)}, "2 classes, valid 1 month"},
		{product{Kind: "intro", Credits: ip(3), ValidityDays: ip(21)}, "3 classes in 21 days, first visit only"},
		{product{Kind: "membership", AllowanceCount: ip(8), AllowancePeriod: sp("month")}, "8 a month"},
		{product{Kind: "membership", AllowanceCount: ip(2), AllowancePeriod: sp("week")}, "2 a week"},
		{product{Kind: "membership"}, "unlimited classes"},
		{product{Kind: "pack", Credits: ip(5), ValidityDays: ip(90), AppliesTo: "category:Sample Class"}, "5 classes, valid 3 months (Sample Class classes only)"},
	} {
		if got := planTerms(c.p); got != c.want {
			t.Errorf("planTerms = %q, want %q", got, c.want)
		}
	}
}

func TestRenewalTerms(t *testing.T) {
	m := product{Kind: "membership", PriceCents: 11900, Currency: "EUR"}
	got := renewalTerms(m, settings{Currency: "EUR"})
	for _, w := range []string{"EUR 119", "every month", "cancel", "My account"} {
		if !strings.Contains(strings.ToLower(got), strings.ToLower(w)) {
			t.Errorf("renewalTerms %q lacks %q", got, w)
		}
	}
	if renewalTerms(product{Kind: "pack"}, settings{}) != "" {
		t.Error("only a membership renews")
	}
}

func TestIntroUsedSQLGuardWords(t *testing.T) {
	assertGuardWords(t, introUsedSQL)
	assertGuardWords(t, productsSQL)
	if !strings.Contains(introUsedSQL, "$2::bigint") || strings.Contains(introUsedSQL, "$1") {
		t.Error("introUsedSQL must take the customer as $2 only")
	}
}

func TestIntroUsedCall(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "true", nil }
	used, err := introUsed(7)
	if err != nil || !used {
		t.Fatalf("used %v err %v", used, err)
	}
	if len(h.calls) != 1 || len(h.calls[0].args) != 2 || h.calls[0].args[1] != int64(7) {
		t.Errorf("calls %+v", h.calls)
	}
}

func TestValidityWords(t *testing.T) {
	for days, want := range map[int]string{
		1: "1 day", 7: "7 days", 14: "14 days", 21: "21 days", 29: "29 days", 30: "1 month", 31: "1 month", 45: "45 days",
		59: "59 days", 60: "2 months", 61: "2 months", 62: "2 months", 89: "89 days", 90: "3 months", 91: "3 months", 92: "3 months",
		120: "4 months", 180: "6 months", 182: "6 months", 184: "6 months", 185: "185 days", 270: "9 months", 335: "11 months", 364: "364 days",
		365: "1 year", 366: "1 year", 367: "367 days", 400: "400 days", 730: "2 years", 731: "2 years", 3650: "3650 days",
	} {
		if got := validityWords(days); got != want {
			t.Errorf("validityWords(%d) = %q, want %q", days, got, want)
		}
	}
	if got := planTerms(product{Kind: "pack", Credits: ip(10), ValidityDays: ip(365)}); got != "10 classes, valid 1 year" {
		t.Errorf("planTerms = %q", got)
	}
	if v := viewOf(product{Kind: "pack", ValidityDays: ip(184)}, false); v.Validity != "6 months" {
		t.Errorf("admin validity = %q", v.Validity)
	}
	if v := viewOf(product{Kind: "membership"}, false); v.Validity != "" {
		t.Errorf("admin validity = %q", v.Validity)
	}
}

func TestMembershipTermsAreStatedOnce(t *testing.T) {
	m := product{Kind: "membership", AllowanceCount: ip(8), AllowancePeriod: sp("month"), PriceCents: 11900, Currency: "EUR"}
	if terms := planTerms(m); strings.Contains(strings.ToLower(terms), "renew") || strings.Contains(strings.ToLower(terms), "cancel") {
		t.Errorf("planTerms %q repeats the renewal sentence", terms)
	}
	if n := strings.Count(renewalTerms(m, settings{Currency: "EUR"}), "Renews every month"); n != 1 {
		t.Errorf("renewal sentence appears %d times", n)
	}
}
