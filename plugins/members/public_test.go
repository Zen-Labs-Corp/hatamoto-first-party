package main

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// site is a fake host with the member model, a site address and settings.
func site(t *testing.T) (*fakeHost, *model) {
	t.Helper()
	h := newFakeHost(t)
	m := h.useModel()
	withSite(h)
	useClock(t, t0)
	// By default the site sells a plan; useTiers or a test overrides it.
	if h.db[sqlListTiers] == nil {
		amt := int64(500)
		h.db[sqlListTiers] = func([]any) (string, int64, error) {
			return mustJSON([]tier{{ID: 1, Slug: "pro", Name: "Pro", Monthly: &amt}}), 0, nil
		}
	}
	return h, m
}

func formReq(pattern string, vals url.Values, cookies map[string]string) sdk.HTTPRequest {
	return sdk.HTTPRequest{
		Method: "POST", Pattern: pattern, Cookies: cookies, Body: vals.Encode(),
		Headers: map[string]string{"content-type": "application/x-www-form-urlencoded"},
	}
}

func do(r sdk.HTTPRequest) sdk.HTTPResponse {
	res, err := serve(r)
	if err != nil {
		panic(err)
	}
	return res
}

func post(pattern string, vals url.Values, cookies map[string]string) sdk.HTTPResponse {
	return do(formReq(pattern, vals, cookies))
}

func loc(res sdk.HTTPResponse) string { return res.Headers["Location"] }

// sentCookieOf is the one nonce cookie every sent-page answer carries.
func sentCookieOf(t *testing.T, res sdk.HTTPResponse) sdk.SetCookie {
	t.Helper()
	if len(res.SetCookies) != 1 {
		t.Fatalf("cookies %+v, want exactly the sent cookie", res.SetCookies)
	}
	c := res.SetCookies[0]
	if c.Name != "sent" || c.MaxAge != 900 || c.Path != "/signin" || !validTokenShape(c.Value) {
		t.Fatalf("sent cookie %+v", c)
	}
	return c
}

var tokenInMail = regexp.MustCompile(`verify\?t=([A-Za-z0-9_-]{43})`)

// lastToken returns the token of the newest mail.
func lastToken(t *testing.T, h *fakeHost) string {
	t.Helper()
	if len(h.mails) == 0 {
		t.Fatal("no mail sent")
	}
	mm := tokenInMail.FindStringSubmatch(h.mails[len(h.mails)-1]["text"].(string))
	if mm == nil {
		t.Fatalf("no verify link in %q", h.mails[len(h.mails)-1]["text"])
	}
	return mm[1]
}

func TestSignupConfirmSignIn(t *testing.T) {
	h, m := site(t)
	res := post("/signup", url.Values{"email": {"Ada@Example.com"}, "source": {"/posts/a"}, "page": {"/posts/a"}}, nil)
	if res.Status != 303 || loc(res) != "/signin?sent=join" {
		t.Fatalf("signup: %d %q", res.Status, loc(res))
	}
	if len(m.members) != 1 || m.members[0].Email != "ada@example.com" || m.members[0].Status != "pending" || m.members[0].Source != "/posts/a" {
		t.Fatalf("members %+v", m.members)
	}
	if len(m.consents) != 1 {
		t.Fatalf("consents %+v", m.consents)
	}
	c := m.consents[0]
	if c.TextVersion != "signup-v1" || c.Page != "/posts/a" || c.How != "form" || c.Confirmed || c.Kind != "signup" || !c.Created.Equal(t0) {
		t.Fatalf("consent %+v", c)
	}
	if len(h.mails) != 1 || h.mails[0]["to"].([]any)[0] != "ada@example.com" || h.mails[0]["subject"] != "Confirm your email" {
		t.Fatalf("mails %v", h.mails)
	}
	raw := lastToken(t, h)
	if len(m.tokens) != 1 || m.tokens[0].Hash == raw || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(m.tokens[0].Hash) {
		t.Fatalf("token row %+v", m.tokens)
	}
	for _, c := range h.dbCalls() {
		for _, a := range c.args {
			if a == raw {
				t.Fatalf("raw token reached the database: %v", c.args)
			}
		}
	}

	res = do(sdk.HTTPRequest{Method: "GET", Pattern: "/verify", Query: map[string][]string{"t": {raw}}})
	if res.Status != 303 || loc(res) != "/signin?t="+raw {
		t.Fatalf("GET verify: %d %q", res.Status, loc(res))
	}
	res = post("/verify", url.Values{"t": {raw}}, nil)
	if res.Status != 303 || loc(res) != "/welcome?from=%2Fposts%2Fa" {
		t.Fatalf("POST verify: %d %q", res.Status, loc(res))
	}
	if len(res.SetCookies) != 1 || res.SetCookies[0].Name != "s" || res.SetCookies[0].MaxAge != 2592000 || res.SetCookies[0].Value == "" {
		t.Fatalf("cookies %+v", res.SetCookies)
	}
	if m.members[0].Status != "active" || !m.consents[0].Confirmed || m.consents[0].ConfirmedAt == nil {
		t.Fatalf("not confirmed: %+v %+v", m.members[0], m.consents[0])
	}
	sess, _ := sessionStatus(res.SetCookies[0].Value)
	if sess == nil || sess.Status != "active" {
		t.Fatalf("session %+v", sess)
	}
	kinds := []string{}
	for _, e := range m.events {
		kinds = append(kinds, e.Kind)
	}
	if strings.Join(kinds, ",") != "signup,confirmed,signin" {
		t.Fatalf("events %v", kinds)
	}
}

