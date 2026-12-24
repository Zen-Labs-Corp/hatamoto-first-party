package main

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func TestDownloadSQLGuardWords(t *testing.T) {
	for _, q := range []string{sqlDownloadGallery, sqlDownloadFile, sqlDownloadSingle, sqlBundleClaim, sqlBundleWait, sqlBundleIDs, sqlBundleBytes, sqlBundleUnclaim} {
		assertGuardWords(t, q)
	}
}

func TestSizeOfAndSplitWhat(t *testing.T) {
	for in, want := range map[string]string{"web": "large", "full": "original"} {
		if got, ok := sizeOf(in); !ok || got != want {
			t.Errorf("sizeOf(%q) = %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "large", "original", "WEB"} {
		if _, ok := sizeOf(in); ok {
			t.Errorf("sizeOf(%q) accepted", in)
		}
	}
	cases := map[string]struct {
		kind, key string
		ok        bool
	}{
		"file": {"file", "", true}, "favourites": {"favourites", "", true}, "all": {"all", "", true},
		"set:ceremony": {"set", "ceremony", true}, "set:": {"set", "", false}, "set:A b": {"set", "A b", false},
		"": {"", "", false}, "zip": {"", "", false},
	}
	for in, w := range cases {
		kind, key, ok := splitWhat(in)
		if kind != w.kind || key != w.key || ok != w.ok {
			t.Errorf("splitWhat(%q) = %q %q %v", in, kind, key, ok)
		}
	}
}

func TestModeAllows(t *testing.T) {
	cases := []struct {
		mode   string
		counts bool
		kind   string
		want   bool
	}{
		{"none", true, "file", false}, {"none", true, "all", false},
		{"favourites", true, "file", true}, {"favourites", true, "favourites", true},
		{"favourites", true, "all", false}, {"favourites", true, "set", false},
		{"favourites", false, "file", false}, {"favourites", false, "favourites", false},
		{"all", false, "all", true}, {"all", true, "set", true}, {"all", true, "file", true},
	}
	for _, c := range cases {
		if got := modeAllows(c.mode, c.counts, c.kind); got != c.want {
			t.Errorf("%+v = %v", c, got)
		}
	}
}

func TestLinkPath(t *testing.T) {
	for in, want := range map[string]string{
		"/-/pm/abc":                "/-/pm/abc",
		"https://site.test/-/pm/x": "/-/pm/x",
		"//evil.test/-/pm/a":       "/-/pm/a", // only the path survives
	} {
		if got, ok := linkPath(in); !ok || got != want {
			t.Errorf("linkPath(%q) = %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "/-/pm/", "/other/x", "https://site.test/x", "/-/pm/a?x=1", "/-/pm/a#f", "%zz"} {
		if got, ok := linkPath(in); ok {
			t.Errorf("linkPath(%q) accepted as %q", in, got)
		}
	}
}

// downloadFake answers the picker queries for a live session with visitor 9
// and the download gallery row dl merged over an "all" gallery with a PIN.
func downloadFake(t *testing.T, picker, dl map[string]any, file any) *fakeHost {
	t.Helper()
	pk := map[string]any{"visitor": 9}
	for k, v := range picker {
		pk[k] = v
	}
	h := pickerFake(t, pk, 9)
	row := map[string]any{"downloads": "all", "pin_hash": nil, "counts": true, "favourites": 2, "total": 40}
	for k, v := range dl {
		row[k] = v
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlDownloadGallery:
			return jsonString(row), nil
		case sqlDownloadFile:
			return jsonString(file), nil
		case sqlReserve:
			return `{"gallery":1,"visitor":1}`, nil
		}
		return inner(c)
	}
	return h
}

func downloadPost(t *testing.T, body string) sdk.HTTPResponse {
	t.Helper()
	return publicPost(t, "/download/{code}", map[string]string{"code": doorCode}, body,
		map[string]string{"s": strings.Repeat("d", 64)}, "key")
}

func wantDownloadView(t *testing.T, res sdk.HTTPResponse, view string) {
	t.Helper()
	loc := "/g/" + doorCode
	if view != "" {
		loc += "?view=" + view
	}
	wantRedirect(t, res, loc, false)
}

// TestDownloadRefusals checks every refusal redirects with its view and mints nothing.
func TestDownloadRefusals(t *testing.T) {
	const body = "what=file&size=web&file=m1"
	cases := []struct {
		name    string
		picker  map[string]any
		dl      map[string]any
		file    any
		body    string
		want    string
		pinWait bool
	}{
		{"closed", map[string]any{"closed": true}, nil, "a.jpg", body, "", false},
		{"preview", map[string]any{"preview": true}, nil, "a.jpg", body, "download-preview", false},
		{"no session", map[string]any{"session": false}, nil, "a.jpg", body, "", false},
		{"mode none", nil, map[string]any{"downloads": "none"}, "a.jpg", body, "download-off", false},
		{"favourites guest", nil, map[string]any{"downloads": "favourites", "counts": false}, "a.jpg", body, "download-off", false},
		{"file not on list", nil, map[string]any{"downloads": "favourites"}, nil, body, "download-off", false},
		{"unknown file", nil, nil, nil, body, "download-off", false},
		{"bad size", nil, nil, "a.jpg", "what=file&size=huge&file=m1", "download-off", false},
		{"bad what", nil, nil, "a.jpg", "what=zip&size=web&file=m1", "download-off", false},
		{"no file", nil, nil, "a.jpg", "what=file&size=web", "download-off", false},
		{"favourites mode, all", nil, map[string]any{"downloads": "favourites"}, "a.jpg", "what=all&size=web", "download-off", false},
	}
	for _, c := range cases {
		h := downloadFake(t, c.picker, c.dl, c.file)
		res := downloadPost(t, c.body)
		wantDownloadView(t, res, c.want)
		if n := h.count(sdk.FnMediaSign) + h.count(sdk.FnMediaBundle); n != 0 {
			t.Errorf("%s: %d links minted", c.name, n)
		}
		for _, call := range h.calls {
			if call.sql == sqlDownloadSingle {
				t.Errorf("%s: download logged", c.name)
			}
		}
	}
}

// TestDownloadSingle checks a single file mints a download link with the file name, logs it and redirects to the path only.
func TestDownloadSingle(t *testing.T) {
	h := downloadFake(t, nil, nil, "IMG 1.jpg")
	res := downloadPost(t, "what=file&size=web&file=m1&set=ceremony")
	wantRedirect(t, res, "/-/pm/t-m1", false)
	signs := h.fnCalls(sdk.FnMediaSign)
	if len(signs) != 1 {
		t.Fatalf("sign calls = %d", len(signs))
	}
	raw := signs[0].raw
	if raw["size"] != "large" || raw["download"] != true || raw["filename"] != "IMG 1.jpg" || raw["ttl_s"] != float64(3600) {
		t.Errorf("sign args = %v", raw)
	}
	var logged []any
	for _, c := range h.calls {
		if c.sql == sqlDownloadSingle {
			logged = c.args
		}
	}
	if len(logged) != 4 || logged[0] != float64(5) || logged[1] != float64(9) || logged[2] != "m1" || logged[3] != "large" {
		t.Errorf("log args = %v", logged)
	}
	if h.count(sdk.FnMailSend) != 0 || len(h.fnCalls(sdk.FnMediaBundle)) != 0 {
		t.Error("unexpected calls")
	}
}

// TestDownloadFavouritesModeFile checks favourites mode asks the query for the visitor's list only.
func TestDownloadFavouritesModeFile(t *testing.T) {
	h := downloadFake(t, nil, map[string]any{"downloads": "favourites"}, "a.jpg")
	wantRedirect(t, downloadPost(t, "what=file&size=web&file=m1"), "/-/pm/t-m1", false)
	for _, c := range h.calls {
		if c.sql == sqlDownloadFile && (len(c.args) != 4 || c.args[3] != true) {
			t.Errorf("file query args = %v", c.args)
		}
	}
}

// TestDownloadAbsoluteLink checks an absolute minted URL is cut to its path and a foreign one is refused.
func TestDownloadAbsoluteLink(t *testing.T) {
	h := downloadFake(t, nil, nil, "a.jpg")
	h.signURL = "https://site.test/-/pm/t-"
	res := downloadPost(t, "what=file&size=web&file=m1")
	wantRedirect(t, res, "/-/pm/t-m1", false)
	if strings.Contains(res.Headers["Location"], "://") {
		t.Errorf("Location = %q", res.Headers["Location"])
	}
	h.signURL = "https://site.test/other/"
	wantDownloadView(t, downloadPost(t, "what=file&size=web&file=m1"), "download-error")
}

// TestDownloadSignError checks a host failure shows the error view without leaking its text.
func TestDownloadSignError(t *testing.T) {
	h := downloadFake(t, nil, nil, "a.jpg")
	h.signErr = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "secret detail"}
	res := downloadPost(t, "what=file&size=web&file=m1")
	wantDownloadView(t, res, "download-error")
	for _, l := range h.logs {
		if strings.Contains(l, "secret detail") || !strings.Contains(l, sdk.ErrRateLimited) {
			t.Errorf("log = %q", l)
		}
	}
}

// TestDownloadContextKept checks set and the open file come back on a refusal, and only when well formed.
func TestDownloadContextKept(t *testing.T) {
	downloadFake(t, nil, map[string]any{"downloads": "none"}, nil)
	res := downloadPost(t, url.Values{"what": {"file"}, "size": {"web"}, "file": {"m1"}, "set": {"ceremony"}, "photo": {"m1"}}.Encode())
	want := url.Values{"view": {"download-off"}, "set": {"ceremony"}, "photo": {"m1"}}
	wantRedirect(t, res, "/g/"+doorCode+"?"+want.Encode(), false)
	res = downloadPost(t, "what=file&size=web&file=m1&set=A%26b")
	wantDownloadView(t, res, "download-off")
}

// TestDownloadPIN checks full size asks the PIN, counts a wrong one, refunds a right one, and web never asks.
func TestDownloadPIN(t *testing.T) {
	orig := checkSecret
	t.Cleanup(func() { checkSecret = orig })
	checkSecret = func(stored, secret string) bool { return stored == "hash" && secret == "1234" }
	withPIN := map[string]any{"pin_hash": "hash"}
	const full = "what=file&size=full&file=m1"

	h := downloadFake(t, nil, withPIN, "a.jpg")
	wantDownloadView(t, downloadPost(t, full+"&pin=0000"), "download-wrong")
	reserve := h.fnCalls(sdk.FnDBQuery)
	var kinds []any
	for _, c := range reserve {
		if c.sql == sqlReserve {
			kinds = append(kinds, c.args[1])
		}
	}
	if len(kinds) != 1 || kinds[0] != "pin" {
		t.Errorf("reserve kinds = %v", kinds)
	}
	if h.count(sdk.FnMediaSign) != 0 {
		t.Error("link minted for a wrong PIN")
	}

	h = downloadFake(t, nil, withPIN, "a.jpg")
	wantDownloadView(t, downloadPost(t, full), "download-wrong") // missing PIN: not counted
	wantDownloadView(t, downloadPost(t, full+"&pin=12ab"), "download-wrong")
	for _, c := range h.calls {
		if c.sql == sqlReserve {
			t.Error("a malformed PIN was counted")
		}
	}

	h = downloadFake(t, nil, withPIN, "a.jpg")
	wantRedirect(t, downloadPost(t, full+"&pin=1234"), "/-/pm/t-m1", false)
	refunds := 0
	for _, c := range h.calls {
		if c.sql == sqlRefund {
			refunds++
		}
	}
	if refunds != 1 {
		t.Errorf("refunds = %d", refunds)
	}

	h = downloadFake(t, nil, withPIN, "a.jpg")
	wantRedirect(t, downloadPost(t, "what=file&size=web&file=m1"), "/-/pm/t-m1", false)
	for _, c := range h.calls {
		if c.sql == sqlReserve {
			t.Error("web size asked for the PIN")
		}
	}
}

// TestDownloadPINLocked checks a locked counter answers download-wait before any hash runs.
func TestDownloadPINLocked(t *testing.T) {
	orig := checkSecret
	t.Cleanup(func() { checkSecret = orig })
	ran := false
	checkSecret = func(string, string) bool { ran = true; return true }
	h := downloadFake(t, nil, map[string]any{"pin_hash": "hash"}, "a.jpg")
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlReserve {
			return `{"gallery":11,"visitor":1}`, nil
		}
		return inner(c)
	}
	wantDownloadView(t, downloadPost(t, "what=file&size=full&file=m1&pin=1234"), "download-wait")
	if ran || h.count(sdk.FnMediaSign) != 0 {
		t.Error("hash ran or link minted while locked")
	}
}

// TestDownloadRouteShape checks the code shape and the body cap are enforced before any host call.
func TestDownloadRouteShape(t *testing.T) {
	newFakeHost(t)
	res := publicPost(t, "/download/{code}", map[string]string{"code": "BAD"}, "what=file", nil, "")
	if res.Status != 404 {
		t.Errorf("bad code: %d", res.Status)
	}
	res = publicPost(t, "/download/{code}", map[string]string{"code": doorCode}, "what=file&x="+strings.Repeat("y", 5000), nil, "")
	if res.Status != 413 {
		t.Errorf("oversize: %d", res.Status)
	}
}

// bundleFake is a download fake that also answers the bundle queries: claim is
// the claim answer ("null" = limit reached), wait the seconds to wait, ids the id list.
func bundleFake(t *testing.T, dl map[string]any, claim string, wait int, ids []string) *fakeHost {
	t.Helper()
	h := downloadFake(t, nil, dl, nil)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlBundleClaim:
			return claim, nil
		case sqlBundleWait:
			return jsonString(wait), nil
		case sqlBundleIDs:
			return jsonString(ids), nil
		}
		return inner(c)
	}
	return h
}

