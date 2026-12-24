package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const doorCode = "abc1234567"

// doorFake sets up a fake host with one gallery and counts hash runs.
type doorFake struct {
	*fakeHost
	gallery  map[string]any // null when nil
	reserve  string         // answer of the reserve statement
	hashRuns int
}

func newDoorFake(t *testing.T, access string) *doorFake {
	t.Helper()
	hash, err := hashSecret("right horse")
	if err != nil {
		t.Fatal(err)
	}
	d := &doorFake{fakeHost: newFakeHost(t), reserve: `{"gallery":1,"visitor":1}`}
	d.gallery = map[string]any{"id": 7, "access": access, "password_hash": hash, "closes_on": nil, "closed": false}
	d.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM cg_galleries g WHERE g.code"):
			if d.gallery == nil {
				return "null", nil
			}
			b, _ := json.Marshal(d.gallery)
			return string(b), nil
		case strings.Contains(c.sql, "INSERT INTO cg_door_fails"):
			return d.reserve, nil
		}
		return "null", nil
	}
	orig := checkSecret
	t.Cleanup(func() { checkSecret = orig })
	checkSecret = func(stored, secret string) bool { d.hashRuns++; return verifySecret(stored, secret) }
	return d
}

func (d *doorFake) post(body string) sdk.HTTPResponse {
	d.t.Helper()
	return publicPost(d.t, "/door/{code}", map[string]string{"code": doorCode}, body, nil, "addr-1")
}

// wantRedirect checks a 303 to loc and whether a cookie was set.
func wantRedirect(t *testing.T, res sdk.HTTPResponse, loc string, cookie bool) {
	t.Helper()
	if res.Status != http.StatusSeeOther || res.Headers["Location"] != loc {
		t.Fatalf("answer = %d %q, want 303 %q", res.Status, res.Headers["Location"], loc)
	}
	if got := len(res.SetCookies) == 1; got != cookie {
		t.Fatalf("cookies = %+v, want cookie %v", res.SetCookies, cookie)
	}
	if cookie {
		c := res.SetCookies[0]
		if c.Name != "s" || !tokenShape.MatchString(c.Value) || c.MaxAge <= 0 || c.MaxAge > 30*24*3600 {
			t.Errorf("cookie = %+v", c)
		}
	}
}

// TestDoorModes checks right and wrong answers of every access mode.
func TestDoorModes(t *testing.T) {
	cases := []struct {
		access, body, loc string
		cookie            bool
	}{
		{"password", "password=right+horse", "/g/" + doorCode, true},
		{"password", "password=wrong", "/g/" + doorCode + "?view=wrong", false},
		{"password", "", "/g/" + doorCode + "?view=wrong", false},
		{"email", "email=Me%40Example.com", "/g/" + doorCode, true},
		{"email", "email=nope", "/g/" + doorCode + "?view=wrong", false},
		{"both", "email=me%40example.com&password=right+horse", "/g/" + doorCode, true},
		{"both", "email=me%40example.com&password=wrong", "/g/" + doorCode + "?view=wrong", false},
		{"both", "email=nope&password=right+horse", "/g/" + doorCode + "?view=wrong", false},
		{"both", "password=right+horse", "/g/" + doorCode + "?view=wrong", false},
	}
	for _, c := range cases {
		d := newDoorFake(t, c.access)
		res := d.post(c.body)
		wantRedirect(t, res, c.loc, c.cookie)
		if c.cookie {
			var ups []call
			for _, c := range d.fnCalls(sdk.FnDBExec) {
				if strings.Contains(c.sql, "INTO cg_sessions") {
					ups = append(ups, c)
				}
			}
			if len(ups) != 1 {
				t.Fatalf("%s: exec calls = %+v", c.access, ups)
			}
			wantEmail := ""
			if c.access != "password" {
				wantEmail = "me@example.com"
			}
			if ups[0].args[2] != wantEmail || ups[0].args[0] != tokenHash(res.SetCookies[0].Value) {
				t.Errorf("%s: session args = %v", c.access, ups[0].args)
			}
		}
	}
}

// TestDoorMintsFreshToken checks a well-formed incoming cookie is never reused as the session token (session fixation).
func TestDoorMintsFreshToken(t *testing.T) {
	d := newDoorFake(t, "password")
	tok := tokenHash("existing")
	res := publicPost(t, "/door/{code}", map[string]string{"code": doorCode}, "password=right+horse", map[string]string{"s": tok}, "")
	if len(res.SetCookies) != 1 || !tokenShape.MatchString(res.SetCookies[0].Value) || res.SetCookies[0].Value == tok {
		t.Fatalf("cookies = %+v, want a fresh token other than %s", res.SetCookies, tok)
	}
	for _, c := range d.fnCalls(sdk.FnDBExec) {
		if len(c.args) > 0 && c.args[0] == tokenHash(tok) {
			t.Error("the planted token was stored as a session")
		}
	}
	// An empty address key means the gallery counter only.
	if got := d.fnCalls(sdk.FnDBQuery)[1].args[2]; got != "" {
		t.Errorf("scope = %v", got)
	}
}

