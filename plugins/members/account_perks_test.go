package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const perksCode = "PERK-CODE-1"

// perksSite is the account fixture with two tiers: member 1 holds "box" at the
// given plan, "other" carries a code of its own.
func perksSite(t *testing.T, plan planState) (*fakeHost, map[string]string) {
	t.Helper()
	h, m, cookies := accountSetup(t)
	tiers := map[string]tier{
		"box":   {ID: 1, Slug: "box", Name: "Box", Currency: "EUR", Quarterly: i64(9900), PerksText: "Free gift\n\n Early access ", PerksCode: perksCode, PickupAllowed: true},
		"other": {ID: 2, Slug: "other", Name: "Other", Currency: "EUR", Monthly: i64(500), PerksText: "Other perk", PerksCode: "OTHER-CODE"},
	}
	h.db[sqlTierBySlug] = func(a []any) (string, int64, error) {
		if t, ok := tiers[argStr(a, 0)]; ok {
			return mustJSON([]tier{t}), 0, nil
		}
		return "[]", 0, nil
	}
	h.db[sqlListTiers] = func([]any) (string, int64, error) { return mustJSON([]tier{tiers["box"], tiers["other"]}), 0, nil }
	h.db[sqlNextRun] = func(a []any) (string, int64, error) {
		return `[{"name":"Spring","date":"2027-03-14","fulfilment":"delivery","line1":"1 Example Road","city":"London"}]`, 0, nil
	}
	m.plans[1] = plan
	return h, cookies
}

func accountHTML(t *testing.T, cookies map[string]string) (string, map[string]any) {
	c := accountContentOf(t, cookies)
	return renderSection(t, "members_account", c), c
}

func TestAccountPerks(t *testing.T) {
	active := planState{Tier: "box", Status: "active", Interval: intervalQuarter, CustomerID: "cus_1"}
	t.Run("a member of the tier sees its perks, code and next run", func(t *testing.T) {
		_, cookies := perksSite(t, active)
		html, _ := accountHTML(t, cookies)
		for _, want := range []string{`class="hm-perks"`, "<p>Free gift</p>", "<p>Early access</p>", `class="hm-perks__code">` + perksCode, "Next release: Spring, ships w/c 14 Mar 2027, to 1 Example Road, London"} {
			if !strings.Contains(html, want) {
				t.Errorf("missing %q in %s", want, html)
			}
		}
		if strings.Contains(html, "OTHER-CODE") || strings.Contains(html, "Other perk") {
			t.Error("another tier's perks")
		}
	})
	t.Run("a comp of the tier sees them too", func(t *testing.T) {
		_, cookies := perksSite(t, planState{CompTier: "box"})
		if html, _ := accountHTML(t, cookies); !strings.Contains(html, perksCode) {
			t.Error("comp member lacks the perks")
		}
	})
	t.Run("another tier's member does not see this code", func(t *testing.T) {
		_, cookies := perksSite(t, planState{Tier: "other", Status: "active", Interval: "month", CustomerID: "cus_1"})
		html, _ := accountHTML(t, cookies)
		if strings.Contains(html, perksCode) || !strings.Contains(html, "OTHER-CODE") {
			t.Errorf("page %s", html)
		}
	})
	t.Run("free, lapsed and signed-out see none", func(t *testing.T) {
		lapsed := planState{Tier: "box", Status: "canceled", Interval: intervalQuarter, PeriodEnd: &t0}
		for name, plan := range map[string]planState{"free": {}, "lapsed": lapsed} {
			_, cookies := perksSite(t, plan)
			if html, _ := accountHTML(t, cookies); strings.Contains(html, "hm-perks") || strings.Contains(html, perksCode) || strings.Contains(html, "Next release:") {
				t.Errorf("%s: perks shown: %s", name, html)
			}
		}
		perksSite(t, active)
		out, _ := pageFilter(pageAt("/account", nil, nil))
		b, _ := json.Marshal(blockOf(t, out, "members_account").Content)
		if strings.Contains(string(b), perksCode) || !strings.Contains(string(b), "signed_out") {
			t.Errorf("signed-out content %s", b)
		}
	})
	t.Run("a host error on the run line leaves the perks", func(t *testing.T) {
		h, cookies := perksSite(t, active)
		h.db[sqlNextRun] = func([]any) (string, int64, error) {
			return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "boom 1 Example Road"}
		}
		html, c := accountHTML(t, cookies)
		if c["next_run"] != nil || !strings.Contains(html, perksCode) {
			t.Errorf("content %v", c)
		}
		assertNoSecrets(t, h.logs, "1 Example Road")
	})
}

func TestPerksCodeStaysOffPublicOutput(t *testing.T) {
	h, cookies := perksSite(t, planState{Tier: "box", Status: "active", Interval: intervalQuarter, CustomerID: "cus_1"})
	h.settings = stripeOn
	out, _ := pageFilter(pageAt("/subscribe", nil, cookies))
	for _, b := range out.Blocks {
		raw, _ := json.Marshal(b.Content)
		html := ""
		if b.Type == "members_pricing" {
			html = renderSection(t, "members_pricing", b.Content)
		}
		if strings.Contains(string(raw), perksCode) || strings.Contains(html, perksCode) || strings.Contains(html, "hm-perks") {
			t.Errorf("%s block holds the perks code", b.Type)
		}
	}
	raw, _ := json.Marshal(offeredCards(t))
	if strings.Contains(string(raw), perksCode) {
		t.Error("tier cards hold the perks code")
	}
}

func offeredCards(t *testing.T) []map[string]any {
	tiers, err := offeredTiers()
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, tt := range tiers {
		out = append(out, tierCard(tt))
	}
	return out
}

func TestExportMeDeliverySQL(t *testing.T) {
	for _, want := range []string{"'fulfilment', fulfilment", "'delivery_address', delivery_address", "'deliveries'",
		"FROM delivery_items i JOIN delivery_runs r ON r.id = i.run WHERE i.member = $1::bigint", "i.address->>'country'"} {
		if !strings.Contains(sqlExportMe, want) {
			t.Errorf("sqlExportMe lacks %s", want)
		}
	}
	for _, bad := range []string{"perks_code", "perks_text"} {
		if strings.Contains(sqlExportMe, bad) {
			t.Errorf("sqlExportMe exports %s", bad)
		}
	}
	assertGuardWords(t, sqlExportMe)
	assertGuardWords(t, sqlNextRun)
}

// The access gate answer for a member of the tier carries no perks.
func TestPerksCodeStaysOutOfTheGate(t *testing.T) {
	box := tier{ID: 1, Slug: "box", Name: "Box", Currency: "EUR", Quarterly: i64(9900), Monthly: i64(900), PerksText: "Free gift", PerksCode: perksCode}
	h, m := gateHost(t, box)
	cookie := gateSession(t, m, "active")
	m.plans[1] = planState{Tier: "box", Status: "active", Interval: "month"}
	got := askGate(t, h, sdk.AccessGateValue{Cookies: map[string]string{"s": cookie}, Required: sdk.AccessRequirement{Level: sdk.AccessPaid}})
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), perksCode) || strings.Contains(string(raw), "Free gift") || len(got.Plans) == 0 {
		t.Errorf("gate answer %s", raw)
	}
}