// execArgs returns the args of the first statement equal to sql, or nil.
func execArgs(h *fakeHost, sql string) []any {
	for _, c := range h.calls {
		if c.sql == sql {
			return c.args
		}
	}
	return nil
}

func TestBundleName(t *testing.T) {
	cases := []struct {
		title string
		ask   bundleAsk
		want  string
	}{
		{"Smith Family", bundleAsk{kind: whatAll, web: true}, "Smith Family - All - Web"},
		{"Smith Family", bundleAsk{kind: whatFavourites}, "Smith Family - Favourites - Full size"},
		{"Day 1", bundleAsk{kind: whatSet, key: "ceremony", web: true}, "Day 1 - ceremony - Web"},
		{`A/B\C"D` + "\x07", bundleAsk{kind: whatAll}, "ABCD - All - Full size"},
		{" / ", bundleAsk{kind: whatAll}, "Gallery - All - Full size"},
	}
	for _, c := range cases {
		if got := bundleName(c.title, c.ask); got != c.want {
			t.Errorf("bundleName(%q) = %q, want %q", c.title, got, c.want)
		}
	}
	if got := bundleName(strings.Repeat("é", 400), bundleAsk{kind: whatAll}); len([]rune(got)) > 180 {
		t.Errorf("name has %d runes", len([]rune(got)))
	}
}