// TestDoorLinkClosedUnknown checks link, closed and unknown galleries answer without cookie or hash.
func TestDoorLinkClosedUnknown(t *testing.T) {
	d := newDoorFake(t, "link")
	wantRedirect(t, d.post("password=right+horse"), "/g/"+doorCode, false)
	d = newDoorFake(t, "password")
	d.gallery["closed"] = true
	wantRedirect(t, d.post("password=right+horse"), "/g/"+doorCode, false)
	d = newDoorFake(t, "password")
	d.gallery = nil
	wantRedirect(t, d.post("password=right+horse"), "/g/"+doorCode, false)
	if d.hashRuns != 0 {
		t.Errorf("hash runs = %d", d.hashRuns)
	}
}

// TestDoorLockedSkipsHash checks a refused reservation answers view=wait, even for the right password, and runs no hash.
func TestDoorLockedSkipsHash(t *testing.T) {
	for _, reserve := range []string{`{"gallery":11,"visitor":1}`, `{"gallery":0,"visitor":6}`} {
		d := newDoorFake(t, "password")
		d.reserve = reserve
		wantRedirect(t, d.post("password=right+horse"), "/g/"+doorCode+"?view=wait", false)
		if d.hashRuns != 0 {
			t.Errorf("%s: hash ran %d times", reserve, d.hashRuns)
		}
	}
}

// TestDoorRefundsRightAnswer checks a right password gives its slot back and a wrong one does not.
func TestDoorRefundsRightAnswer(t *testing.T) {
	refunds := func(body string) int {
		d := newDoorFake(t, "password")
		d.post(body)
		n := 0
		for _, c := range d.fnCalls(sdk.FnDBExec) {
			if strings.Contains(c.sql, "greatest(fails - 1, 0)") {
				n++
			}
		}
		return n
	}
	if refunds("password=right+horse") != 1 || refunds("password=wrong") != 0 {
		t.Error("refund only after a right answer")
	}
}

// TestDoorBadRequests checks a bad code makes no host call and bad forms answer plain statuses.
func TestDoorBadRequests(t *testing.T) {
	h := newFakeHost(t)
	for _, code := range []string{"", "short", "ABC1234567", "abc12345678", "abc123456!"} {
		res := publicPost(t, "/door/{code}", map[string]string{"code": code}, "password=x", nil, "")
		if res.Status != http.StatusNotFound {
			t.Errorf("code %q: status %d", code, res.Status)
		}
	}
	res, _ := serve(sdk.HTTPRequest{Method: "POST", Pattern: "/door/{code}", PathValues: map[string]string{"code": doorCode}, Body: "a=1",
		Headers: map[string]string{"content-type": "application/json"}})
	if res.Status != http.StatusUnsupportedMediaType {
		t.Errorf("json body: %d", res.Status)
	}
	h.noCalls()
}

// TestDoorHostErrorsNeverSetCookie checks a database failure answers a plain redirect.
func TestDoorHostErrorsNeverSetCookie(t *testing.T) {
	d := newDoorFake(t, "email")
	d.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM cg_galleries g WHERE g.code") {
			b, _ := json.Marshal(d.gallery)
			return string(b), nil
		}
		return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
	}
	res := d.post("email=me%40example.com")
	wantRedirect(t, res, "/g/"+doorCode, false)
	if res.Body != "" {
		t.Errorf("body = %q", res.Body)
	}
}

// TestDoorCookieOutlivesClosingDate checks the cookie lasts the full session TTL even when the gallery closes
// tomorrow, so an extend keeps the visitor's session; the row's expiry alone ends it.
func TestDoorCookieOutlivesClosingDate(t *testing.T) {
	d := newDoorFake(t, "password")
	d.gallery["closes_on"] = now().UTC().Add(24 * time.Hour).Format("2006-01-02")
	res := d.post("password=right+horse")
	if len(res.SetCookies) != 1 || res.SetCookies[0].MaxAge != int(sessionTTL/time.Second) {
		t.Errorf("cookies = %+v, want MaxAge %d", res.SetCookies, int(sessionTTL/time.Second))
	}
}
