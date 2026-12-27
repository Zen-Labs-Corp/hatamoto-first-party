package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func officeGet(t *testing.T, pattern string, u *sdk.HTTPUser, query map[string][]string) sdk.HTTPResponse {
	t.Helper()
	res, err := serve(sdk.HTTPRequest{Method: "GET", Path: pattern, Pattern: pattern, User: u, Query: query})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func tripEnv(t *testing.T) (*fakeHost, *model, int64) {
	t.Helper()
	h, m, id := openEnv(t)
	dob := "2018-02-03"
	if err := savePerson(1, id, "Sam", &dob, nil); err != nil {
		t.Fatal(err)
	}
	bad, _ := addPerson(1, "<script>alert(1)</script>", &dob, nil, false)
	if err := setPersonSealed(1, bad, "medical", mustSeal(t, "=HYPERLINK(1)", sealContext("person", bad, "medical"))); err != nil {
		t.Fatal(err)
	}
	return h, m, id
}

func TestTripSheet(t *testing.T) {
	h, m, id := tripEnv(t)
	q := map[string][]string{"view": {"trip_sheet"}}

	for _, u := range []*sdk.HTTPUser{asEditor, asViewer, nil} {
		before := len(m.sealOpens)
		if res := officeGet(t, "/admin/members", u, q); res.Status != 403 || len(m.sealOpens) != before || strings.Contains(res.Body, openSentinel) {
			t.Errorf("%v: %d rows %d", u, res.Status, len(m.sealOpens)-before)
		}
	}

	res := officeGet(t, "/admin/members", asOwner, q)
	if res.Status != 200 || !strings.HasPrefix(res.Headers["Content-Type"], "text/html") || res.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("owner: %d %v", res.Status, res.Headers)
	}
	for _, want := range []string{"Sam", "Kai 555", openSentinel, openSentinel + "-allergy", "Ada", "&lt;script&gt;alert(1)&lt;/script&gt;"} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("sheet lacks %q", want)
		}
	}
	if strings.Contains(res.Body, "<script>") {
		t.Error("a name was not escaped")
	}
	if len(m.sealOpens) != 2 {
		t.Fatalf("seal_opens = %+v", m.sealOpens)
	}
	for _, o := range m.sealOpens {
		if o.UserID != "u-owner" || o.Action != "trip_sheet" || o.Field != "all" || o.At.IsZero() {
			t.Errorf("row = %+v", o)
		}
	}
	_ = id

	// Groups narrow the sheet and its log.
	h.settings = strings.Replace(h.settings, `{"directory_fields"`, `{"age_groups":[{"name":"Little","min_age":0,"max_age":5},{"name":"Big","min_age":6,"max_age":99}],"directory_fields"`, 1)
	m.sealOpens = nil
	res = officeGet(t, "/admin/members", asOwner, map[string][]string{"view": {"trip_sheet"}, "group": {"Little"}})
	if res.Status != 200 || !strings.Contains(res.Body, "Group: Little") || strings.Contains(res.Body, "Sam") || len(m.sealOpens) != 0 {
		t.Errorf("group: %d, %d rows", res.Status, len(m.sealOpens))
	}
	if res := officeGet(t, "/admin/members", asOwner, map[string][]string{"view": {"trip_sheet"}, "group": {"Nope"}}); res.Status != 400 {
		t.Errorf("unknown group: %d", res.Status)
	}
	for _, l := range h.logs {
		if strings.Contains(l, openSentinel) || strings.Contains(l, "Kai") {
			t.Errorf("log holds a value: %q", l)
		}
	}
}

func TestTripSheetEditorAllowedByOwner(t *testing.T) {
	h, m, _ := tripEnv(t)
	h.settings = strings.Replace(h.settings, `{"directory_fields"`, `{"sensitive_roles":["owner","editor"],"directory_fields"`, 1)
	res := officeGet(t, "/admin/members", asEditor, map[string][]string{"view": {"trip_sheet"}})
	if res.Status != 200 || len(m.sealOpens) != 2 || m.sealOpens[0].UserID != "u-editor" {
		t.Errorf("%d %+v", res.Status, m.sealOpens)
	}
}

func TestTripSheetSQLGuardWords(t *testing.T) {
	assertGuardWords(t, sqlPeopleExport)
	assertGuardWords(t, sqlLoggedPeopleSealed)
}