func TestVerifyGetDoesNotConsume(t *testing.T) {
	h, m := site(t)
	post("/signup", url.Values{"email": {"ada@example.com"}}, nil)
	raw := lastToken(t, h)
	before := len(h.calls)
	for i := 0; i < 3; i++ {
		for _, method := range []string{"GET", "HEAD"} {
			res := do(sdk.HTTPRequest{Method: method, Pattern: "/verify", Query: map[string][]string{"t": {raw}}})
			if res.Status != 303 || loc(res) != "/signin?t="+raw || len(res.SetCookies) != 0 {
				t.Fatalf("%s verify: %d %q %v", method, res.Status, loc(res), res.SetCookies)
			}
		}
	}
	// The sign-in gate reads the settings; nothing else may be called.
	for _, c := range h.calls[before:] {
		if c.fn != sdk.FnSettingsGet {
			t.Fatalf("GET /verify made host calls: %v", h.calls[before:])
		}
	}
	if m.tokens[0].Used != nil {
		t.Fatal("GET consumed the token")
	}
	if res := post("/verify", url.Values{"t": {raw}}, nil); loc(res) != "/welcome" {
		t.Fatalf("POST verify after GETs: %q", loc(res))
	}
	for _, bad := range []string{"//evil.example", strings.Repeat("a", 44), strings.Repeat("a", 42), "", strings.Repeat("a", 42) + "/", "https://evil.example"} {
		res := do(sdk.HTTPRequest{Method: "GET", Pattern: "/verify", Query: map[string][]string{"t": {bad}}})
		if loc(res) != "/signin?e=link" {
			t.Errorf("t=%q -> %q", bad, loc(res))
		}
	}
	if res := do(sdk.HTTPRequest{Method: "GET", Pattern: "/verify"}); loc(res) != "/signin?e=link" {
		t.Errorf("no t -> %q", loc(res))
	}
}

func TestTokenSingleUse(t *testing.T) {
	h, _ := site(t)
	post("/signup", url.Values{"email": {"ada@example.com"}}, nil)
	raw := lastToken(t, h)
	if res := post("/verify", url.Values{"t": {raw}}, nil); loc(res) != "/welcome" {
		t.Fatalf("first use: %q", loc(res))
	}
	res := post("/verify", url.Values{"t": {raw}}, nil)
	if res.Status != 303 || loc(res) != "/signin?e=link" || len(res.SetCookies) != 0 {
		t.Fatalf("second use: %d %q %v", res.Status, loc(res), res.SetCookies)
	}
}

func TestTokenExpires15Min(t *testing.T) {
	h, _ := site(t)
	clock := useClock(t, t0)
	post("/signup", url.Values{"email": {"ada@example.com"}}, nil)
	raw := lastToken(t, h)
	*clock = t0.Add(16 * time.Minute)
	res := post("/verify", url.Values{"t": {raw}}, nil)
	if loc(res) != "/signin?e=link" || len(res.SetCookies) != 0 {
		t.Fatalf("%q %v", loc(res), res.SetCookies)
	}
}

func TestSignInDoesNotRevealAddress(t *testing.T) {
	h, m := site(t)
	m.members = append(m.members, &memberRow{ID: 1, Email: "known@example.com", Status: "active"})
	m.nextID = 1
	known := post("/signin", url.Values{"email": {"known@example.com"}, "from": {"/posts/a"}}, nil)
	if len(h.mails) != 1 || h.mails[0]["subject"] != "Your sign-in link" {
		t.Fatalf("known address got %v", h.mails)
	}
	for _, in := range []string{"unknown@example.com", "not an address", ""} {
		unknown := post("/signin", url.Values{"email": {in}, "from": {"/posts/a"}}, nil)
		if c := sentCookieOf(t, unknown); c.Value == sentCookieOf(t, known).Value {
			t.Fatalf("%q reused a nonce", in)
		}
		if unknown.Status != known.Status || loc(unknown) != loc(known) ||
			len(unknown.Headers) != len(known.Headers) || unknown.Body != known.Body {
			t.Fatalf("%q answered %+v, known answered %+v", in, unknown, known)
		}
	}
	if loc(known) != "/signin?sent=1&from=%2Fposts%2Fa" || len(h.mails) != 1 {
		t.Fatalf("location %q, %d mails", loc(known), len(h.mails))
	}
	// A pending address gets the confirm link.
	m.members = append(m.members, &memberRow{ID: 2, Email: "wait@example.com", Status: "pending"})
	post("/signin", url.Values{"email": {"wait@example.com"}}, nil)
	if len(h.mails) != 2 || h.mails[1]["subject"] != "Confirm your email" {
		t.Fatalf("pending address got %v", h.mails[1:])
	}
	// An unsubscribed one gets nothing.
	m.members = append(m.members, &memberRow{ID: 3, Email: "gone@example.com", Status: "unsubscribed"})
	post("/signin", url.Values{"email": {"gone@example.com"}}, nil)
	if len(h.mails) != 2 {
		t.Fatalf("unsubscribed address got mail: %v", h.mails[2:])
	}
}

