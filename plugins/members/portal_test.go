package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const portalAnswerURL = "https://billing.stripe.com/p/session/test_1"

type portalRig struct {
	h       *fakeHost
	m       *model
	st      *stripeFake
	cookies map[string]string
}

func newPortalRig(t *testing.T, customer string) *portalRig {
	t.Helper()
	h, m := site(t)
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `"}`
	st := useStripe(t)
	st.answers["POST "+stripeAPI+"/v1/billing_portal/sessions"] = [2]string{"200", `{"url":"` + portalAnswerURL + `"}`}
	m.members = append(m.members, &memberRow{ID: 4, Email: "ada@example.com", Status: "active"})
	raw, _, err := createSession(4)
	if err != nil {
		t.Fatal(err)
	}
	m.plans[4] = planState{CustomerID: customer}
	return &portalRig{h: h, m: m, st: st, cookies: map[string]string{"s": raw}}
}

func getPortal(cookies map[string]string) sdk.HTTPResponse {
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/portal", Cookies: cookies})
	return res
}

func TestPortalRoute(t *testing.T) {
	t.Run("anonymous is sent to sign in and nothing is fetched", func(t *testing.T) {
		r := newPortalRig(t, "cus_test1")
		res := getPortal(nil)
		if res.Status != 303 || res.Headers["Location"] != "/signin?from=%2Faccount" || len(r.st.calls) != 0 {
			t.Fatalf("%d %v calls %d", res.Status, res.Headers, len(r.st.calls))
		}
	})

	t.Run("a customer gets one portal session and a link", func(t *testing.T) {
		r := newPortalRig(t, "cus_test1")
		res := getPortal(r.cookies)
		if res.Status != 200 || !strings.Contains(res.Body, `href="`+portalAnswerURL+`"`) {
			t.Fatalf("%d %s", res.Status, res.Body)
		}
		if _, ok := res.Headers["Location"]; ok {
			t.Fatal("answer has a Location header")
		}
		if len(r.st.calls) != 1 || r.st.calls[0].method != "POST" || r.st.calls[0].url != stripeAPI+"/v1/billing_portal/sessions" {
			t.Fatalf("calls %+v", r.st.calls)
		}
		f := r.st.calls[0].form()
		if f.Get("customer") != "cus_test1" || f.Get("return_url") != "https://site.example.com/account" {
			t.Fatalf("form %v", f)
		}
		assertNoSecrets(t, r.h.logs, testStripeKey)
	})

	t.Run("an answer on another host gives no link", func(t *testing.T) {
		for _, bad := range []string{"https://evil.example/p", "http://billing.stripe.com/p", "https://billing.stripe.com:444/p", ""} {
			r := newPortalRig(t, "cus_test1")
			r.st.answers["POST "+stripeAPI+"/v1/billing_portal/sessions"] = [2]string{"200", `{"url":"` + bad + `"}`}
			res := getPortal(r.cookies)
			if res.Status != 503 || strings.Contains(res.Body, "Continue to billing") {
				t.Errorf("%q: %d %s", bad, res.Status, res.Body)
			}
		}
	})

	t.Run("a Stripe failure is a notice without Stripe's text", func(t *testing.T) {
		r := newPortalRig(t, "cus_test1")
		r.st.answers["POST "+stripeAPI+"/v1/billing_portal/sessions"] = [2]string{"402", `{"error":"` + testStripeKey + `"}`}
		res := getPortal(r.cookies)
		if res.Status != 503 || strings.Contains(res.Body, testStripeKey) {
			t.Fatalf("%d %s", res.Status, res.Body)
		}
	})

	t.Run("a member without a customer goes to the plans page", func(t *testing.T) {
		r := newPortalRig(t, "")
		res := getPortal(r.cookies)
		if res.Status != 303 || res.Headers["Location"] != "/subscribe" || len(r.st.calls) != 0 {
			t.Fatalf("%d %v", res.Status, res.Headers)
		}
	})

	t.Run("no key says billing is not set up and calls nobody", func(t *testing.T) {
		r := newPortalRig(t, "cus_test1")
		r.h.settings = `{}`
		res := getPortal(r.cookies)
		if !strings.Contains(res.Body, "Billing is not set up") || len(r.st.calls) != 0 {
			t.Fatalf("%d %s calls %d", res.Status, res.Body, len(r.st.calls))
		}
	})
}

