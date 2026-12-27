package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func visitorAnswer(t *testing.T, cookie string) sdk.AccessVisitorValue {
	t.Helper()
	in, _ := json.Marshal(sdk.AccessVisitorValue{Cookies: map[string]string{"s": cookie}})
	out, err := guest.Handle(sdk.AccessVisitor.Export(), in)
	if err != nil {
		t.Fatalf("filter returned an error: %v", err)
	}
	var got sdk.AccessVisitorValue
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func visitorEnv(t *testing.T, status string) (*fakeHost, *model, string, *time.Time) {
	t.Helper()
	h := newFakeHost(t)
	m := h.useModel()
	clock := useClock(t, t0)
	m.members = append(m.members, &memberRow{ID: 7, Email: "ada@example.com", Status: status})
	raw, _, err := createSession(7)
	if err != nil {
		t.Fatal(err)
	}
	return h, m, raw, clock
}

func assertPublic(t *testing.T, got sdk.AccessVisitorValue) {
	t.Helper()
	if got.Level != sdk.AccessPublic || got.Subject != "" || got.Email != "" || len(got.Tiers) != 0 {
		t.Errorf("want public with no identity, got %+v", got)
	}
}

func TestAccessVisitor(t *testing.T) {
	t.Run("no cookie, forged cookie, long cookie", func(t *testing.T) {
		visitorEnv(t, "active")
		for _, c := range []string{"", newToken(), strings.Repeat("a", 129)} {
			assertPublic(t, visitorAnswer(t, c))
		}
	})
	t.Run("expired session", func(t *testing.T) {
		_, _, raw, clock := visitorEnv(t, "active")
		*clock = t0.Add(31 * 24 * time.Hour)
		assertPublic(t, visitorAnswer(t, raw))
	})
	t.Run("not active: no subject, no email", func(t *testing.T) {
		for _, status := range []string{"pending", "unsubscribed"} {
			_, _, raw, _ := visitorEnv(t, status)
			assertPublic(t, visitorAnswer(t, raw))
		}
	})
	t.Run("active free member", func(t *testing.T) {
		_, _, raw, _ := visitorEnv(t, "active")
		got := visitorAnswer(t, raw)
		if got.Level != sdk.AccessMembers || got.Subject != "m7" || got.Email != "ada@example.com" || len(got.Tiers) != 0 {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("paid member holds a level and tiers", func(t *testing.T) {
		_, m, raw, _ := visitorEnv(t, "active")
		m.plans[7] = planState{Tier: "family", Status: "active"}
		got := visitorAnswer(t, raw)
		if got.Level != sdk.AccessPaid || !slices.Equal(got.Tiers, []string{"family"}) || got.Subject != "m7" || got.Email != "ada@example.com" {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("a database error answers public", func(t *testing.T) {
		h, _, raw, _ := visitorEnv(t, "active")
		h.hostErr[sdk.FnDBQuery] = &sdk.HostError{Code: sdk.ErrInternal, Message: "boom " + raw}
		assertPublic(t, visitorAnswer(t, raw))
		assertNoSecrets(t, h.logs, raw)
	})
	t.Run("a settings error answers public", func(t *testing.T) {
		h, _, raw, _ := visitorEnv(t, "active")
		h.hostErr[sdk.FnSettingsGet] = &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
		assertPublic(t, visitorAnswer(t, raw))
	})
	t.Run("a panic answers public", func(t *testing.T) {
		h, _, raw, _ := visitorEnv(t, "active")
		h.db[sqlPlanOf] = func([]any) (string, int64, error) { panic("boom") }
		assertPublic(t, visitorAnswer(t, raw))
	})
}

// No person on the membership is in the answer: only the payer's subject and address.
func TestAccessVisitorCarriesNoPeople(t *testing.T) {
	_, m, raw, _ := visitorEnv(t, "active")
	m.plans[7] = planState{Tier: "family", Status: "active"}
	id, _ := addPerson(7, "Sam-Person-Name", ptrStr("2015-06-01"), nil, false)
	_ = setPersonSealed(7, id, "medical", "S(person:1:medical):x")
	in, _ := json.Marshal(sdk.AccessVisitorValue{Cookies: map[string]string{"s": raw}})
	out, err := guest.Handle(sdk.AccessVisitor.Export(), in)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "Sam-Person-Name") || strings.Contains(string(out), "2015") || strings.Contains(string(out), "S(person") {
		t.Errorf("answer holds person data: %s", out)
	}
}