// A sent-page answer remembers a valid address for 15 minutes under the hash of
// the nonce, and the page shows it back; nothing else does.
func TestSigninSentRemembersAddress(t *testing.T) {
	h, _ := site(t)
	res := post("/signin", url.Values{"email": {"Known@Example.com"}}, nil)
	nonce := sentCookieOf(t, res).Value
	key := sentKey(nonce)
	if h.kv[key] != "known@example.com" || h.kvTTL[key] != 900 {
		t.Fatalf("kv %v ttl %v", h.kv, h.kvTTL)
	}
	if strings.Contains(loc(res), "known") || strings.Contains(nonce, "known") || strings.Contains(key, nonce) {
		t.Fatalf("address or nonce leaked: %q %q %q", loc(res), nonce, key)
	}
	cookies := map[string]string{"sent": nonce}
	out, _ := pageFilter(pageAt("/signin", map[string]string{"sent": "1"}, cookies))
	html := renderSection(t, "members_signin", blockOf(t, out, "members_signin").Content)
	for _, want := range []string{"<strong>known@example.com</strong>", "Look in spam", `<a href="/signin">send it again</a>`} {
		if !strings.Contains(html, want) {
			t.Errorf("sent page lacks %q:\n%s", want, html)
		}
	}
	// The join state names it too.
	jres := post("/signin", url.Values{"email": {"new@example.com"}, "join": {"1"}}, nil)
	out, _ = pageFilter(pageAt("/signin", map[string]string{"sent": "join"}, map[string]string{"sent": sentCookieOf(t, jres).Value}))
	html = renderSection(t, "members_signin", blockOf(t, out, "members_signin").Content)
	if !strings.Contains(html, "<strong>new@example.com</strong>") || !strings.Contains(html, `<a href="/signin?join=1">send it again</a>`) {
		t.Errorf("joined page:\n%s", html)
	}
	// The signup form remembers it as well.
	sres := post("/signup", url.Values{"email": {"third@example.com"}}, nil)
	if h.kv[sentKey(sentCookieOf(t, sres).Value)] != "third@example.com" {
		t.Errorf("signup did not remember the address: %v", h.kv)
	}
	// An invalid address gets the cookie and no record.
	before := len(h.kv)
	bad := post("/signin", url.Values{"email": {"nope"}}, nil)
	badNonce := sentCookieOf(t, bad).Value
	if len(h.kv) != before {
		t.Fatalf("invalid address stored: %v", h.kv)
	}
	out, _ = pageFilter(pageAt("/signin", map[string]string{"sent": "1"}, map[string]string{"sent": badNonce}))
	if html := renderSection(t, "members_signin", blockOf(t, out, "members_signin").Content); !strings.Contains(html, "If the address is right") || strings.Contains(html, "<strong>") {
		t.Errorf("generic copy expected:\n%s", html)
	}
	// Expired record: generic copy.
	delete(h.kv, key)
	out, _ = pageFilter(pageAt("/signin", map[string]string{"sent": "1"}, cookies))
	if html := renderSection(t, "members_signin", blockOf(t, out, "members_signin").Content); strings.Contains(html, "known@example.com") || !strings.Contains(html, "If the address is right") {
		t.Errorf("expired record shows the address:\n%s", html)
	}
	// A malformed nonce is not looked up.
	calls := len(h.calls)
	out, _ = pageFilter(pageAt("/signin", map[string]string{"sent": "1"}, map[string]string{"sent": "not-a-token"}))
	if b := blockOf(t, out, "members_signin"); b.Content["sent_to"] != nil {
		t.Fatalf("content %v", b.Content)
	}
	for _, c := range h.calls[calls:] {
		if c.fn == sdk.FnKVGet {
			t.Fatal("kv read for a malformed nonce")
		}
	}
	// A stored value that is not an address is never shown.
	evil := newToken()
	h.kv[sentKey(evil)] = `x"<b>@example.com`
	out, _ = pageFilter(pageAt("/signin", map[string]string{"sent": "1"}, map[string]string{"sent": evil}))
	if html := renderSection(t, "members_signin", blockOf(t, out, "members_signin").Content); strings.Contains(html, "<b>") {
		t.Errorf("raw markup rendered:\n%s", html)
	}
}

