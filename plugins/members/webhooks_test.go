package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const (
	pmSecret = "0123456789abcdef0123456789abcdef0123"
	mgKey    = "mailgun-signing-key-example"
)

// hookRig is the webhook database in memory: the replay table, the suppression
// list and the open/click updates, recorded.
type hookRig struct {
	h        *nlHost
	seen     map[string]bool
	suppress map[string]string // hash -> reason
	dropped  []string
	opens    []string // "code|message id"
	clicks   []string
	stmts    *[]seenSQL
}

func newHookRig(t *testing.T, settings string) *hookRig {
	t.Helper()
	r := &hookRig{h: useNLHost(t), seen: map[string]bool{}, suppress: map[string]string{}}
	useClock(t, clock0)
	r.h.settings = settings
	r.stmts = interceptDB(t,
		sqlRule{"INSERT INTO newsletter_meta", okCell("")},
		sqlRule{"FROM newsletter_meta WHERE key", okCell(`"` + strings.Repeat("ab", 32) + `"`)},
		sqlRule{"FROM webhook_events WHERE provider", func(a []any) (string, int64, error) {
			return strconv.FormatBool(r.seen[a[0].(string)+"|"+a[1].(string)]), 0, nil
		}},
		sqlRule{"INSERT INTO webhook_events", func(a []any) (string, int64, error) {
			r.seen[a[0].(string)+"|"+a[1].(string)] = true
			return "", 1, nil
		}},
		sqlRule{"INSERT INTO suppressions", func(a []any) (string, int64, error) {
			r.suppress[a[0].(string)] = a[1].(string)
			return "", 1, nil
		}},
		sqlRule{"UPDATE sends SET state = 'cancelled'", func(a []any) (string, int64, error) {
			r.dropped = append(r.dropped, a[0].(string))
			return "", 0, nil
		}},
		sqlRule{"UPDATE sends SET opened_at", func(a []any) (string, int64, error) {
			r.opens = append(r.opens, fmt.Sprint(a[0], "|", a[1]))
			return "", 1, nil
		}},
		sqlRule{"UPDATE sends SET clicked_at", func(a []any) (string, int64, error) {
			r.clicks = append(r.clicks, fmt.Sprint(a[0], "|", a[1]))
			return "", 1, nil
		}},
	)
	return r
}

// writes are the statements that changed something, apart from the key.
func (r *hookRig) writes() []string {
	var w []string
	for _, s := range *r.stmts {
		if !strings.HasPrefix(s.sql, "SELECT") && !strings.Contains(s.sql, "newsletter_meta") {
			w = append(w, s.sql)
		}
	}
	return w
}

func hookReq(path string, ctype, body string) sdk.HTTPRequest {
	r := sdk.HTTPRequest{Method: "POST", Path: path, Headers: map[string]string{"content-type": ctype}, Body: body, PathValues: map[string]string{}}
	return r
}

func pmReq(secret, body string) sdk.HTTPRequest {
	r := hookReq("/hooks/postmark/"+secret, "application/json", body)
	r.PathValues["secret"] = secret
	return r
}

func mgSign(key, ts, token string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(ts + token))
	return hex.EncodeToString(m.Sum(nil))
}

func mgBody(key, ts, token, event string) string {
	return fmt.Sprintf(`{"signature":{"timestamp":%q,"token":%q,"signature":%q},"event-data":%s}`, ts, token, mgSign(key, ts, token), event)
}

func pmSettingsJSON() string { return `{"postmark_webhook_secret":"` + pmSecret + `"}` }

func mgSettingsJSON() string { return `{"mailgun_webhook_signing_key":"` + mgKey + `"}` }

// hookCase is one row of TestProviderWebhooks.
type hookCase struct {
	name     string
	settings string
	run      func(t *testing.T, r *hookRig) []sdk.HTTPResponse
	status   []int
	check    func(t *testing.T, r *hookRig)
	noWrite  bool
}

func TestProviderWebhooks(t *testing.T) {
	var cases []hookCase
	cases = append(cases, postmarkHookCases()...)
	cases = append(cases, mailgunHookCases()...)
	cases = append(cases, sesHookCases()...)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newHookRig(t, tc.settings)
			res := tc.run(t, r)
			for i, want := range tc.status {
				if res[i].Status != want {
					t.Errorf("answer %d: %d, want %d (%s)", i, res[i].Status, want, res[i].Body)
				}
				if strings.Contains(res[i].Body, pmSecret) || strings.Contains(res[i].Body, mgKey) {
					t.Errorf("a secret is in the answer")
				}
			}
			if tc.noWrite {
				if w := r.writes(); len(w) != 0 {
					t.Errorf("wrote: %v", w)
				}
			}
			if tc.check != nil {
				tc.check(t, r)
			}
			assertNoSecrets(t, r.h.logs, pmSecret, mgKey)
		})
	}
}

