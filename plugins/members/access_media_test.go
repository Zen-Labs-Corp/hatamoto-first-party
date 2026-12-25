package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const testMediaID = "0b7c3f9e-2d4a-4c1e-9f6b-5a8d7e6c4b3a"

func askAccess(t *testing.T, v sdk.AccessCheckValue) (sdk.AccessCheckValue, string) {
	t.Helper()
	in, _ := json.Marshal(v)
	out, err := guest.Handle(sdk.AccessCheck.Export(), in)
	if err != nil {
		t.Fatalf("filter returned an error: %v", err)
	}
	var got sdk.AccessCheckValue
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	return got, string(out)
}

func TestAccessCheckMedia(t *testing.T) {
	day := 24 * time.Hour
	end := t0.Add(30 * day)
	at := func(x time.Time) *time.Time { return &x }
	visitors := []struct {
		name   string
		member bool
		plan   planState
	}{
		{"anonymous", false, planState{}},
		{"free sign-up", true, planState{}},
		{"current plan", true, planState{Tier: "pro", Status: "active", PeriodEnd: &end}},
		{"right tier (comp)", true, planState{CompTier: "pro", CompUntil: &end}},
		{"wrong tier", true, planState{Tier: "founding", Status: "active", PeriodEnd: &end}},
		{"in grace", true, planState{Tier: "pro", Status: "past_due", PastDueSince: at(t0.Add(-day))}},
		{"lapsed", true, planState{Tier: "pro", Status: "past_due", PastDueSince: at(t0.Add(-30 * day))}},
	}
	levels := []struct {
		name, settings string
		req            sdk.AccessRequirement
	}{
		{"members, free sign-up on", `{"past_due_grace_days":3}`, sdk.AccessRequirement{Level: sdk.AccessMembers}},
		{"members, free sign-up off", `{"past_due_grace_days":3,"free_signup":false}`, sdk.AccessRequirement{Level: sdk.AccessMembers}},
		{"paid", `{"past_due_grace_days":3}`, sdk.AccessRequirement{Level: sdk.AccessPaid}},
		{"tiers pro", `{"past_due_grace_days":3}`, sdk.AccessRequirement{Level: sdk.AccessTiers, Tiers: []string{"pro"}}},
	}
	want := map[string][4]bool{
		"anonymous":         {false, false, false, false},
		"free sign-up":      {true, false, false, false},
		"current plan":      {true, true, true, true},
		"right tier (comp)": {true, true, true, true},
		"wrong tier":        {true, true, true, false},
		"in grace":          {true, true, true, true},
		"lapsed":            {true, false, false, false},
	}
	for _, v := range visitors {
		for li, l := range levels {
			t.Run(v.name+" / "+l.name, func(t *testing.T) {
				ask := func(target sdk.AccessCheckValue) (sdk.AccessCheckValue, string) {
					h := newFakeHost(t)
					m := h.useModel()
					useClock(t, t0)
					h.settings = l.settings
					cookie := "none"
					if v.member {
						cookie = gateSession(t, m, "active")
						m.plans[1] = v.plan
					}
					target.Cookies = map[string]string{"s": cookie}
					target.Required = l.req
					writes := len(h.callsOf(sdk.FnDBExec))
					got, raw := askAccess(t, target)
					if len(h.callsOf(sdk.FnDBExec)) != writes || len(h.callsOf(sdk.FnHTTPFetch)) != 0 {
						t.Fatal("access.check wrote or called out")
					}
					assertNoSecrets(t, h.logs, cookie)
					return got, raw
				}
				media, raw := ask(sdk.AccessCheckValue{Media: &sdk.MediaRef{ID: testMediaID}})
				entry, _ := ask(sdk.AccessCheckValue{Entity: sdk.EntityRef{ID: "e1"}})
				if media.Granted != want[v.name][li] {
					t.Fatalf("media granted %v, want %v", media.Granted, want[v.name][li])
				}
				if media.Granted != entry.Granted || media.Level != entry.Level {
					t.Fatalf("media %v/%q differs from entry %v/%q", media.Granted, media.Level, entry.Granted, entry.Level)
				}
				if !media.Granted && strings.Contains(raw, `"granted":true`) {
					t.Fatalf("denied answer says granted: %s", raw)
				}
			})
		}
	}
}