// The join=1 twin of TestSignInDoesNotRevealAddress: the Join free form answers
// alike for a known, an unknown and an invalid address.
func TestJoinDoesNotRevealAddress(t *testing.T) {
	h, m := site(t)
	m.members = append(m.members, &memberRow{ID: 1, Email: "known@example.com", Status: "active"})
	m.nextID = 1
	join := func(email string) sdk.HTTPResponse {
		return post("/signin", url.Values{"email": {email}, "from": {"/posts/a"}, "join": {"1"}}, nil)
	}
	known := join("known@example.com")
	if len(h.mails) != 1 || h.mails[0]["subject"] != "Your sign-in link" {
		t.Fatalf("known address got %v", h.mails)
	}
	for _, in := range []string{"unknown@example.com", "not an address", ""} {
		got := join(in)
		sentCookieOf(t, got)
		if got.Status != known.Status || loc(got) != loc(known) ||
			len(got.Headers) != len(known.Headers) || got.Body != known.Body {
			t.Fatalf("%q answered %+v, known answered %+v", in, got, known)
		}
	}
	if loc(known) != "/signin?sent=join&from=%2Fposts%2Fa" {
		t.Fatalf("location %q", loc(known))
	}
}

// Join free creates a pending member with an unconfirmed signup consent and the
// confirm mail; the link activates it, confirms the consent and lands on the
// welcome page with the default list ticked.
func TestJoinFreeCreatesPendingMember(t *testing.T) {
	h, m := listsSite(t)
	res := post("/signin", url.Values{"email": {"New@Example.com"}, "from": {"/posts/a"}, "join": {"1"}}, nil)
	if res.Status != 303 || loc(res) != "/signin?sent=join&from=%2Fposts%2Fa" {
		t.Fatalf("join: %d %q", res.Status, loc(res))
	}
	if len(m.members) != 1 || m.members[0].Email != "new@example.com" || m.members[0].Status != "pending" {
		t.Fatalf("members %+v", m.members)
	}
	if len(m.consents) != 1 || m.consents[0].Kind != "signup" || m.consents[0].Confirmed || m.consents[0].Page != "/signin" {
		t.Fatalf("consents %+v", m.consents)
	}
	if len(h.mails) != 1 || h.mails[0]["subject"] != "Confirm your email" {
		t.Fatalf("mails %v", h.mails)
	}
	res = post("/verify", url.Values{"t": {lastToken(t, h)}}, nil)
	if m.members[0].Status != "active" || !m.consents[0].Confirmed || !strings.HasPrefix(loc(res), "/welcome") {
		t.Fatalf("verify: status %s consent %+v loc %q", m.members[0].Status, m.consents[0], loc(res))
	}
	if got := onLists(m, m.members[0].ID); got != "newsletter" {
		t.Fatalf("joined member on lists %q, want newsletter", got)
	}
}

// Plain /signin never creates a member (ISC-A-1), join or not for a known one.
func TestPlainSignInCreatesNoMember(t *testing.T) {
	h, m := site(t)
	post("/signin", url.Values{"email": {"new@example.com"}}, nil)
	if len(m.members) != 0 || len(h.mails) != 0 {
		t.Fatalf("members %d mails %d", len(m.members), len(h.mails))
	}
}

func TestSignupExistingMember(t *testing.T) {
	h, m := site(t)
	m.members = append(m.members, &memberRow{ID: 1, Email: "known@example.com", Status: "active"})
	m.nextID = 1
	res := post("/signup", url.Values{"email": {"known@example.com"}}, nil)
	if loc(res) != "/signin?sent=join" || len(m.members) != 1 || len(m.consents) != 0 {
		t.Fatalf("%q members %d consents %d", loc(res), len(m.members), len(m.consents))
	}
	if len(h.mails) != 1 || h.mails[0]["subject"] != "Your sign-in link" {
		t.Fatalf("mails %v", h.mails)
	}
	if res := post("/signup", url.Values{"email": {"nope"}}, nil); loc(res) != "/signin?e=email" {
		t.Fatalf("bad address: %q", loc(res))
	}
}

func TestDoubleOptInOff(t *testing.T) {
	h, m := site(t)
	h.settings = `{"double_opt_in":false}`
	res := post("/signup", url.Values{"email": {"ada@example.com"}, "page": {"/"}}, nil)
	if loc(res) != "/signin?sent=join" {
		t.Fatalf("%q", loc(res))
	}
	if len(m.members) != 1 || m.members[0].Status != "active" || m.members[0].Confirmed == nil {
		t.Fatalf("members %+v", m.members)
	}
	if len(m.consents) != 1 || m.consents[0].How != "form" || m.consents[0].Confirmed {
		t.Fatalf("consents %+v", m.consents)
	}
	if len(h.mails) != 1 || h.mails[0]["subject"] != "Your sign-in link" || len(m.tokens) != 1 || m.tokens[0].Purpose != "signin" {
		t.Fatalf("mails %v tokens %v", h.mails, m.tokens)
	}
}

