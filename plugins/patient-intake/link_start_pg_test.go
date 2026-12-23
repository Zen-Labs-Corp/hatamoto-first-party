package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const twoStepDef = `{"version":1,"steps":[{"title":"One","fields":[{"type":"text","key":"city","label":"City"}]},` +
	`{"title":"Two","fields":[{"type":"text","key":"note","label":"Note"}]}]}`

// rotatedKey makes the first link key through the admin route and returns it.
func rotatedKey(t *testing.T) string {
	t.Helper()
	code, body := adminSend(t, http.MethodPost, "/admin/key/rotate", "", asOwner, `{}`)
	key, _ := body["key"].(string)
	if code != http.StatusOK || key == "" {
		t.Fatalf("rotate = %d %v", code, body)
	}
	return key
}

// linkQuery is the query of a link to the form, sealed with key.
func linkQuery(t *testing.T, key, slug, ref string, x time.Time) url.Values {
	t.Helper()
	plain := strings.Replace(string(linkPlain(x)), "first-visit", slug, 1)
	plain = strings.Replace(plain, "K7M2QX", ref, 1)
	d, err := sealLink(key, []byte(plain), nil)
	if err != nil {
		t.Fatal(err)
	}
	return url.Values{"v": {"1"}, "d": {d}}
}

func TestPGLinkStartRefusals(t *testing.T) {
	e := openPG(t)
	logs := captureLogs(e)
	seedLiveForm(t, e, "first-visit", false)
	seedLiveForm(t, e, "old-form", false)
	seed(t, e, `UPDATE pti_forms SET status = 'archived' WHERE slug = 'old-form'`)
	key := rotatedKey(t)
	soon := time.Now().Add(time.Hour)
	bad := startGet(t, url.Values{"v": {"1"}, "d": {"x"}})
	if bad.Status != http.StatusBadRequest {
		t.Fatalf("bad link = %d", bad.Status)
	}
	for name, slug := range map[string]string{"unknown form": "nope", "archived form": "old-form"} {
		res := startGet(t, linkQuery(t, key, slug, "K7M2QX", soon))
		if res.Status != http.StatusGone || res.Body != bad.Body {
			t.Errorf("%s = %d, same body %v", name, res.Status, res.Body == bad.Body)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses`); n != 0 {
		t.Errorf("%d responses written by refusals", n)
	}
	for _, l := range logs.lines {
		if l != "link refused" {
			t.Errorf("log line %q", l)
		}
	}
}

func TestPGLinkStartOpensOnce(t *testing.T) {
	e := openPG(t)
	logs := captureLogs(e)
	seedLiveForm(t, e, "first-visit", false)
	seed(t, e, `UPDATE pti_form_versions SET definition = $1::jsonb`, twoStepDef)
	key := rotatedKey(t)
	q := linkQuery(t, key, "first-visit", "K7M2QX", time.Now().Add(time.Hour))

	if v, _, _ := linkOpened(); v != "" {
		t.Fatalf("pairing mark before a link opened: %q", v)
	}
	open := func() *url.URL {
		t.Helper()
		res := startGet(t, q)
		u := redirect(t, res)
		if u.Path != pathIntake || len(u.Query()) != 1 || u.Query().Get(qToken) == "" {
			t.Fatalf("redirect = %s", u)
		}
		return u
	}
	u1 := open()
	u2 := open()
	if u1.Query().Get(qToken) == u2.Query().Get(qToken) {
		t.Error("two opens gave one token")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE booking_ref = 'K7M2QX'`); n != 1 {
		t.Fatalf("%d responses, want 1", n)
	}
	if v, at, _ := linkOpened(); v != "first-visit" || at == nil {
		t.Errorf("pairing mark = %q %v", v, at)
	}
	if b := show(t, u2); b.Type != secStep || b.Content["step"] != "1" {
		t.Errorf("first open shows %s %v", b.Type, b.Content["step"])
	}

	res, err := serve(post(routeStep, url.Values{qToken: {u2.Query().Get(qToken)}, qStep: {"1"}, pGo: {goNext}, "a.city": {"Oslo"}}))
	if err != nil {
		t.Fatal(err)
	}
	redirect(t, res)
	u3 := open()
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE booking_ref = 'K7M2QX'`); n != 1 {
		t.Fatalf("%d responses after a saved step, want 1", n)
	}
	if b := show(t, u3); b.Type != secStep || b.Content["step"] != "2" {
		t.Errorf("third open shows %s %v, want step 2", b.Type, b.Content["step"])
	}

	// A finished response goes to the done page.
	seed(t, e, `UPDATE pti_responses SET status = 'done', submitted_at = now(), keep_until = now() + interval '1 year' WHERE booking_ref = 'K7M2QX'`)
	if u := open2(t, q); u.Path != pathDone || u.Query().Get(qToken) == "" || len(u.Query()) != 1 {
		t.Errorf("done response redirect = %s", u)
	}
	for _, l := range logs.lines {
		for _, secret := range []string{key, q.Get("d"), linkName, linkEmail, "Oslo"} {
			if strings.Contains(l, secret) {
				t.Error("a log line carries link data")
			}
		}
	}
}

// open2 opens the link and returns where it redirects.
func open2(t *testing.T, q url.Values) *url.URL {
	t.Helper()
	return redirect(t, startGet(t, q))
}

// TestPGLinkStartPairingMark: only the current key writes the pairing mark;
// the previous key opens a link for 24 hours and does not.
func TestPGLinkStartPairingMark(t *testing.T) {
	e := openPG(t)
	seedLiveForm(t, e, "first-visit", false)
	oldKey := rotatedKey(t)
	newKey := rotatedKey(t)
	if newKey == oldKey {
		t.Fatal("same key")
	}
	soon := time.Now().Add(time.Hour)
	if u := open2(t, linkQuery(t, oldKey, "first-visit", "AAA1", soon)); u.Path != pathIntake {
		t.Fatalf("previous key link = %s", u)
	}
	if v, _, _ := linkOpened(); v != "" {
		t.Errorf("previous key wrote the pairing mark: %q", v)
	}
	open2(t, linkQuery(t, newKey, "first-visit", "AAA2", soon))
	if v, _, _ := linkOpened(); v != "first-visit" {
		t.Errorf("current key did not write the mark: %q", v)
	}
	// After the overlap the previous key is refused.
	seed(t, e, `UPDATE pti_meta SET rotated_at = now() - interval '25 hours' WHERE key = 'link-key-prev'`)
	res := startGet(t, linkQuery(t, oldKey, "first-visit", "AAA3", soon))
	if res.Status != http.StatusBadRequest {
		t.Errorf("previous key after 24 hours = %d", res.Status)
	}
}
