package main

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

const routeFieldsJSON = `{"directory_enabled":true,"directory_consent_version":2,"directory_fields":[` +
	`{"key":"sector","label":"Sector","kind":"select","options":["a","b"],"visibility":"public"},` +
	`{"key":"tags","label":"Tags","kind":"multi_select","options":["x","y"],"visibility":"public"},` +
	`{"key":"site","label":"Site","kind":"url","visibility":"public"},` +
	`{"key":"mail","label":"Email","kind":"email","visibility":"members"},` +
	`{"key":"tel","label":"Phone","kind":"phone","visibility":"members"}]}`

type listingSaves struct {
	name    []any
	values  string
	consent int
	execs   []string
}

// listingRoutesSetup is a signed-in member 1 with the directory on.
func listingRoutesSetup(t *testing.T, plan string) (map[string]string, string, *listingSaves, *fakeHost) {
	h, m, cookies := accountSetup(t)
	useClock(t, t0.Add(time.Hour))
	h.settings = routeFieldsJSON
	got := &listingSaves{}
	h.db[sqlPlanOf] = func([]any) (string, int64, error) { return plan, 0, nil }
	h.db[sqlConsentLatest] = func([]any) (string, int64, error) { return `{"version":1}`, 0, nil }
	h.db[sqlConsentGive] = func([]any) (string, int64, error) { got.consent++; return "", 1, nil }
	h.db[sqlListingSave] = func(a []any) (string, int64, error) {
		got.name = a
		return `{"state":"pending","slug":""}`, 0, nil
	}
	h.db[sqlListingValuesReplace] = func(a []any) (string, int64, error) { got.values = a[1].(string); return "", 1, nil }
	h.db[sqlListingWithdraw] = func([]any) (string, int64, error) { got.execs = append(got.execs, "withdraw"); return "", 1, nil }
	return cookies, m.sessions[0].CSRF, got, h
}

func listingForm(csrf string, kv ...string) url.Values {
	v := url.Values{"csrf": {csrf}, "directory": {"profile"}, "listing_name": {"Oak Co"}, "consent": {"1"}}
	for i := 0; i+1 < len(kv); i += 2 {
		v.Add(kv[i], kv[i+1])
	}
	return v
}

const paidPlan = `{"tier":"pro","status":"active"}`

func TestListingSavesValidValues(t *testing.T) {
	cookies, csrf, got, _ := listingRoutesSetup(t, paidPlan)
	res := post("/prefs", listingForm(csrf, "v_sector", "b", "v_tags", "x", "v_tags", "y", "v_site", "https://oak.example", "v_mail", "A@B.example", "v_tel", "+44 20 7946"), cookies)
	if res.Status != 303 || loc(res) != "/account#listing" {
		t.Fatalf("%d %q", res.Status, loc(res))
	}
	if got.name[1] != "Oak Co" || got.name[2] != "pending" || got.consent != 1 {
		t.Errorf("save %+v consent %d", got.name, got.consent)
	}
	for _, want := range []string{`"b"`, `"x"`, `"y"`, `https://oak.example`, `a@b.example`, `+44 20 7946`} {
		if !strings.Contains(got.values, want) {
			t.Errorf("values %s lack %s", got.values, want)
		}
	}
}

func TestListingRefusals(t *testing.T) {
	cookies, csrf, got, _ := listingRoutesSetup(t, paidPlan)
	for name, f := range map[string]url.Values{
		"no csrf":        {"directory": {"profile"}, "listing_name": {"x"}, "consent": {"1"}},
		"empty name":     func() url.Values { v := listingForm(csrf); v.Set("listing_name", "  "); return v }(),
		"long name":      func() url.Values { v := listingForm(csrf); v.Set("listing_name", strings.Repeat("a", 121)); return v }(),
		"bad select":     listingForm(csrf, "v_sector", "zzz"),
		"two selects":    listingForm(csrf, "v_sector", "a", "v_sector", "b"),
		"javascript url": listingForm(csrf, "v_site", "javascript:alert(1)"),
		"bad email":      listingForm(csrf, "v_mail", "nope"),
		"bad phone":      listingForm(csrf, "v_tel", "call me"),
		"no consent":     func() url.Values { v := listingForm(csrf); v.Del("consent"); return v }(),
		"unknown action": func() url.Values { v := listingForm(csrf); v.Set("directory", "x"); return v }(),
	} {
		want := 400
		if name == "no csrf" {
			want = 403
		}
		if res := post("/prefs", f, cookies); res.Status != want {
			t.Errorf("%s: %d", name, res.Status)
		}
	}
	if got.name != nil {
		t.Error("a refused form wrote a listing")
	}
}

func TestListingFreeMemberRefused(t *testing.T) {
	cookies, csrf, got, _ := listingRoutesSetup(t, `{}`)
	res := post("/prefs", listingForm(csrf), cookies)
	if res.Status != 303 || loc(res) != "/account?listing=not_eligible#listing" || got.name != nil {
		t.Errorf("%d %q %+v", res.Status, loc(res), got)
	}
}

func TestListingDirectoryOff(t *testing.T) {
	cookies, csrf, got, h := listingRoutesSetup(t, paidPlan)
	h.settings = `{}`
	if res := post("/prefs", listingForm(csrf), cookies); res.Status != 404 || got.name != nil {
		t.Errorf("%d", res.Status)
	}
}

func TestListingWithdrawDirectoryOff(t *testing.T) {
	cookies, csrf, got, h := listingRoutesSetup(t, `{}`)
	h.settings = `{}`
	res := post("/prefs", url.Values{"csrf": {csrf}, "directory": {"withdraw"}}, cookies)
	if res.Status != 303 || len(got.execs) != 1 {
		t.Errorf("withdraw with the directory off: %d %+v", res.Status, got)
	}
}

func TestListingWithdraw(t *testing.T) {
	cookies, csrf, got, _ := listingRoutesSetup(t, `{}`)
	res := post("/prefs", url.Values{"csrf": {csrf}, "directory": {"withdraw"}}, cookies)
	if res.Status != 303 || loc(res) != "/account#listing" || len(got.execs) != 1 {
		t.Errorf("a lapsed member may still withdraw: %d %q %+v", res.Status, loc(res), got)
	}
}

func TestListingFullSizeFormSaves(t *testing.T) {
	cookies, csrf, got, h := listingRoutesSetup(t, paidPlan)
	h.settings = `{"directory_enabled":true,"directory_consent_version":2,"directory_fields":[` +
		`{"key":"a","label":"A","kind":"long_text","visibility":"public"},` +
		`{"key":"b","label":"B","kind":"long_text","visibility":"public"}]}`
	long := strings.Repeat("ά", 2000)
	f := listingForm(csrf, "v_a", long, "v_b", long)
	if n := len(f.Encode()); n <= maxFormBody {
		t.Fatalf("form is %d bytes, not over the shared cap", n)
	}
	res := post("/prefs", f, cookies)
	if res.Status != 303 || loc(res) != "/account#listing" || !strings.Contains(got.values, long) {
		t.Fatalf("a full-size listing must save: %d %q", res.Status, loc(res))
	}
	big := url.Values{"csrf": {csrf}, "directory": {"profile"}, "junk": {strings.Repeat("x", maxPrefsBody)}}
	if res := post("/prefs", big, cookies); res.Status != 413 {
		t.Errorf("an oversize body: %d", res.Status)
	}
}