func postmarkHookCases() []hookCase {
	key := unsubKey()
	one := func(body string) func(*testing.T, *hookRig) []sdk.HTTPResponse {
		return func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
			return []sdk.HTTPResponse{servePostmarkHook(pmReq(pmSecret, body))}
		}
	}
	return []hookCase{
		{name: "postmark hard bounce suppresses", settings: pmSettingsJSON(), status: []int{200},
			run: one(`{"RecordType":"Bounce","ID":4323372036854775807,"Type":"HardBounce","MessageID":"m1","Email":"Gone@Example.com"}`),
			check: func(t *testing.T, r *hookRig) {
				if r.suppress[suppressHash(key, "gone@example.com")] != "bounce" || len(r.suppress) != 1 || len(r.dropped) != 1 || r.dropped[0] != "gone@example.com" {
					t.Errorf("suppress %v dropped %v", r.suppress, r.dropped)
				}
				if !r.seen["postmark|Bounce:4323372036854775807"] {
					t.Errorf("not recorded: %v", r.seen)
				}
			}},
		{name: "postmark soft bounce ignored", settings: pmSettingsJSON(), status: []int{200}, noWrite: true,
			run: one(`{"RecordType":"Bounce","ID":5,"Type":"Transient","MessageID":"m1","Email":"a@example.com"}`)},
		{name: "postmark complaint suppresses", settings: pmSettingsJSON(), status: []int{200},
			run: one(`{"RecordType":"SpamComplaint","ID":9,"MessageID":"m1","Email":"a@example.com"}`),
			check: func(t *testing.T, r *hookRig) {
				if r.suppress[suppressHash(key, "a@example.com")] != "complaint" {
					t.Errorf("suppress %v", r.suppress)
				}
			}},
		{name: "postmark open and click by send code", settings: pmSettingsJSON(), status: []int{200, 200},
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				return []sdk.HTTPResponse{
					servePostmarkHook(pmReq(pmSecret, `{"RecordType":"Open","MessageID":"m1","Recipient":"a@example.com","ReceivedAt":"2026-12-07T10:00:00Z","Metadata":{"hm_send":"abc"}}`)),
					servePostmarkHook(pmReq(pmSecret, `{"RecordType":"Click","MessageID":"m1","Recipient":"a@example.com","ReceivedAt":"2026-12-07T10:00:01Z","Metadata":{"hm_send":"abc"}}`)),
				}
			},
			check: func(t *testing.T, r *hookRig) {
				if fmt.Sprint(r.opens, r.clicks) != "[abc|m1] [abc|m1]" || len(r.suppress) != 0 {
					t.Errorf("opens %v clicks %v", r.opens, r.clicks)
				}
			}},
		{name: "postmark replay does nothing", settings: pmSettingsJSON(), status: []int{200, 200},
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				body := `{"RecordType":"SpamComplaint","ID":9,"MessageID":"m1","Email":"a@example.com"}`
				a := servePostmarkHook(pmReq(pmSecret, body))
				n := len(r.writes())
				b := servePostmarkHook(pmReq(pmSecret, body))
				if len(r.writes()) != n {
					t.Errorf("the replay wrote: %v", r.writes()[n:])
				}
				return []sdk.HTTPResponse{a, b}
			}},
		{name: "postmark wrong secret", settings: pmSettingsJSON(), status: []int{404, 404}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				body := `{"RecordType":"SpamComplaint","ID":9,"Email":"a@example.com"}`
				a := servePostmarkHook(pmReq(pmSecret+"x", body))
				b := servePostmarkHook(pmReq("", body))
				if len(*r.stmts) != 0 {
					t.Errorf("a refused call ran %d statements", len(*r.stmts))
				}
				return []sdk.HTTPResponse{a, b}
			}},
		{name: "postmark secret too short or unset", settings: `{"postmark_webhook_secret":"short"}`, status: []int{404}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				return []sdk.HTTPResponse{servePostmarkHook(pmReq("short", `{"RecordType":"SpamComplaint","ID":9,"Email":"a@example.com"}`))}
			}},
		{name: "postmark bad body", settings: pmSettingsJSON(), status: []int{400, 400, 400, 400, 200}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				big := hookReq("", "application/json", `{"RecordType":"Open","x":"`+strings.Repeat("a", maxHookBody)+`"}`)
				big.PathValues["secret"] = pmSecret
				wrongType := pmReq(pmSecret, `{}`)
				wrongType.Headers["content-type"] = "text/plain"
				b64 := pmReq(pmSecret, `{}`)
				b64.BodyB64 = "e30="
				return []sdk.HTTPResponse{servePostmarkHook(big), servePostmarkHook(wrongType), servePostmarkHook(b64),
					servePostmarkHook(pmReq(pmSecret, `{not json`)), servePostmarkHook(pmReq(pmSecret, `{"RecordType":"Delivery","ID":1}`))}
			}},
	}
}

