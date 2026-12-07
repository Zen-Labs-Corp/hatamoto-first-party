package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func TestAccessCheck(t *testing.T) {
	members := sdk.AccessRequirement{Level: sdk.AccessMembers}
	cases := []struct {
		name      string
		status    string // "" = no session at all
		cookie    func(raw string) string
		required  sdk.AccessRequirement
		advance   time.Duration
		dbErr     bool
		granted   bool
		wantLevel string
	}{
		{name: "no cookie", cookie: func(string) string { return "" }, required: members},
		{name: "forged cookie", cookie: func(string) string { return newToken() }, required: members},
		{name: "cookie over 128 chars", cookie: func(string) string { return strings.Repeat("a", 129) }, required: members},
		{name: "expired session", status: "active", required: members, advance: 31 * 24 * time.Hour},
		{name: "pending member", status: "pending", required: members},
		{name: "unsubscribed member", status: "unsubscribed", required: members},
		{name: "confirmed member, members", status: "active", required: members, granted: true, wantLevel: sdk.AccessMembers},
		{name: "confirmed member, paid", status: "active", required: sdk.AccessRequirement{Level: sdk.AccessPaid}, wantLevel: sdk.AccessMembers},
		{name: "confirmed member, tiers", status: "active", required: sdk.AccessRequirement{Level: sdk.AccessTiers, Tiers: []string{"pro"}}, wantLevel: sdk.AccessMembers},
		{name: "confirmed member, public", status: "active", required: sdk.AccessRequirement{Level: sdk.AccessPublic}, wantLevel: sdk.AccessMembers},
		{name: "database error", status: "active", required: members, dbErr: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newFakeHost(t)
			m := h.useModel()
			clock := useClock(t, t0)
			raw := "unused"
			if c.status != "" {
				m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: c.status})
				var err error
				if raw, _, err = createSession(1); err != nil {
					t.Fatal(err)
				}
			}
			cookie := raw
			if c.cookie != nil {
				cookie = c.cookie(raw)
			}
			*clock = t0.Add(c.advance)
			if c.dbErr {
				h.hostErr[sdk.FnDBQuery] = &sdk.HostError{Code: sdk.ErrInternal, Message: "boom " + raw}
			}
			execBefore := len(h.callsOf(sdk.FnDBExec))
			in, _ := json.Marshal(sdk.AccessCheckValue{Cookies: map[string]string{"s": cookie}, Required: c.required})
			out, err := guest.Handle(sdk.AccessCheck.Export(), in)
			if err != nil {
				t.Fatalf("filter returned an error: %v", err)
			}
			var got sdk.AccessCheckValue
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			if got.Granted != c.granted || got.Level != c.wantLevel {
				t.Fatalf("granted %v level %q, want %v %q", got.Granted, got.Level, c.granted, c.wantLevel)
			}
			if !c.granted && strings.Contains(string(out), `"granted":true`) {
				t.Fatalf("denied answer says granted: %s", out)
			}
			if len(h.callsOf(sdk.FnDBExec)) != execBefore {
				t.Fatal("access.check wrote")
			}
			assertNoSecrets(t, h.logs, raw, cookie)
		})
	}
}

func TestAccessCheckMalformedPayload(t *testing.T) {
	newFakeHost(t)
	for _, in := range []string{``, `not json`, `{"cookies":"x"}`, `{"cookies":{"s":5}}`, `[]`} {
		out, err := guest.Handle(sdk.AccessCheck.Export(), []byte(in))
		if err == nil && strings.Contains(string(out), `"granted":true`) {
			t.Errorf("payload %q was granted: %s", in, out)
		}
	}
}

func TestAccessCheckRecoversFromPanic(t *testing.T) {
	h := newFakeHost(t)
	h.useModel()
	// A handler that panics must still end in "not granted".
	h.db[sqlSessionByHash] = func([]any) (string, int64, error) { panic("boom") }
	out, err := accessCheck(sdk.AccessCheckValue{Cookies: map[string]string{"s": newToken()}, Required: sdk.AccessRequirement{Level: sdk.AccessMembers}})
	if err != nil || out.Granted || out.Level != "" {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestBuilderDataAccessOptions(t *testing.T) {
	in, _ := json.Marshal(sdk.BuilderDataRequest{Requests: []sdk.BuilderDataQuery{
		{ID: "a", Source: "ext.members.access_options", Limit: 1000},
		{ID: "b", Source: "ext.members.other"},
	}})
	out, err := guest.Handle(sdk.BuilderData.Export(), in)
	if err != nil {
		t.Fatal(err)
	}
	var got sdk.BuilderDataRequest
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Results) != 1 || got.Results[0].ID != "a" || got.Results[0].Error != "" {
		t.Fatalf("results %+v", got.Results)
	}
	items := got.Results[0].Items
	if len(items) != 1 || items[0].Title != "Members" || items[0].Attrs["level"] != "members" || items[0].Attrs["tier"] != "" {
		t.Fatalf("items %+v", items)
	}
}