// TestDownloadBundleOne checks a one-part bundle: claim before mint, the ids, the name and the
// day-long link, the size stored on the claim, and a redirect to the path.
func TestDownloadBundleOne(t *testing.T) {
	h := bundleFake(t, map[string]any{"title": "Smith"}, `{"id":7}`, 0, []string{"m1", "m2"})
	h.bundle = func(map[string]any) (sdk.MediaBundle, error) {
		return sdk.MediaBundle{Parts: []sdk.MediaBundlePart{{URL: "https://site.test/-/pm/b9", Bytes: 1234}}}, nil
	}
	wantRedirect(t, downloadPost(t, "what=all&size=web"), "/-/pm/b9", false)
	bundles := h.fnCalls(sdk.FnMediaBundle)
	if len(bundles) != 1 {
		t.Fatalf("bundle calls = %d", len(bundles))
	}
	raw := bundles[0].raw
	ids, _ := raw["ids"].([]any)
	if len(ids) != 2 || raw["size"] != "large" || raw["name"] != "Smith - All - Web" || raw["ttl_s"] != float64(86400) {
		t.Errorf("bundle args = %v", raw)
	}
	claim := execArgs(h, sqlBundleClaim)
	if len(claim) != 7 || claim[0] != float64(5) || claim[1] != float64(9) || claim[2] != "all" || claim[3] != "" || claim[4] != "large" || claim[6] != float64(5) {
		t.Errorf("claim args = %v", claim)
	}
	if b := execArgs(h, sqlBundleBytes); len(b) != 2 || b[0] != float64(7) || b[1] != float64(1234) {
		t.Errorf("bytes args = %v", b)
	}
	if execArgs(h, sqlBundleUnclaim) != nil {
		t.Error("a delivered bundle was unclaimed")
	}
	claimAt, mintAt := -1, -1
	for i, c := range h.calls {
		if c.sql == sqlBundleClaim {
			claimAt = i
		}
		if c.fn == sdk.FnMediaBundle {
			mintAt = i
		}
	}
	if claimAt < 0 || claimAt > mintAt {
		t.Errorf("claim at %d, mint at %d", claimAt, mintAt)
	}
}