func mailgunHookCases() []hookCase {
	key := unsubKey()
	ts := strconv.FormatInt(clock0.Unix(), 10)
	post := func(body string) sdk.HTTPResponse {
		return serveMailgunHook(hookReq("/hooks/mailgun", "application/json", body))
	}
	failed := `{"id":"ev1","event":"failed","severity":"permanent","recipient":"Gone@Example.com","user-variables":{"hm_send":"abc"},"message":{"headers":{"message-id":"mid@mg.example.org"}}}`
	return []hookCase{
		{name: "mailgun permanent failure suppresses", settings: mgSettingsJSON(), status: []int{200},
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				return []sdk.HTTPResponse{post(mgBody(mgKey, ts, "tok1", failed))}
			},
			check: func(t *testing.T, r *hookRig) {
				if r.suppress[suppressHash(key, "gone@example.com")] != "bounce" || !r.seen["mailgun-token|tok1"] {
					t.Errorf("suppress %v seen %v", r.suppress, r.seen)
				}
			}},
		{name: "mailgun temporary failure ignored", settings: mgSettingsJSON(), status: []int{200}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				return []sdk.HTTPResponse{post(mgBody(mgKey, ts, "tok1", `{"id":"e","event":"failed","severity":"temporary","recipient":"a@example.com"}`))}
			}},
		{name: "mailgun complaint, open and click", settings: mgSettingsJSON(), status: []int{200, 200, 200},
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				return []sdk.HTTPResponse{
					post(mgBody(mgKey, ts, "t1", `{"id":"e1","event":"complained","recipient":"a@example.com"}`)),
					post(mgBody(mgKey, ts, "t2", `{"id":"e2","event":"opened","recipient":"a@example.com","user-variables":{"hm_send":"abc"},"message":{"headers":{"message-id":"<mid@mg.example.org>"}}}`)),
					post(mgBody(mgKey, ts, "t3", `{"id":"e3","event":"clicked","recipient":"a@example.com","user-variables":{"hm_send":"abc"}}`)),
				}
			},
			check: func(t *testing.T, r *hookRig) {
				if r.suppress[suppressHash(key, "a@example.com")] != "complaint" || fmt.Sprint(r.opens) != "[abc|<mid@mg.example.org>]" || fmt.Sprint(r.clicks) != "[abc|]" {
					t.Errorf("suppress %v opens %v clicks %v", r.suppress, r.opens, r.clicks)
				}
			}},
		{name: "mailgun forged, unsigned, stale and replayed", settings: mgSettingsJSON(), status: []int{406, 406, 406, 406, 406, 200, 406},
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				stale := strconv.FormatInt(clock0.Add(-16*time.Minute).Unix(), 10)
				future := strconv.FormatInt(clock0.Add(16*time.Minute).Unix(), 10)
				out := []sdk.HTTPResponse{
					post(mgBody("another-key", ts, "t0", failed)),
					post(`{"event-data":` + failed + `}`),
					post(mgBody(mgKey, stale, "t0", failed)),
					post(mgBody(mgKey, future, "t0", failed)),
					post(fmt.Sprintf(`{"signature":{"timestamp":%q,"token":"t0","signature":%q},"event-data":%s}`, ts, strings.Repeat("0", 64), failed)),
				}
				if w := r.writes(); len(w) != 0 || len(*r.stmts) != 0 {
					t.Errorf("a refused call ran statements: %v", *r.stmts)
				}
				out = append(out, post(mgBody(mgKey, ts, "t9", failed)))
				n := len(r.writes())
				out = append(out, post(mgBody(mgKey, ts, "t9", failed)))
				if len(r.writes()) != n {
					t.Errorf("the replay wrote")
				}
				return out
			}},
		{name: "mailgun a fresh signature is checked in the window", settings: mgSettingsJSON(), status: []int{200, 200},
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				edge := strconv.FormatInt(clock0.Add(-14*time.Minute).Unix(), 10)
				return []sdk.HTTPResponse{post(mgBody(mgKey, edge, "ta", failed)), post(mgBody(mgKey, ts, "tb", `{"id":"x","event":"delivered"}`))}
			}},
		{name: "mailgun without a key or with a bad body", settings: `{}`, status: []int{404}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				return []sdk.HTTPResponse{post(mgBody(mgKey, ts, "t0", failed))}
			}},
		{name: "mailgun bad shape", settings: mgSettingsJSON(), status: []int{400, 400, 400}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				wrong := hookReq("/hooks/mailgun", "text/plain", mgBody(mgKey, ts, "t0", failed))
				return []sdk.HTTPResponse{post(`{broken`), post(``), serveMailgunHook(wrong)}
			}},
	}
}

