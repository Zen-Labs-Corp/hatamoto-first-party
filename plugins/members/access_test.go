package main

import (
	"encoding/json"
	"strconv"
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
			in, _ := json.Marshal(sdk.AccessCheckValue{Cookies: map[string]string{"s": cookie}, Entity: sdk.EntityRef{ID: "e1"}, Required: c.required})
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
	out, err := accessCheck(sdk.AccessCheckValue{Cookies: map[string]string{"s": newToken()}, Entity: sdk.EntityRef{ID: "e1"}, Required: sdk.AccessRequirement{Level: sdk.AccessMembers}})
	if err != nil || out.Granted || out.Level != "" {
		t.Fatalf("%+v %v", out, err)
	}
}

// optionsFor runs one builder.data call through the export and returns the
// results by request id.
func optionsFor(t *testing.T, reqs ...sdk.BuilderDataQuery) map[string]sdk.BuilderDataResult {
	t.Helper()
	in, _ := json.Marshal(sdk.BuilderDataRequest{Requests: reqs})
	out, err := guest.Handle(sdk.BuilderData.Export(), in)
	if err != nil {
		t.Fatal(err)
	}
	var got sdk.BuilderDataRequest
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	byID := map[string]sdk.BuilderDataResult{}
	for _, r := range got.Results {
		byID[r.ID] = r
	}
	return byID
}

func optionTitles(items []sdk.BuilderDataItem) string {
	var out []string
	for _, it := range items {
		out = append(out, it.Title+"="+it.Attrs["level"]+"/"+it.Attrs["tier"])
	}
	return strings.Join(out, ",")
}

func useTierList(h *fakeHost, tiers []tier) {
	h.db[sqlListTiers] = func(a []any) (string, int64, error) { return mustJSON(tiers), 0, nil }
}

func TestBuilderDataAccessOptions(t *testing.T) {
	const src = "ext.members.access_options"
	h := newFakeHost(t)
	useTierList(h, []tier{
		{Slug: "founding", Name: "Founding"}, {Slug: "old", Name: "Old", Archived: true}, {Slug: "pro", Name: "Pro"}, {Slug: "bad-", Name: "Bad"},
	})
	got := optionsFor(t, sdk.BuilderDataQuery{ID: "access", Source: src, Limit: 1000},
		sdk.BuilderDataQuery{ID: "b", Source: "ext.members.other"}, sdk.BuilderDataQuery{ID: "access:p1f", Source: src, Limit: 3})
	if len(got) != 2 || got["access"].Error != "" {
		t.Fatalf("results %+v", got)
	}
	want := "Members=members/,Paid subscribers=paid/,Founding=tiers/founding,Pro=tiers/pro,Old (archived)=tiers/old"
	if s := optionTitles(got["access"].Items); s != want {
		t.Fatalf("items %s", s)
	}
	if s := optionTitles(got["access:p1f"].Items); s != "Members=members/,Paid subscribers=paid/,Founding=tiers/founding" {
		t.Fatalf("limit 3, suffixed id: %s", s)
	}
	for _, it := range got["access"].Items {
		lvl := it.Attrs["level"]
		if it.Title == "" || (lvl != "members" && lvl != "paid" && lvl != "tiers") || (lvl == "tiers") != (it.Attrs["tier"] != "") {
			t.Errorf("bad item %+v", it)
		}
		if lvl == "tiers" && !tierSlugRe.MatchString(it.Attrs["tier"]) {
			t.Errorf("slug %q", it.Attrs["tier"])
		}
	}

	useTierList(h, nil)
	if s := optionTitles(optionsFor(t, sdk.BuilderDataQuery{ID: "access", Source: src, Limit: 1000})["access"].Items); s != "Members=members/,Paid subscribers=paid/" {
		t.Fatalf("no tiers: %s", s)
	}
}

func TestAccessOptionsCap(t *testing.T) {
	h := newFakeHost(t)
	var tiers []tier
	for i := 0; i < 60; i++ {
		tiers = append(tiers, tier{Slug: "t" + strconv.Itoa(i), Name: "Tier " + strconv.Itoa(i), Archived: i >= 50})
	}
	useTierList(h, tiers)
	items := optionsFor(t, sdk.BuilderDataQuery{ID: "access", Source: "ext.members.access_options", Limit: 1000})["access"].Items
	if len(items) != sdk.MaxBuilderDataItems {
		t.Fatalf("%d items", len(items))
	}
	for _, it := range items {
		if strings.Contains(it.Title, "archived") {
			t.Fatalf("an archived tier kept over an active one: %s", it.Title)
		}
	}
	if n := len(optionsFor(t, sdk.BuilderDataQuery{ID: "access", Source: "ext.members.access_options"})["access"].Items); n != sdk.MaxBuilderDataItems {
		t.Fatalf("no limit: %d", n)
	}
}

func TestAccessOptionsDatabaseError(t *testing.T) {
	h := newFakeHost(t)
	h.db[sqlListTiers] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "secret"}
	}
	res := optionsFor(t, sdk.BuilderDataQuery{ID: "access", Source: "ext.members.access_options", Limit: 1000})["access"]
	if res.Error == "" || len(res.Items) != 0 || strings.Contains(res.Error, "secret") {
		t.Fatalf("%+v", res)
	}
	assertNoSecrets(t, h.logs)
}
