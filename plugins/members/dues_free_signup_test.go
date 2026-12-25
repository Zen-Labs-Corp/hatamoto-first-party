package main

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func askMembersAccess(t *testing.T, cookie string) sdk.AccessCheckValue {
	t.Helper()
	in, _ := json.Marshal(sdk.AccessCheckValue{Cookies: map[string]string{"s": cookie}, Entity: sdk.EntityRef{ID: "e1"}, Required: sdk.AccessRequirement{Level: sdk.AccessMembers}})
	out, err := guest.Handle(sdk.AccessCheck.Export(), in)
	if err != nil {
		t.Fatal(err)
	}
	var got sdk.AccessCheckValue
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestFreeSignupOff(t *testing.T) {
	day := 24 * time.Hour
	end := t0.Add(30 * day)
	cases := []struct {
		name   string
		free   string
		plan   planState
		member bool
		want   bool
	}{
		{"on: any session", `{}`, planState{}, true, true},
		{"on explicitly: any session", `{"free_signup":true}`, planState{}, true, true},
		{"off: no plan", `{"free_signup":false}`, planState{}, true, false},
		{"off: paid", `{"free_signup":false}`, planState{Tier: "pro", Status: "active", PeriodEnd: &end}, true, true},
		{"off: in grace", `{"free_signup":false}`, planState{Tier: "pro", Status: "past_due", PastDueSince: &t0}, true, true},
		{"off: grace over", `{"free_signup":false}`, planState{Tier: "pro", Status: "past_due", PastDueSince: func() *time.Time { x := t0.Add(-30 * day); return &x }()}, true, false},
		{"off: comp", `{"free_signup":false}`, planState{CompTier: "pro", CompUntil: &end}, true, true},
		{"off: canceled and over", `{"free_signup":false}`, planState{Tier: "pro", Status: "canceled", PeriodEnd: func() *time.Time { x := t0.Add(-day); return &x }()}, true, false},
		{"off: invoice owed past due", `{"free_signup":false}`, planState{Tier: "pro", Status: "active", PeriodEnd: &end, InvoiceDueAt: func() *time.Time { x := t0.Add(-30 * day); return &x }()}, true, false},
		{"off: no session", `{"free_signup":false}`, planState{}, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newFakeHost(t)
			m := h.useModel()
			useClock(t, t0)
			h.settings = c.free
			cookie := "none"
			if c.member {
				cookie = gateSession(t, m, "active")
				m.plans[1] = c.plan
			}
			got := askMembersAccess(t, cookie)
			if got.Granted != c.want {
				t.Fatalf("granted %v, want %v", got.Granted, c.want)
			}
			if c.member && got.Level != sdk.AccessMembers {
				t.Errorf("level %q: an active session still answers members", got.Level)
			}
		})
	}

	t.Run("settings unreadable: not granted", func(t *testing.T) {
		h := newFakeHost(t)
		m := h.useModel()
		useClock(t, t0)
		cookie := gateSession(t, m, "active")
		h.hostErr[sdk.FnSettingsGet] = &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
		if got := askMembersAccess(t, cookie); got.Granted {
			t.Fatal("granted without settings")
		}
	})

	t.Run("gate lists no Free plan", func(t *testing.T) {
		pro := gateTier("pro", "Pro", i64(500), i64(5000))
		for free, want := range map[bool]int{true: 2, false: 1} {
			h, m := gateHost(t, pro)
			if !free {
				h.settings = `{"free_signup":false,"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
			}
			cookie := gateSession(t, m, "active")
			got := askGate(t, h, sdk.AccessGateValue{Cookies: map[string]string{"s": cookie}, Required: sdk.AccessRequirement{Level: sdk.AccessPaid}})
			if err := coreAcceptsGate(got); err != nil {
				t.Fatal(err)
			}
			if len(got.Plans) != want || (!free && (got.Plans[0].Free || got.Plans[0].ID != "pro")) {
				t.Errorf("free=%v: plans %+v", free, got.Plans)
			}
			if !free && got.ViewerPlan != "" {
				t.Errorf("a member without a plan is viewer %q", got.ViewerPlan)
			}
		}
	})
}

func TestFreeSignupOffSignin(t *testing.T) {
	run := func(settingsJSON string) (*fakeHost, *model, sdk.HTTPResponse) {
		h, m := site(t)
		h.settings = settingsJSON
		res := post("/signin", url.Values{"email": {"new@example.com"}, "join": {"1"}, "from": {"/posts/a"}}, nil)
		return h, m, res
	}

	// On: an unknown address joins and gets the confirm link.
	h, m, res := run(`{}`)
	if loc(res) != "/signin?sent=join&from=%2Fposts%2Fa" || len(h.mails) != 1 || m.byEmail("new@example.com") == nil {
		t.Fatalf("on: %q, %d mails", loc(res), len(h.mails))
	}

	// Off: the same answer shape, nobody is created, nothing is sent.
	h, m, res = run(`{"free_signup":false}`)
	if loc(res) != "/signin?sent=1&from=%2Fposts%2Fa" || res.Status != 303 {
		t.Fatalf("off: %d %q", res.Status, loc(res))
	}
	if len(h.mails) != 0 || m.byEmail("new@example.com") != nil || len(m.members) != 0 {
		t.Fatalf("off: %d mails, members %d", len(h.mails), len(m.members))
	}

	// Off: a known member still gets a sign-in link.
	h, m = site(t)
	h.settings = `{"free_signup":false}`
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active"})
	res = post("/signin", url.Values{"email": {"ada@example.com"}, "join": {"1"}}, nil)
	if loc(res) != "/signin?sent=1" || len(h.mails) != 1 || h.mails[0]["subject"] != "Your sign-in link" {
		t.Fatalf("known member: %q, mails %v", loc(res), h.mails)
	}

	// The page: join=1 shows the plain sign-in form only when free sign-up is on.
	for settingsJSON, wantJoin := range map[string]bool{`{}`: true, `{"free_signup":false}`: false} {
		h, _ := site(t)
		h.settings = settingsJSON
		out, err := pageFilter(pageAt("/signin", map[string]string{"join": "1"}, nil))
		if err != nil {
			t.Fatal(err)
		}
		_, joined := blockOf(t, out, signinType).Content["join"]
		if joined != wantJoin {
			t.Errorf("settings %s: join flag %v, want %v", settingsJSON, joined, wantJoin)
		}
	}
	if !strings.Contains(renderSection(t, "members_signin", map[string]any{"state": "form"}), "<form") {
		t.Error("the plain sign-in form is gone")
	}
}