// TestDownloadBundleLimit checks a full day answers the wait in whole hours and mints nothing.
func TestDownloadBundleLimit(t *testing.T) {
	for secs, hours := range map[int]string{0: "1", 1: "1", 3600: "1", 3601: "2", 5400: "2", 86400: "24"} {
		h := bundleFake(t, nil, "null", secs, nil)
		wantDownloadView(t, downloadPost(t, "what=all&size=web"), "download-limit-"+hours)
		if h.count(sdk.FnMediaBundle) != 0 || execArgs(h, sqlBundleIDs) != nil {
			t.Errorf("%d s: minted or read ids after a refusal", secs)
		}
	}
}

// TestDownloadBundleParts checks several parts go to the parts view, with the set kept for a set bundle.
func TestDownloadBundleParts(t *testing.T) {
	h := bundleFake(t, nil, `{"id":7}`, 0, []string{"m1"})
	h.bundle = func(map[string]any) (sdk.MediaBundle, error) {
		return sdk.MediaBundle{Parts: []sdk.MediaBundlePart{{URL: "/-/pm/p1", Bytes: 10}, {URL: "/-/pm/p2", Bytes: 20}}}, nil
	}
	wantDownloadView(t, downloadPost(t, "what=all&size=web"), "download-parts-web-all")
	if b := execArgs(h, sqlBundleBytes); len(b) != 2 || b[1] != float64(30) {
		t.Errorf("bytes args = %v", b)
	}
	res := downloadPost(t, "what=set%3Aceremony&size=full")
	wantRedirect(t, res, "/g/"+doorCode+"?set=ceremony&view=download-parts-full-set", false)
	var claim []any
	for _, c := range h.calls {
		if c.sql == sqlBundleClaim {
			claim = c.args
		}
	}
	if claim[2] != "set" || claim[3] != "ceremony" || claim[4] != "original" {
		t.Errorf("set claim = %v", claim)
	}
	wantDownloadView(t, downloadPost(t, "what=favourites&size=web"), "download-parts-web-favourites")
}