func TestAccessCheckMediaMalformed(t *testing.T) {
	end := t0.Add(30 * 24 * time.Hour)
	members := sdk.AccessRequirement{Level: sdk.AccessMembers}
	shape := []struct {
		name string
		v    sdk.AccessCheckValue
	}{
		{"both set", sdk.AccessCheckValue{Media: &sdk.MediaRef{ID: testMediaID}, Entity: sdk.EntityRef{ID: "e1"}}},
		{"media and a schema slug", sdk.AccessCheckValue{Media: &sdk.MediaRef{ID: testMediaID}, Entity: sdk.EntityRef{SchemaSlug: "post"}}},
		{"neither set", sdk.AccessCheckValue{}},
		{"empty media id", sdk.AccessCheckValue{Media: &sdk.MediaRef{ID: ""}}},
		{"short media id", sdk.AccessCheckValue{Media: &sdk.MediaRef{ID: "m1"}}},
		{"uppercase media id", sdk.AccessCheckValue{Media: &sdk.MediaRef{ID: strings.ToUpper(testMediaID)}}},
		{"trailing junk", sdk.AccessCheckValue{Media: &sdk.MediaRef{ID: testMediaID + "x"}}},
	}
	setup := func(t *testing.T) string {
		h := newFakeHost(t)
		m := h.useModel()
		useClock(t, t0)
		cookie := gateSession(t, m, "active")
		m.plans[1] = planState{Tier: "pro", Status: "active", PeriodEnd: &end}
		return cookie
	}
	for _, c := range shape {
		t.Run(c.name, func(t *testing.T) {
			c.v.Cookies = map[string]string{"s": setup(t)}
			c.v.Required = members
			got, raw := askAccess(t, c.v)
			if got.Granted || got.Level != "" {
				t.Fatalf("granted %v level %q: %s", got.Granted, got.Level, raw)
			}
		})
	}
	for _, level := range []string{"gold", "", "public"} {
		t.Run("level "+level, func(t *testing.T) {
			got, raw := askAccess(t, sdk.AccessCheckValue{
				Cookies:  map[string]string{"s": setup(t)},
				Media:    &sdk.MediaRef{ID: testMediaID},
				Required: sdk.AccessRequirement{Level: level},
			})
			if got.Granted {
				t.Fatalf("granted at level %q: %s", level, raw)
			}
		})
	}
	for _, raw := range []string{`{"media":"x"}`, `{"media":{"id":5}}`, `{"media":null,"entity":{}}`} {
		t.Run(raw, func(t *testing.T) {
			h := newFakeHost(t)
			h.useModel()
			out, err := guest.Handle(sdk.AccessCheck.Export(), []byte(raw))
			if err == nil && strings.Contains(string(out), `"granted":true`) {
				t.Fatalf("granted: %s", out)
			}
		})
	}
}

func TestGateSectionFile(t *testing.T) {
	const signIn = `href="/signin?from=%2fmedia%2f2026%2f12%2fchecklist.pdf"`
	for name, c := range map[string]struct {
		content  map[string]any
		wantJoin bool
	}{
		"members": {map[string]any{"media_id": testMediaID, "level": "members"}, true},
		"paid":    {map[string]any{"media_id": testMediaID, "level": "paid"}, false},
		"tiers":   {map[string]any{"media_id": testMediaID, "level": "tiers", "tiers": []string{"pro"}}, false},
	} {
		out := renderData(t, "members_gate", map[string]any{
			"Content": c.content,
			"Page":    map[string]any{"Path": "/media/2026/12/checklist.pdf"},
		})
		if !strings.Contains(out, "This file is for members.") {
			t.Errorf("%s: no file title in %s", name, out)
		}
		if n := strings.Count(out, signIn); n != 1 {
			t.Errorf("%s: %d sign-in links, want 1, in %s", name, n, out)
		}
		if strings.Contains(out, "Join free") != c.wantJoin || strings.Contains(out, "See plans") == c.wantJoin {
			t.Errorf("%s: wrong secondary link in %s", name, out)
		}
		for _, bad := range []string{"This post is", "This lesson", "pro", "Already a member"} {
			if strings.Contains(out, bad) {
				t.Errorf("%s: unexpected %q in %s", name, bad, out)
			}
		}
		noScript(t, out)
	}
}