func TestPlanCard(t *testing.T) {
	at := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	end := time.Date(2027, 12, 4, 0, 0, 0, 0, time.UTC)
	past := at.AddDate(0, -1, 0)
	recent := at.AddDate(0, 0, -3)
	future := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	pro := &tier{Slug: "pro", Name: "Ledger Pro", Currency: "EUR", Monthly: i64(900), Annual: i64(9000)}
	for _, c := range []struct {
		name                            string
		p                               planState
		t                               *tier
		title, price, line, manage, see string
	}{
		{"active yearly", planState{Tier: "pro", Status: "active", Interval: "year", PeriodEnd: &end, CustomerID: "cus_1"}, pro, "Ledger Pro, yearly", "EUR 90", "Renews 4 Dec 2027", portalPath, ""},
		{"trialing", planState{Tier: "pro", Status: "trialing", Interval: "month", PeriodEnd: &end, CustomerID: "cus_1"}, pro, "Ledger Pro, monthly", "EUR 9", "Trial ends 4 Dec 2027", portalPath, ""},
		{"canceled at period end", planState{Tier: "pro", Status: "active", Interval: "year", PeriodEnd: &end, CancelAtEnd: true, CustomerID: "cus_1"}, pro, "Ledger Pro, yearly", "EUR 90", "Ends 4 Dec 2027", portalPath, ""},
		{"canceled", planState{Tier: "pro", Status: "canceled", Interval: "year", PeriodEnd: &end, CustomerID: "cus_1"}, nil, "pro, yearly", "", "Ends 4 Dec 2027", portalPath, ""},
		{"past due", planState{Tier: "pro", Status: "past_due", Interval: "month", PeriodEnd: &future, PastDueSince: &recent, CustomerID: "cus_1"}, pro, "Ledger Pro, monthly", "EUR 9", "Payment failed: update your card", portalPath, ""},
		{"past due beyond the grace is free", planState{Tier: "pro", Status: "past_due", Interval: "month", PeriodEnd: &future, PastDueSince: &past, CustomerID: "cus_1"}, pro, "Free member", "", "", portalPath, pathSubscribe},
		{"comp with tier", planState{CompTier: "pro", CompUntil: &future}, pro, "Ledger Pro", "", "Complimentary until 1 Mar 2027", "", ""},
		{"comp without end", planState{CompTier: "pro"}, pro, "Ledger Pro", "", "Complimentary", "", ""},
		{"comp without tier", planState{CompUntil: &future}, nil, "Complimentary", "", "Complimentary until 1 Mar 2027", "", ""},
		{"expired comp is free", planState{CompUntil: &past}, nil, "Free member", "", "", "", pathSubscribe},
		{"lapsed customer is free with a portal link", planState{Tier: "pro", Status: "canceled", PeriodEnd: &past, CustomerID: "cus_1"}, pro, "Free member", "", "", portalPath, pathSubscribe},
		{"free", planState{}, nil, "Free member", "", "", "", pathSubscribe},
	} {
		got := planCardFor(c.p, c.t, at, 7)
		if got.Title != c.title || got.Price != c.price || got.Line != c.line || got.ManageHref != c.manage || got.PlansHref != c.see || got.Free != (c.title == "Free member") {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestAccountPlanContent(t *testing.T) {
	h, m, cookies := accountSetup(t)
	h.db[sqlTierBySlug] = func([]any) (string, int64, error) {
		return mustJSON([]tier{{Slug: "pro", Name: "Ledger Pro", Currency: "EUR", Annual: i64(9000)}}), 0, nil
	}
	end := t0.AddDate(0, 6, 0)
	m.plans[m.sessions[0].MemberID] = planState{Tier: "pro", Status: "active", Interval: "year", PeriodEnd: &end, CustomerID: "cus_1"}
	out, _ := pageFilter(pageAt("/account", nil, cookies))
	b := blockOf(t, out, "members_account")
	if b.Content["plan"] != "Ledger Pro, yearly" || b.Content["plan_price"] != "EUR 90" || b.Content["plan_meta"] != "EUR 90 a year · Renews 1 Jul 2027" || b.Content["manage_href"] != portalPath {
		t.Fatalf("content %v", b.Content)
	}
	html := renderSection(t, "members_account", b.Content)
	for _, want := range []string{"Ledger Pro, yearly", "EUR 90", "Renews 1 Jul 2027", `<a href="/p/members/portal">Manage billing</a>`} {
		if !strings.Contains(html, want) {
			t.Errorf("lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "See plans") {
		t.Error("a subscriber is offered plans")
	}
}