// TestDownloadBundleFailures checks every failure after the claim removes it, and sizes that cannot work never claim.
func TestDownloadBundleFailures(t *testing.T) {
	over := make([]string, maxBundleIDs+1)
	for i := range over {
		over[i] = "m"
	}
	cases := []struct {
		name  string
		ids   []string
		bund  func(map[string]any) (sdk.MediaBundle, error)
		want  string
		claim bool
	}{
		{"mint error", []string{"m1"}, func(map[string]any) (sdk.MediaBundle, error) {
			return sdk.MediaBundle{}, &sdk.HostError{Code: sdk.ErrRateLimited, Message: "detail"}
		}, "download-error", true},
		{"no parts", []string{"m1"}, func(map[string]any) (sdk.MediaBundle, error) { return sdk.MediaBundle{}, nil }, "download-error", true},
		{"foreign link", []string{"m1"}, func(map[string]any) (sdk.MediaBundle, error) {
			return sdk.MediaBundle{Parts: []sdk.MediaBundlePart{{URL: "https://evil.test/x", Bytes: 1}}}, nil
		}, "download-error", true},
		{"no ids", nil, nil, "download-off", true},
		{"too many ids", over, nil, "download-off", true},
	}
	for _, c := range cases {
		h := bundleFake(t, nil, `{"id":7}`, 0, c.ids)
		h.bundle = c.bund
		wantRedirect(t, downloadPost(t, "what=set%3Aceremony&size=web"), "/g/"+doorCode+"?set=ceremony&view="+c.want, false)
		if u := execArgs(h, sqlBundleUnclaim); len(u) != 1 || u[0] != float64(7) {
			t.Errorf("%s: unclaim args = %v", c.name, u)
		}
		for _, l := range h.logs {
			if strings.Contains(l, "detail") {
				t.Errorf("%s: log %q holds host text", c.name, l)
			}
		}
	}
	pre := []struct {
		name string
		dl   map[string]any
		what string
	}{
		{"all over the cap", map[string]any{"total": maxBundleIDs + 1}, "all"},
		{"all of nothing", map[string]any{"total": 0}, "all"},
		{"empty list", map[string]any{"favourites": 0}, "favourites"},
		{"list over the cap", map[string]any{"favourites": maxBundleIDs + 1}, "favourites"},
	}
	for _, c := range pre {
		h := bundleFake(t, c.dl, `{"id":7}`, 0, []string{"m1"})
		wantDownloadView(t, downloadPost(t, "what="+c.what+"&size=web"), "download-off")
		if execArgs(h, sqlBundleClaim) != nil || h.count(sdk.FnMediaBundle) != 0 {
			t.Errorf("%s: claimed or minted", c.name)
		}
	}
}