func TestSignupRefLabel(t *testing.T) {
	cases := []struct {
		cookie map[string]string
		want   string
	}{
		{map[string]string{"ref": "social"}, "social"},
		{map[string]string{"ref": "https://x.example/"}, "other"},
		{map[string]string{"ref": "/posts/a"}, "other"},
		{map[string]string{"ref": "Search"}, "other"},
		{nil, "other"},
	}
	for _, c := range cases {
		h, m := site(t)
		res := post("/signup", url.Values{"email": {"ada@example.com"}}, c.cookie)
		if len(m.events) == 0 || m.events[0].Kind != "signup" || m.events[0].Ref != c.want {
			t.Errorf("cookie %v: events %+v, want ref %q", c.cookie, m.events, c.want)
		}
		raw := lastToken(t, h)
		responses := []sdk.HTTPResponse{res,
			post("/signin", url.Values{"email": {"ada@example.com"}}, c.cookie),
			do(sdk.HTTPRequest{Method: "GET", Pattern: "/verify", Query: map[string][]string{"t": {raw}}}),
			post("/verify", url.Values{"t": {raw}}, c.cookie),
			post("/signout", url.Values{}, c.cookie),
		}
		for _, r := range responses {
			for _, ck := range r.SetCookies {
				if ck.Name == "ref" {
					t.Errorf("a route set the ref cookie: %+v", ck)
				}
			}
		}
	}
}

func TestFormGuards(t *testing.T) {
	h, m := site(t)
	for _, pattern := range []string{"/signup", "/signin", "/verify", "/signout"} {
		r := formReq(pattern, url.Values{"email": {"ada@example.com"}}, nil)
		r.Headers["content-type"] = "application/json"
		if res := do(r); res.Status != 415 {
			t.Errorf("%s json: %d", pattern, res.Status)
		}
		r = formReq(pattern, url.Values{"email": {"ada@example.com"}}, nil)
		r.Body = "email=" + strings.Repeat("a", 8200)
		if res := do(r); res.Status != 413 {
			t.Errorf("%s big: %d", pattern, res.Status)
		}
		r = formReq(pattern, url.Values{"email": {"ada@example.com"}}, nil)
		r.BodyB64 = "YQ=="
		if res := do(r); res.Status != 400 {
			t.Errorf("%s b64: %d", pattern, res.Status)
		}
	}
	if len(m.members) != 0 || len(h.dbCalls()) != 0 {
		t.Fatalf("a refused form reached the database: %v", h.dbCalls())
	}
	// A charset parameter on the content type is fine.
	r := formReq("/signin", url.Values{"email": {"x@example.com"}}, nil)
	r.Headers["content-type"] = "application/x-www-form-urlencoded; charset=UTF-8"
	if res := do(r); res.Status != 303 {
		t.Errorf("charset: %d", res.Status)
	}

	// An open-redirect "from" never reaches a Location.
	m.members = append(m.members, &memberRow{ID: 1, Email: "known@example.com", Status: "active"})
	for _, from := range []string{"//evil.example", "https://evil.example/", `/\evil.example`, "javascript:alert(1)"} {
		post("/signin", url.Values{"email": {"known@example.com"}, "from": {from}}, nil)
		raw := lastToken(t, h)
		res := post("/verify", url.Values{"t": {raw}}, nil)
		if loc(res) != "/welcome" {
			t.Errorf("from %q -> %q", from, loc(res))
		}
	}
	// The hourly limit is five mails per address.
	useClock(t, t0.Add(2*time.Hour))
	post("/signin", url.Values{"email": {"known@example.com"}, "from": {"/posts/a b"}}, nil)
	post("/signin", url.Values{"email": {"known@example.com"}, "from": {"/posts/a?x=1&y=2"}}, nil)
	res := post("/verify", url.Values{"t": {lastToken(t, h)}}, nil)
	if loc(res) != "/welcome?from=%2Fposts%2Fa%3Fx%3D1%26y%3D2" {
		t.Errorf("good from -> %q", loc(res))
	}
}

func TestSignout(t *testing.T) {
	h, m := site(t)
	post("/signup", url.Values{"email": {"ada@example.com"}}, nil)
	res := post("/verify", url.Values{"t": {lastToken(t, h)}}, nil)
	cookie := map[string]string{"s": res.SetCookies[0].Value}
	if res := post("/signout", url.Values{"csrf": {"wrong"}}, cookie); res.Status != 403 || len(m.sessions) != 1 {
		t.Fatalf("wrong csrf: %d, %d sessions", res.Status, len(m.sessions))
	}
	res = post("/signout", url.Values{"csrf": {m.sessions[0].CSRF}}, cookie)
	if res.Status != 303 || loc(res) != "/" || len(m.sessions) != 0 || len(res.SetCookies) != 1 || res.SetCookies[0].Value != "" {
		t.Fatalf("signout: %d %q %+v, %d sessions", res.Status, loc(res), res.SetCookies, len(m.sessions))
	}
	// Without a session it just goes home.
	if res := post("/signout", url.Values{}, nil); res.Status != 303 || loc(res) != "/" {
		t.Fatalf("no session: %d %q", res.Status, loc(res))
	}
}

