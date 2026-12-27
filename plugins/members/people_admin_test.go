package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const listSentinel = "SENTINEL-medical-9f3"

// peopleListEnv: payer 1 (paid) with Sam (9) and Robin (16) and payer 2 (no
// plan) with Kit (adult, no photo consent).
func peopleListEnv(t *testing.T) (*fakeHost, *model) {
	t.Helper()
	h, m := site(t)
	h.settings = `{"conduct_version":2,"age_groups":[{"name":"Under 10","min_age":0,"max_age":9},{"name":"Under 17","min_age":10,"max_age":16}],"directory_fields":[]}`
	m.members = append(m.members, &memberRow{ID: 1, Email: "ada@example.com", Name: "Ada", Status: "active"},
		&memberRow{ID: 2, Email: "bo@example.com", Name: "Bo", Status: "active"})
	m.tierSlugs = map[int64]string{7: "family", 8: "single"}
	m.tiers["family"], m.tiers["single"] = "Family", "Single"
	end := t0.AddDate(0, 6, 0)
	m.plans[1] = planState{Tier: "family", Status: "active", PeriodEnd: &end}
	sam, _ := addPerson(1, "Sam", ptrStr("2018-02-03"), ptr64(7), false)
	robin, _ := addPerson(1, "Robin", ptrStr("2011-08-09"), ptr64(7), true)
	kit, _ := addPerson(2, "Kit", nil, ptr64(8), true)
	_ = setPersonSealed(1, sam, "medical", listSentinel)
	_ = setPersonSealed(1, robin, "emergency", "sealed-emergency")
	_ = saveConsent(1, sam, "photo", true, 1)
	_ = saveConsent(1, robin, "photo", false, 1)
	_ = saveConsent(1, robin, "conduct", true, 2)
	_ = saveConsent(1, sam, "conduct", true, 1)
	_ = kit
	return h, m
}

func peopleNames(body map[string]any) []string {
	var out []string
	for _, p := range body["people"].([]any) {
		out = append(out, p.(map[string]any)["name"].(string))
	}
	return out
}

func TestPeopleListRolesAndCounts(t *testing.T) {
	_, _ = peopleListEnv(t)
	for _, u := range []*sdk.HTTPUser{nil, asViewer} {
		if code, _ := adminGet(t, "/admin/members", u, map[string][]string{"view": {"people"}}); code != 403 {
			t.Errorf("%v: %d", u, code)
		}
	}
	for _, u := range []*sdk.HTTPUser{asOwner, asEditor} {
		code, body := adminGet(t, "/admin/members", u, map[string][]string{"view": {"people"}})
		if code != 200 || !slices.Equal(peopleNames(body), []string{"Kit", "Robin", "Sam"}) {
			t.Fatalf("%v: %d %v", u, code, body)
		}
	}
	_, body := adminGet(t, "/admin/members", asEditor, map[string][]string{"view": {"people"}})
	c := body["counts"].(map[string]any)
	groups := c["groups"].([]any)
	if c["all"] != 3.0 || c["unpaid"] != 1.0 || c["no_photo"] != 2.0 ||
		groups[0].(map[string]any)["count"] != 1.0 || groups[1].(map[string]any)["count"] != 1.0 {
		t.Errorf("counts = %v", c)
	}
}

func TestPeopleListFilters(t *testing.T) {
	peopleListEnv(t)
	cases := []struct {
		query map[string][]string
		want  []string
	}{
		{map[string][]string{"filter": {"Under 10"}}, []string{"Sam"}},
		{map[string][]string{"filter": {"family"}}, []string{"Robin", "Sam"}},
		{map[string][]string{"filter": {"unpaid"}}, []string{"Kit"}},
		{map[string][]string{"filter": {"no_photo"}}, []string{"Kit", "Robin"}},
		{map[string][]string{"q": {"sam"}}, []string{"Sam"}},
		{map[string][]string{"q": {"Ada"}}, []string{"Robin", "Sam"}},
		{map[string][]string{"filter": {"nothing"}}, nil},
	}
	for _, c := range cases {
		c.query["view"] = []string{"people"}
		_, body := adminGet(t, "/admin/members", asOwner, c.query)
		if got := peopleNames(body); !slices.Equal(got, c.want) {
			t.Errorf("%v: %v, want %v", c.query, got, c.want)
		}
	}
}

func TestPeopleListDetailsAndPaging(t *testing.T) {
	peopleListEnv(t)
	_, body := adminGet(t, "/admin/members", asOwner, map[string][]string{"view": {"people"}})
	by := map[string]map[string]any{}
	for _, p := range body["people"].([]any) {
		by[p.(map[string]any)["name"].(string)] = p.(map[string]any)
	}
	detail := func(n string) string { return fmt.Sprint(by[n]["details"]) }
	if d := detail("Sam"); !strings.Contains(d, "medical note") || !strings.Contains(d, "missing emergency contact") || !strings.Contains(d, "needs re-acceptance") {
		t.Errorf("Sam: %s", d)
	}
	if d := detail("Robin"); d != "[complete]" {
		t.Errorf("Robin: %s", d)
	}
	if d := detail("Kit"); !strings.Contains(d, "missing date of birth") {
		t.Errorf("Kit: %s", d)
	}
	if by["Sam"]["group"] != "Under 10" || by["Sam"]["payment"] != "Paid" || by["Kit"]["payment"] != "Unpaid" {
		t.Errorf("rows = %v", by)
	}
	for i := 0; i < adminPageSize; i++ {
		_, _ = addPerson(2, fmt.Sprintf("P%03d", i), nil, nil, false)
		if i == 10 {
			break
		}
	}
	_, p2 := adminGet(t, "/admin/members", asOwner, map[string][]string{"view": {"people"}, "page": {"2"}})
	if p2["page"] != 2.0 || p2["total"] != 14.0 || len(p2["people"].([]any)) != 0 {
		t.Errorf("page 2 = %v", p2)
	}
	if code, _ := adminGet(t, "/admin/members", asOwner, map[string][]string{"view": {"people"}, "page": {"0"}}); code != 400 {
		t.Errorf("page 0: %d", code)
	}
}

// Nothing sealed reaches the list or the logs.
func TestPeopleListNeverHoldsSealedText(t *testing.T) {
	h, _ := peopleListEnv(t)
	res, err := serve(sdk.HTTPRequest{Method: "GET", Path: "/admin/members", Pattern: "/admin/members", User: asOwner, Query: map[string][]string{"view": {"people"}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{listSentinel, "sealed-emergency", "S(person"} {
		if strings.Contains(res.Body, s) {
			t.Errorf("body holds %q", s)
		}
		for _, l := range h.logs {
			if strings.Contains(l, s) {
				t.Errorf("log holds %q", s)
			}
		}
	}
	for _, q := range []string{sqlAdminPeople, sqlAdminPeopleCounts} {
		assertGuardWords(t, q)
		for _, col := range []string{"emergency_sealed", "medical_sealed"} {
			for _, part := range strings.Split(q, col)[1:] {
				if !strings.HasPrefix(part, " IS NOT NULL") {
					t.Errorf("%s read other than as a presence test", col)
				}
			}
		}
	}
}
