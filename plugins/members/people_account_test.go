package main

import (
	"strings"
	"testing"
	"time"
)

// accountPeople is the people block of member 1's /account for ?join=slug.
func accountPeople(t *testing.T, join string) map[string]any {
	t.Helper()
	_, _, cookies, _ := personSetup(t)
	return peopleBlock(t, cookies, join)
}

func peopleBlock(t *testing.T, cookies map[string]string, join string) map[string]any {
	t.Helper()
	q := map[string]string{}
	if join != "" {
		q["join"] = join
	}
	out, _ := pageFilter(pageAt("/account", q, cookies))
	c := blockOf(t, out, "members_account").Content
	p, _ := c["people"].(map[string]any)
	return p
}

func TestAccountPeopleBlockOnlyForHouseholdTiers(t *testing.T) {
	_, _, cookies, _ := personSetup(t)
	for _, join := range []string{"", "solo", "nope", "BAD SLUG"} {
		if p := peopleBlock(t, cookies, join); p != nil {
			t.Errorf("join=%q shows a people block: %v", join, p)
		}
	}
	if p := peopleBlock(t, cookies, "family"); p == nil || p["tier_name"] != "Family" {
		t.Errorf("family block = %v", p)
	}
}

func TestAccountPeopleNobodyYet(t *testing.T) {
	_, _, cookies, _ := personSetup(t)
	c := peopleBlock(t, cookies, "family")
	if c["count"] != 0 || c["can_add"] != true || c["no_payer"] != true || c["pay"] != nil {
		t.Errorf("block = %v", c)
	}
	out, _ := pageFilter(pageAt("/account", map[string]string{"join": "family"}, cookies))
	html := renderSection(t, "members_account", blockOf(t, out, "members_account").Content)
	for _, want := range []string{"Who is on it?", "Nobody yet.", `name="person" value="add"`, `name="household" value="family"`, "I accept the code of conduct"} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(html, "office_note") {
		t.Error("an office-only question is asked on the page")
	}
}

func TestAccountPeopleListsPeopleWithGroupAndGaps(t *testing.T) {
	h, m, cookies, _ := personSetup(t)
	h.settings = `{"conduct_version":2,"age_groups":[{"name":"Kids","min_age":0,"max_age":17}],"directory_fields":[]}`
	kid, _ := addPerson(1, "Sam", ptrStr("2015-06-01"), ptr64(7), false)
	adultID, _ := addPerson(1, "Ada", ptrStr("1985-02-03"), ptr64(7), true)
	_ = setPersonSealed(1, kid, "medical", "S(person:1:medical):x")
	_ = saveConsent(1, adultID, "conduct", true, 1) // an older version
	_ = m
	c := peopleBlock(t, cookies, "family")
	rows := c["people"].([]map[string]any)
	if len(rows) != 2 {
		t.Fatalf("rows = %v", rows)
	}
	sam, ada := rows[0], rows[1]
	if sam["group"] != "Kids" || sam["dob"] != "1 Jun 2015" || sam["parental_missing"] != true || sam["has_medical"] != true {
		t.Errorf("sam = %v", sam)
	}
	if ada["payer"] != true || ada["reaccept"] != true || ada["parental_missing"] != nil {
		t.Errorf("ada = %v", ada)
	}
	if c["no_payer"] != false {
		t.Error("a payer is on the membership")
	}
	out, _ := pageFilter(pageAt("/account", map[string]string{"join": "family"}, cookies))
	html := renderSection(t, "members_account", blockOf(t, out, "members_account").Content)
	for _, want := range []string{"Sam", "(you, payer)", "Kids", "parental consent needed", "needs re-acceptance", "medical note on file"} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(html, "S(person") {
		t.Error("sealed text reached the page")
	}
}

func ptrStr(s string) *string { return &s }

func TestAccountPeopleEligibilityHoldsBackPay(t *testing.T) {
	h, m, cookies, _ := personSetup(t)
	m.plans[1] = planState{}
	priced := tier{ID: 8, Slug: "kids", Name: "Kids", Pricing: pricingPerson, MaxAge: i64Int(17), Currency: "EUR", Monthly: i64(500),
		MonthlyPriceID: "price_m", MonthlyPriceAmount: i64(500), PriceCurrency: "EUR"}
	h.db[sqlTierBySlug] = func([]any) (string, int64, error) { return mustJSON([]tier{priced}), 0, nil }
	_, _ = addPerson(1, "Sam", ptrStr("2015-06-01"), ptr64(8), false)
	c := peopleBlock(t, cookies, "kids")
	pay, _ := c["pay"].(map[string]any)
	if pay == nil || pay["tier"] != "kids" {
		t.Fatalf("a valid household has no Pay: %v", c)
	}
	_, _ = addPerson(1, "Ada", ptrStr("1985-02-03"), ptr64(8), false)
	c = peopleBlock(t, cookies, "kids")
	problems, _ := c["problems"].([]string)
	if c["pay"] != nil || len(problems) != 1 || !strings.HasPrefix(problems[0], "Ada: ") {
		t.Errorf("an over-age person: pay %v problems %v", c["pay"], problems)
	}
}