func TestNoSecretsInLogs(t *testing.T) {
	h, m := site(t)
	h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "cannot reach ada@example.com"}
	post("/signup", url.Values{"email": {"ada@example.com"}}, nil)
	post("/signin", url.Values{"email": {"ada@example.com"}}, nil)
	if len(h.logs) == 0 {
		t.Fatal("a failed mail logged nothing")
	}
	var secrets []string
	for _, tk := range m.tokens {
		secrets = append(secrets, tk.Hash)
	}
	assertNoSecrets(t, h.logs, secrets...)
	tokenShaped := regexp.MustCompile(`[A-Za-z0-9_-]{40,}`)
	for _, line := range h.logs {
		if tokenShaped.MatchString(line) {
			t.Errorf("log line looks like it holds a token: %q", line)
		}
	}
	// A failed kv write stays quiet about the address too, and the answer is unchanged.
	h.hostErr[sdk.FnKVSet] = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "cannot store ada@example.com"}
	if res := post("/signin", url.Values{"email": {"ada@example.com"}}, nil); loc(res) != "/signin?sent=1" {
		t.Fatalf("kv failure answered %q", loc(res))
	}
	delete(h.hostErr, sdk.FnKVSet)
	assertNoSecrets(t, h.logs)
	// A database failure also stays quiet about the address.
	h.hostErr[sdk.FnDBExec] = &sdk.HostError{Code: sdk.ErrInternal, Message: "duplicate key ada@example.com"}
	h.hostErr[sdk.FnDBQuery] = &sdk.HostError{Code: sdk.ErrInternal, Message: "duplicate key ada@example.com"}
	res := post("/signup", url.Values{"email": {"bob@example.com"}}, nil)
	if loc(res) != "/signin?sent=join" {
		t.Fatalf("db failure answered %q", loc(res))
	}
	assertNoSecrets(t, h.logs)
	if res := post("/verify", url.Values{"t": {newToken()}}, nil); loc(res) != "/signin?e=link" {
		t.Fatalf("verify db failure: %q", loc(res))
	}
}

func TestSignupBudgetSpent(t *testing.T) {
	h, m := site(t)
	m.members = append(m.members,
		&memberRow{ID: 1, Email: "known@example.com", Status: "active"},
		&memberRow{ID: 2, Email: "waiting@example.com", Status: "pending"})
	m.nextID = 2
	m.counters[[2]string{"new", timeArg(t0.Truncate(time.Hour))}] = defaultNewMailsPerHour
	want := post("/signup", url.Values{"email": {"known@example.com"}}, nil)
	h.mails, h.logs = nil, nil
	m.tokens = nil

	for _, r := range []sdk.HTTPResponse{
		post("/signup", url.Values{"email": {"new@example.com"}}, nil),
		post("/signup", url.Values{"email": {"waiting@example.com"}}, nil),
		post("/signin", url.Values{"email": {"new@example.com"}, "join": {"1"}}, nil),
		post("/signin", url.Values{"email": {"waiting@example.com"}, "join": {"1"}}, nil),
	} {
		if r.Status != want.Status || loc(r) != "/signin?sent=join" {
			t.Fatalf("answer %d %q", r.Status, loc(r))
		}
	}
	if len(m.members) != 2 || len(m.consents) != 0 || len(m.events) != 0 || len(m.tokens) != 0 || len(h.mails) != 0 {
		t.Fatalf("written: members %d consents %d events %d tokens %d mails %d", len(m.members), len(m.consents), len(m.events), len(m.tokens), len(h.mails))
	}
	if len(h.logs) != 1 || h.logs[0] != "signup: new-address mail budget spent" {
		t.Fatalf("logs %v", h.logs)
	}
	assertNoSecrets(t, h.logs, "new@example.com", "waiting@example.com")

	// Members still get their links.
	post("/signup", url.Values{"email": {"known@example.com"}}, nil)
	post("/signin", url.Values{"email": {"known@example.com"}}, nil)
	if len(h.mails) != 2 || len(m.tokens) != 2 {
		t.Fatalf("mails %d tokens %d", len(h.mails), len(m.tokens))
	}
}

func TestSignupBudgetCountsStrangers(t *testing.T) {
	h, m := site(t)
	for i := 0; i < defaultNewMailsPerHour+10; i++ {
		post("/signup", url.Values{"email": {fmt.Sprintf("u%d@example.com", i)}}, nil)
	}
	if len(m.members) != defaultNewMailsPerHour || len(h.mails) != defaultNewMailsPerHour {
		t.Fatalf("members %d mails %d, want %d", len(m.members), len(h.mails), defaultNewMailsPerHour)
	}
}