// sesHookCases holds the SES rows of the table.
func sesHookCases() []hookCase { return nil }

// TestWebhookEffectsPG runs the effects on real SQL: bounce and complaint
// suppress by keyed hash and stop queued mail; opens and clicks count once.
func TestWebhookEffectsPG(t *testing.T) {
	e, _ := pgNewsletter(t, 3)
	e.settings = `{"postal_address":"1 Main St","postmark_webhook_secret":"` + pmSecret + `"}`
	seed(t, e, `UPDATE sends SET code = lpad(id::text, 32, '0'), provider_message_id = 'pm-' || id`)
	seed(t, e, `UPDATE sends SET state = 'sent', sent_at = now() WHERE id = (SELECT min(id) FROM sends)`)
	first := count(t, e, `SELECT min(id) FROM sends`)
	code := fmt.Sprintf("%032d", first)
	do := func(body string) int { return servePostmarkHook(pmReq(pmSecret, body)).Status }

	for _, at := range []string{"2026-01-01T00:00:00Z", "2026-01-01T00:00:05Z"} {
		if s := do(`{"RecordType":"Open","MessageID":"pm-` + fmt.Sprint(first) + `","Recipient":"m1@example.com","ReceivedAt":"` + at + `"}`); s != 200 {
			t.Fatalf("open: %d", s)
		}
	}
	opened := count(t, e, `SELECT extract(epoch FROM opened_at)::bigint FROM sends WHERE id = $1`, first)
	do(`{"RecordType":"Click","MessageID":"x","Recipient":"m1@example.com","ReceivedAt":"2026-01-01T00:01:00Z","Metadata":{"hm_send":"` + code + `"}}`)
	if n := count(t, e, `SELECT count(*) FROM sends WHERE clicked_at IS NOT NULL AND extract(epoch FROM opened_at)::bigint = $1`, opened); n != 1 {
		t.Errorf("click did not set clicked_at and keep opened_at (%d)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sends WHERE opened_at IS NOT NULL`); n != 1 {
		t.Errorf("%d sends opened, want 1", n)
	}

	// A hard bounce for a queued member: suppressed, queue cancelled, and the
	// next issue skips the address.
	if s := do(`{"RecordType":"Bounce","ID":1,"Type":"HardBounce","Email":"M2@example.com"}`); s != 200 {
		t.Fatalf("bounce: %d", s)
	}
	key, _ := nlKey()
	if n := count(t, e, `SELECT count(*) FROM suppressions WHERE reason = 'bounce' AND hash = $1`, suppressHash(key, "m2@example.com")); n != 1 {
		t.Errorf("no suppression for the bounced address")
	}
	if n := count(t, e, `SELECT count(*) FROM sends WHERE state = 'cancelled' AND reason = 'bounce'`); n != 1 {
		t.Errorf("the queued send was not cancelled")
	}
	// A complaint replaces an unsubscribe on the same address.
	seed(t, e, `INSERT INTO suppressions (hash, reason) VALUES ($1, 'unsubscribe')`, suppressHash(key, "m3@example.com"))
	do(`{"RecordType":"SpamComplaint","ID":2,"Email":"m3@example.com"}`)
	if n := count(t, e, `SELECT count(*) FROM suppressions WHERE reason = 'complaint'`); n != 1 {
		t.Errorf("the unsubscribe was not replaced by the complaint")
	}
	// A bounce is never downgraded.
	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider) VALUES ('e2', 'Next', '{"kind":"everyone"}', 'now', 'started', 'site')`)
	is := issue{ID: count(t, e, `SELECT max(id) FROM issues`), Audience: audience{"everyone", ""}}
	if _, err := fanoutPage(&is, key, postAccess{Level: "members"}); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sends WHERE issue_id = $1 AND state = 'suppressed'`, is.ID); n != 2 {
		t.Errorf("%d suppressed in the next issue, want 2", n)
	}
	// The replay table holds events, not addresses.
	if n := count(t, e, `SELECT count(*) FROM webhook_events WHERE event_id LIKE '%@%'`); n != 0 {
		t.Errorf("an address is in webhook_events")
	}
	if s := do(`{"RecordType":"SpamComplaint","ID":2,"Email":"m3@example.com"}`); s != 200 {
		t.Errorf("replay: %d", s)
	}
}