func TestAccountPeopleCoveredWhenPlanIsCurrent(t *testing.T) {
	_, m, cookies, _ := personSetup(t)
	end := t0.Add(200 * 24 * time.Hour)
	m.plans[1] = planState{Tier: "family", Status: "active", PeriodEnd: &end}
	_, _ = addPerson(1, "Ada", nil, ptr64(7), true)
	c := peopleBlock(t, cookies, "")
	covered, _ := c["covered"].(string)
	if !strings.Contains(covered, "You're members for") || !strings.Contains(covered, "Family") || c["pay"] != nil {
		t.Errorf("block = %v", c)
	}
}

func TestAccountShowsMembersLineWhenCovered(t *testing.T) {
	h, m, cookies, _ := personSetup(t)
	h.settings = `{"age_groups":[{"name":"U11","min_age":0,"max_age":17}],"directory_fields":[]}`
	end := t0.Add(200 * 24 * time.Hour)
	m.plans[1] = planState{Tier: "family", Status: "active", PeriodEnd: &end}
	_, _ = addPerson(1, "Ada", ptrStr("2016-02-03"), ptr64(7), false)
	_, _ = addPerson(1, "Sam", ptrStr("1985-02-03"), ptr64(7), true)
	out, _ := pageFilter(pageAt("/account", nil, cookies))
	html := renderSection(t, "members_account", blockOf(t, out, "members_account").Content)
	for _, want := range []string{"You&#39;re members for ", "Ada · U11", "(covered by Sam&#39;s Family membership)"} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %q: %s", want, html)
		}
	}
}

func TestPricingHouseholdCardsLinkToAccount(t *testing.T) {
	out, c := pricingPage(t, stripeSettingsJSON,
		tier{Slug: "family", Name: "Family", Currency: "EUR", Annual: i64(9000), Pricing: pricingFamily, MaxAdults: i64Int(2)},
		tier{Slug: "solo", Name: "Solo", Currency: "EUR", Annual: i64(3000)})
	cards := c["tiers"].([]map[string]any)
	if cards[0]["household_href"] != "/signin?join=1&from=%2Faccount%3Fjoin%3Dfamily" || cards[0]["adults"] != "Up to 2 adults" || cards[1]["household_href"] != nil {
		t.Errorf("cards = %v", cards)
	}
	if strings.Contains(out, `value="family"`) {
		t.Error("a household tier is a radio of the direct checkout form")
	}
	if !strings.Contains(out, `value="solo" checked`) || !strings.Contains(out, "Up to 2 adults") || !strings.Contains(out, "Choose people and join") {
		t.Errorf("page: %s", out)
	}
}

func TestPricingHouseholdCardSignedInAndAlone(t *testing.T) {
	h, _, _, _ := personSetup(t)
	h.settings = stripeSettingsJSON
	m := h.useTiers()
	m.rows = append(m.rows, &tier{ID: 1, Slug: "kids", Name: "Kids", Currency: "EUR", Annual: i64(9000), Pricing: pricingPerson})
	s, _ := loadSettings()
	c := pricingContent(&session{MemberID: 1, Status: "active"}, "/", s)
	cards := c["tiers"].([]map[string]any)
	if cards[0]["household_href"] != "/account?join=kids" {
		t.Errorf("href = %v", cards[0]["household_href"])
	}
	html := renderSection(t, "members_pricing", c)
	if strings.Contains(html, "Continue to checkout") {
		t.Error("a site with only household tiers offers the direct checkout button")
	}
}

// No person name is part of any public page content.
func TestPricingHasNoPersonNames(t *testing.T) {
	h, _, cookies, _ := personSetup(t)
	_, _ = addPerson(1, "Zorba", nil, nil, false)
	h.settings = stripeSettingsJSON
	h.useTiers()
	s, _ := loadSettings()
	c := pricingContent(nil, "/", s)
	if strings.Contains(mustJSON(c), "Zorba") {
		t.Error("a person name is on the pricing content")
	}
	_ = cookies
}