// A counter that fails must not let a flood through: same answer, no token,
// no mail, no other row.
func TestSigninCounterFailureWritesNothing(t *testing.T) {
	h, m := site(t)
	m.members = append(m.members, &memberRow{ID: 1, Email: "known@example.com", Status: "active"})
	m.nextID = 1
	h.hostErr[sdk.FnDBQuery] = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "known@example.com"}
	for _, c := range []struct {
		path, join, want string
	}{{"/signin", "", sentPath}, {"/signin", "1", sentJoinPath}, {"/signup", "", sentJoinPath}} {
		for _, e := range []string{"known@example.com", "new@example.com"} {
			if r := post(c.path, url.Values{"email": {e}, "join": {c.join}}, nil); r.Status != 303 || loc(r) != c.want {
				t.Fatalf("%s join=%q answered %d %q", c.path, c.join, r.Status, loc(r))
			}
		}
	}
	if len(m.members) != 1 || len(m.tokens) != 0 || len(m.consents) != 0 || len(m.events) != 0 || len(h.mails) != 0 {
		t.Fatalf("written: members %d tokens %d mails %d", len(m.members), len(m.tokens), len(h.mails))
	}
	assertNoSecrets(t, h.logs)
}

// Active-member sign-ins stop at the per-address limit, however many other
// addresses were asked for first.
func TestSigninLimitHoldsAfterManyAddresses(t *testing.T) {
	h, m := site(t)
	m.members = append(m.members, &memberRow{ID: 1, Email: "known@example.com", Status: "active"})
	m.nextID = 1
	for i := 0; i < 12000; i++ {
		post("/signin", url.Values{"email": {fmt.Sprintf("r%d@example.com", i)}}, nil)
	}
	for i := 0; i < 50; i++ {
		post("/signin", url.Values{"email": {"known@example.com"}}, nil)
	}
	if len(h.mails) != signInsPerHour || len(m.tokens) != signInsPerHour {
		t.Fatalf("mails %d tokens %d, want %d", len(h.mails), len(m.tokens), signInsPerHour)
	}
}

// The stranger budget is a third of the plugin's mail quota, at least 1.
func TestSignupBudgetFollowsMailQuota(t *testing.T) {
	for _, c := range []struct{ quota, want int }{{90, 30}, {3600, 1200}, {2, 1}, {1, 1}} {
		h, m := site(t)
		h.quota = c.quota
		for i := 0; i < c.want+10; i++ {
			post("/signup", url.Values{"email": {fmt.Sprintf("u%d@example.com", i)}}, nil)
		}
		if len(m.members) != c.want || len(h.mails) != c.want {
			t.Errorf("quota %d: members %d mails %d, want %d", c.quota, len(m.members), len(h.mails), c.want)
		}
	}
}

// Without a quota in the answer, or when the call fails, the budget is 120.
func TestSignupBudgetFallsBackWithoutQuota(t *testing.T) {
	h, _ := site(t)
	if got := newMailBudget(); got != 120 {
		t.Fatalf("no quota: %d", got)
	}
	h.quota = 600
	h.hostErr["permissions"] = &sdk.HostError{Code: sdk.ErrUnavailable}
	if got := newMailBudget(); got != 120 {
		t.Fatalf("call failed: %d", got)
	}
}

// A flood over the budget logs one warning per hour, not one per request.
func TestSignupBudgetLogsOncePerHour(t *testing.T) {
	h, _ := site(t)
	clock := useClock(t, t0)
	flood := func() {
		for i := 0; i < defaultNewMailsPerHour+200; i++ {
			post("/signup", url.Values{"email": {fmt.Sprintf("u%d@example.com", i)}}, nil)
		}
	}
	flood()
	if len(h.logs) != 1 {
		t.Fatalf("%d logs: %v", len(h.logs), h.logs)
	}
	*clock = clock.Add(time.Hour)
	flood()
	if len(h.logs) != 2 {
		t.Fatalf("%d logs after the next hour", len(h.logs))
	}
}

// The sent-to record is written only for a request that passed the rate limit
// and loaded the settings, and only within the site-wide hourly budget. Every
// other answer still sets the cookie and writes no kv key.
func TestSentRecordIsBounded(t *testing.T) {
	h, _ := site(t)
	cookieOnly := func(res sdk.HTTPResponse, what string) {
		t.Helper()
		if sentCookieOf(t, res).Value == "" || loc(res) != "/signin?sent=1" {
			t.Fatalf("%s: answer %+v", what, res)
		}
		if len(h.kv) != 0 {
			t.Fatalf("%s wrote kv: %v", what, h.kv)
		}
	}
	// Over the per-address limit: the first answers remember, later ones do not.
	for i := 0; i < signInsPerHour; i++ {
		post("/signin", url.Values{"email": {"ada@example.com"}}, nil)
	}
	clear(h.kv)
	cookieOnly(post("/signin", url.Values{"email": {"ada@example.com"}}, nil), "rate-limited signin")
	if res := post("/signup", url.Values{"email": {"ada@example.com"}}, nil); len(h.kv) != 0 || sentCookieOf(t, res).Value == "" {
		t.Fatalf("rate-limited signup wrote kv: %v", h.kv)
	}
	// Settings that do not load.
	h.hostErr[sdk.FnSettingsGet] = &sdk.HostError{Code: sdk.ErrUnavailable}
	// Called directly: serve answers 503 first when the settings do not load.
	cookieOnly(serveSignin(formReq("/signin", url.Values{"email": {"bob@example.com"}}, nil)), "settings failure")
	delete(h.hostErr, sdk.FnSettingsGet)
	// Over the site-wide budget.
	for sentBudgetAllow() {
	}
	cookieOnly(post("/signin", url.Values{"email": {"carol@example.com"}}, nil), "over budget")
	if sentBudgetAllow() {
		t.Fatal("budget not spent")
	}
}