// TestDownloadBundleFavouritesMode checks a favourites-mode bundle is the visitor's list and a PIN guards full size.
func TestDownloadBundleFavouritesMode(t *testing.T) {
	orig := checkSecret
	t.Cleanup(func() { checkSecret = orig })
	checkSecret = func(string, string) bool { return false }
	h := bundleFake(t, map[string]any{"downloads": "favourites", "pin_hash": "hash"}, `{"id":7}`, 0, []string{"m1"})
	wantDownloadView(t, downloadPost(t, "what=favourites&size=full&pin=1234"), "download-wrong")
	if execArgs(h, sqlBundleClaim) != nil {
		t.Error("claimed after a wrong PIN")
	}
	wantRedirect(t, downloadPost(t, "what=favourites&size=web"), "/-/pm/b1", false)
	if ids := execArgs(h, sqlBundleIDs); len(ids) != 4 || ids[1] != "favourites" || ids[2] != float64(9) {
		t.Errorf("id query args = %v", ids)
	}
}

// TestDownloadSingleFilename checks the stored name is stripped of what media.sign refuses, and an empty result falls back.
func TestDownloadSingleFilename(t *testing.T) {
	for stored, want := range map[string]string{
		"a/b\\c\"d\r\n.jpg": "abcd.jpg",
		"/\r\n":             "File",
	} {
		h := downloadFake(t, nil, nil, stored)
		wantRedirect(t, downloadPost(t, "what=file&size=web&file=m1&set=ceremony"), "/-/pm/t-m1", false)
		if got := h.fnCalls(sdk.FnMediaSign)[0].raw["filename"]; got != want {
			t.Errorf("filename for %q = %q, want %q", stored, got, want)
		}
	}
}
