package main

import (
	"net/url"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// manageEnv is the checkout fake host with the donor lookup answered: donor 3
// with one running gift, or nobody. trace records every host call but mail.
type manageEnv struct {
	*fakeHost
	known bool
	trace []string
}

func newManageEnv(t *testing.T, known bool) *manageEnv {
	t.Helper()
	h, _ := checkoutEnv(t, "")
	e := &manageEnv{fakeHost: h, known: known}
	h.answer = func(c call) (string, error) {
		if c.sql != manageDonorSQL {
			t.Errorf("unexpected SQL %.50q", c.sql)
		}
		if e.known {
			return `{"donor_id":3,"n":1}`, nil
		}
		return `{"donor_id":0,"n":0}`, nil
	}
	inner := callHost
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		step := fn
		if k, _ := a["key"].(string); k != "" {
			step += " " + strings.Join(strings.Split(k, ":")[:2], ":")
		}
		if sql, _ := a["sql"].(string); sql != "" {
			step += " " + sql[:12]
		}
		if fn != sdk.FnMailSend {
			e.trace = append(e.trace, step)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	return e
}

func manageReq(email string, headers map[string]string) sdk.HTTPRequest {
	if headers == nil {
		headers = map[string]string{"Origin": testSite}
	}
	r := formReq(url.Values{"email": {email}}.Encode(), headers)
	r.Pattern = "/manage/link"
	return r
}

var linkRe = regexp.MustCompile(`/donate/manage\?t=([A-Za-z0-9_-]{43})\b`)

func TestManageLinkSameAnswerForKnownAndUnknown(t *testing.T) {
	known := newManageEnv(t, true)
	resK := serveManageLink(manageReq("ada@example.org", nil))
	knownTrace, knownMails, knownKV := known.trace, known.mails, known.kv

	unknown := newManageEnv(t, false)
	resU := serveManageLink(manageReq("ada@example.org", nil))

	if resK.Status != 200 || resK.Status != resU.Status || resK.Body != resU.Body || !strings.Contains(resK.Body, msgManageSent) {
		t.Fatalf("answers differ: %d %q / %d %q", resK.Status, resK.Body, resU.Status, resU.Body)
	}
	for k, v := range resK.Headers {
		if resU.Headers[k] != v {
			t.Errorf("header %s differs", k)
		}
	}
	if strings.Join(knownTrace, "|") != strings.Join(unknown.trace, "|") {
		t.Errorf("host calls differ:\n%v\n%v", knownTrace, unknown.trace)
	}
	if len(knownMails) != 1 || len(unknown.mails) != 0 {
		t.Fatalf("%d mails for a known address, %d for an unknown one", len(knownMails), len(unknown.mails))
	}
	text, _ := knownMails[0]["text"].(string)
	m := linkRe.FindStringSubmatch(text)
	if m == nil || !strings.Contains(text, "30 minutes") {
		t.Fatalf("mail text %q", text)
	}
	// kv holds the link under the hash of the token, the address marker, the counter: no email, no raw token.
	linkKeys := 0
	for k, v := range knownKV {
		if strings.Contains(k+string(v), m[1]) || strings.Contains(k+string(v), "ada@example.org") {
			t.Errorf("kv holds a token or address: %s = %s", k, v)
		}
		if re := regexp.MustCompile(`^manage:link:[0-9a-f]{64}$`); re.MatchString(k) {
			linkKeys++
			if string(v) != `{"donor_id":3}` || known.kvTTL[k] != 1800 {
				t.Errorf("link %s = %s ttl %d", k, v, known.kvTTL[k])
			}
		}
	}
	if linkKeys != 1 {
		t.Errorf("%d link keys: %v", linkKeys, knownKV)
	}
}

func TestManageLinkOncePerAddressWindow(t *testing.T) {
	e := newManageEnv(t, true)
	first := serveManageLink(manageReq("ada@example.org", nil))
	second := serveManageLink(manageReq("Ada@Example.org", nil))
	if len(e.mails) != 1 {
		t.Fatalf("%d mails for two requests", len(e.mails))
	}
	if first.Body != second.Body || first.Status != second.Status {
		t.Error("the repeated request got another answer")
	}
	if e.kvTTL["manage:addr:"+sha256Hex("ada@example.org")] != 600 {
		t.Errorf("marker ttls %v", e.kvTTL)
	}
}

func TestManageLinkRateLimit(t *testing.T) {
	e := newManageEnv(t, false)
	for i := range manageRateCap {
		if res := serveManageLink(manageReq("a"+string(rune('a'+i%26))+"@example.org", nil)); res.Status != 200 {
			t.Fatalf("request %d: %d", i+1, res.Status)
		}
	}
	res := serveManageLink(manageReq("z@example.org", nil))
	if res.Status != 429 || !strings.Contains(res.Body, msgManageBusy) || len(e.mails) != 0 {
		t.Errorf("31st request: %d %s", res.Status, res.Body)
	}
}

func TestManageLinkRefusals(t *testing.T) {
	e := newManageEnv(t, true)
	if res := serveManageLink(manageReq("ada@example.org", map[string]string{"Origin": "https://evil.example"})); res.Status != 403 {
		t.Errorf("bad origin: %d", res.Status)
	}
	if res := serveManageLink(manageReq("not-an-address", nil)); res.Status != 400 || !strings.Contains(res.Body, msgManageEmail) {
		t.Errorf("bad email: %d %s", res.Status, res.Body)
	}
	hp := formReq(url.Values{"email": {"ada@example.org"}, "website": {"x"}}.Encode(), map[string]string{"Origin": testSite})
	before := len(e.trace)
	res := serveManageLink(hp)
	for _, step := range e.trace[before:] {
		if strings.HasPrefix(step, "kv.") || strings.HasPrefix(step, "db.") {
			t.Errorf("honeypot reached %s", step)
		}
	}
	if res.Status != 200 || len(e.mails) != 0 {
		t.Errorf("honeypot: %d, %d mails", res.Status, len(e.mails))
	}
}

func TestManageTokenShape(t *testing.T) {
	a, err := newToken()
	b, _ := newToken()
	if err != nil || !tokenRe.MatchString(a) || a == b {
		t.Errorf("tokens %q %q %v", a, b, err)
	}
	if k := tokenKey("link", a); !regexp.MustCompile(`^manage:link:[0-9a-f]{64}$`).MatchString(k) || strings.Contains(k, a) {
		t.Errorf("key %q", k)
	}
}