// "Send it again" keeps the reader's from path, so the second link still leads
// back to the post.
func TestSigninSentKeepsFrom(t *testing.T) {
	site(t)
	render := func(res sdk.HTTPResponse, state string) string {
		u, err := url.Parse(loc(res))
		if err != nil || u.Query().Get("sent") != state || u.Query().Get("from") != "/posts/a?x=1&y=2" {
			t.Fatalf("location %q", loc(res))
		}
		q := map[string]string{"sent": u.Query().Get("sent"), "from": u.Query().Get("from")}
		out, _ := pageFilter(pageAt("/signin", q, map[string]string{"sent": sentCookieOf(t, res).Value}))
		return renderSection(t, "members_signin", blockOf(t, out, "members_signin").Content)
	}
	form := url.Values{"email": {"ada@example.com"}, "from": {"/posts/a?x=1&y=2"}}
	if html := render(post("/signin", form, nil), "1"); !strings.Contains(html, `<a href="/signin?from=%2Fposts%2Fa%3Fx%3D1%26y%3D2">send it again</a>`) {
		t.Errorf("sent page:\n%s", html)
	}
	form.Set("join", "1")
	if html := render(post("/signin", form, nil), "join"); !strings.Contains(html, `<a href="/signin?join=1&amp;from=%2Fposts%2Fa%3Fx%3D1%26y%3D2">send it again</a>`) {
		t.Errorf("joined page:\n%s", html)
	}
}

func TestSignInAndSignUpRefuseWithoutSiteAddress(t *testing.T) {
	h := newFakeHost(t)
	m := h.useModel()
	useClock(t, t0)
	for _, pattern := range []string{"/signup", "/signin"} {
		res := post(pattern, url.Values{"email": {"ada@example.com"}}, nil)
		if res.Status != 503 || !strings.Contains(res.Body, "Sign-in is not ready") || len(res.SetCookies) != 0 {
			t.Errorf("%s: status %d cookies %v body %q", pattern, res.Status, res.SetCookies, res.Body)
		}
	}
	if len(m.members) != 0 || len(h.mails) != 0 || len(h.callsOf(sdk.FnMailSend)) != 0 {
		t.Errorf("a refused request stored %d members, sent %d mails", len(m.members), len(h.mails))
	}
}

// With free sign-up off, only the join link of an offered household tier still
// signs a new address up.
func TestHouseholdJoinWithFreeSignupOff(t *testing.T) {
	setup := func() (*fakeHost, *model) {
		h, m := site(t)
		h.settings = `{"free_signup":false}`
		tm := h.useTiers()
		tm.rows = append(tm.rows, &tier{ID: 1, Slug: "family", Name: "Family", Currency: "EUR", Annual: i64(9000), Pricing: pricingFamily, MaxAdults: i64Int(2)})
		return h, m
	}
	join := func(from string) sdk.HTTPResponse {
		return post("/signin", url.Values{"email": {"new@example.com"}, "join": {"1"}, "from": {from}}, nil)
	}

	h, m := setup()
	res := join("/account?join=family")
	if m.byEmail("new@example.com") == nil || len(h.mails) != 1 {
		t.Fatalf("household join: %d mails, location %q", len(h.mails), loc(res))
	}
	tok := tokenInMail.FindStringSubmatch(fmt.Sprint(h.mails[0]["text"]))
	if tok == nil {
		t.Fatalf("no link in %v", h.mails[0]["text"])
	}
	if back := verifyPost(t, tok[1]); loc(back) != "/account?join=family" {
		t.Errorf("confirm link leads to %q, want /account?join=family", loc(back))
	}

	for _, from := range []string{"/account?join=nosuch", "/posts/a", "/account", ""} {
		h, m := setup()
		join(from)
		if len(m.members) != 0 || len(h.mails) != 0 {
			t.Errorf("from %q: %d members, %d mails", from, len(m.members), len(h.mails))
		}
	}

	h, m = setup()
	h.db[sqlListTiers] = func([]any) (string, int64, error) { return "", 0, errors.New("down") }
	join("/account?join=family")
	if len(m.members) != 0 || len(h.mails) != 0 {
		t.Errorf("tiers read error: %d members, %d mails", len(m.members), len(h.mails))
	}
}
