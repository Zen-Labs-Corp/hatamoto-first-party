package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const (
	pendingAcceptance = `{"id":3,"version":2,"state":"pending","ticked":[4]}`
	draftAcceptance   = `{"id":3,"version":2,"state":"draft","ticked":[4]}`
	testWebhookSecret = "whsec_abcdefghij1234"
)

// clientEnv is a quote at version 2 of the brief fixture, with a fake host that
// answers every read of it and records every write.
type clientEnv struct {
	*fakeHost
	token string
	// acceptance and payment are the JSON the page query returns.
	acceptance, payment string
	status              string
	attempts            string
	version             *quoteVersion
}

func newClientEnv(t *testing.T, acceptance string) *clientEnv {
	t.Helper()
	h := newFakeHost(t)
	e := &clientEnv{fakeHost: h, token: newToken(), acceptance: acceptance, payment: "null", status: "quoted", attempts: "0", version: briefVersion()}
	e.version.ValidUntil, e.version.Hash, e.version.Notice = "2027-01-14", strings.Repeat("c", 64), "You may cancel within 14 days."
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testWebhookSecret + `","notify_email":"owner@example.com","early_start_request":true}`
	h.siteInfo = `{"time_zone":"Europe/London"}`
	h.entity = func(map[string]any) (string, error) { return `{"url":"https://site.example/quote"}`, nil }
	h.fetch = func(map[string]any) (string, error) {
		return `{"status":200,"body":"{\"id\":\"cs_test_1\",\"url\":\"https://checkout.stripe.com/c/pay/cs_test_1\"}"}`, nil
	}
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case quoteByTokenSQL:
			return `7`, nil
		case paymentAttemptsSQL:
			return e.attempts, nil
		case acceptSQL:
			e.acceptance = pendingAcceptance
		case clientQuoteSQL:
			latest, _ := json.Marshal(e.version)
			return `{"id":7,"ref":"Q-1042","request_status":"` + e.status + `","customer_name":"Priya Shah","customer_email":"priya@example.com",` +
				`"latest":` + string(latest) + `,"acceptance":` + e.acceptance + `,"payment":` + e.payment + `}`, nil
		}
		return "null", nil
	}
	fixedNow(t, time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC))
	return e
}

func fixedNow(t *testing.T, at time.Time) {
	t.Helper()
	orig := now
	t.Cleanup(func() { now = orig })
	now = func() time.Time { return at }
}

func (e *clientEnv) post(pattern string, f url.Values) sdk.HTTPResponse {
	r := sdk.HTTPRequest{Method: http.MethodPost, Pattern: pattern, Body: f.Encode(),
		Headers: map[string]string{"content-type": "application/x-www-form-urlencoded"}}
	resp, err := serve(r)
	if err != nil {
		e.t.Fatalf("serve: %v", err)
	}
	return resp
}

// writes are the recorded statements that change rows.
func (e *clientEnv) writes() []call {
	var w []call
	for _, c := range e.dbCalls() {
		if strings.HasPrefix(c.sql, "INSERT") || strings.HasPrefix(c.sql, "WITH") || strings.HasPrefix(c.sql, "UPDATE") {
			w = append(w, c)
		}
	}
	return w
}

func (e *clientEnv) location(resp sdk.HTTPResponse) string {
	e.t.Helper()
	if resp.Status != http.StatusSeeOther {
		e.t.Fatalf("status = %d, want 303 (body %q)", resp.Status, resp.Body)
	}
	return resp.Headers["Location"]
}

func (e *clientEnv) form(extra url.Values) url.Values {
	f := url.Values{"t": {e.token}, "v": {"2"}}
	for k, v := range extra {
		f[k] = v
	}
	return f
}

func TestAcceptForgedFieldsChangeNothing(t *testing.T) {
	e := newClientEnv(t, draftAcceptance)
	resp := e.post("/q/accept", e.form(url.Values{"op": {"accept"}, "name": {"Priya Shah"}, "terms": {"on"}, "early_start": {"on"},
		"total": {"1"}, "deposit": {"1"}, "amount": {"1"}, "tick": {"0", "5"}}))
	if loc := e.location(resp); loc != "/quote?s=pay&t="+e.token {
		t.Errorf("location = %q", loc)
	}
	if len(e.fetches) != 1 {
		t.Fatalf("fetches = %d, want 1", len(e.fetches))
	}
	form, _ := url.ParseQuery(e.fetches[0]["body"].(string))
	if got := form.Get("line_items[0][price_data][unit_amount]"); got != "171360" {
		t.Errorf("unit_amount = %q, want 171360", got)
	}
	if form.Get("metadata[acceptance_id]") != "3" || form.Get("metadata[quote_id]") != "7" || form.Get("metadata[version]") != "2" {
		t.Errorf("metadata = %v", form)
	}
	if got := form.Get("success_url"); got != "https://site.example/quote?s=paid&t="+e.token {
		t.Errorf("success_url = %q", got)
	}
	var accept call
	for _, c := range e.writes() {
		if c.sql == acceptSQL {
			accept = c
		}
	}
	// Ticks [4] come from the stored draft, not from the posted tick fields.
	want := []any{int64(7), 2, strings.Repeat("c", 64), "pending", "[4]", "Priya Shah", true,
		defaultEarlyStartText, "You may cancel within 14 days.", int64(856800), int64(171360), "GBP", now()}
	if len(accept.args) != len(want) {
		t.Fatalf("accept call = %+v", accept)
	}
	for i := range want {
		if accept.args[i] != want[i] {
			t.Errorf("accept arg %d = %#v, want %#v", i+1, accept.args[i], want[i])
		}
	}
	if len(e.mails) != 1 || e.mails[0]["subject"] != "Quote Q-1042 accepted" {
		t.Errorf("mails = %v", e.mails)
	}
	if strings.Contains(e.logsJoined(), e.token) {
		t.Error("a log line holds the token")
	}
}

func (e *clientEnv) logsJoined() string { return strings.Join(e.logs, "\n") }

func TestUpdateKeepsOnlyOptionalTicks(t *testing.T) {
	e := newClientEnv(t, "null")
	resp := e.post("/q/accept", e.form(url.Values{"op": {"update"}, "tick": {"0", "4", "4", "99", "x"}}))
	if loc := e.location(resp); loc != "/quote?t="+e.token {
		t.Errorf("update location = %q", loc)
	}
	w := e.writes()
	if len(w) != 1 || w[0].sql != saveTicksSQL || w[0].args[2] != "[4]" {
		t.Fatalf("writes = %+v", w)
	}
	e.calls = nil
	resp = e.post("/q/accept", e.form(url.Values{"op": {"review"}, "tick": {"5"}}))
	if loc := e.location(resp); loc != "/quote?s=accept&t="+e.token {
		t.Errorf("review location = %q", loc)
	}
	if w := e.writes(); len(w) != 1 || w[0].args[2] != "[5]" {
		t.Errorf("review writes = %+v", w)
	}
	// No posted ticks at all stores an empty list: the customer unticked everything.
	e.calls = nil
	e.post("/q/accept", e.form(url.Values{"op": {"update"}}))
	if w := e.writes(); len(w) != 1 || w[0].args[2] != "[]" {
		t.Errorf("empty ticks writes = %+v", w)
	}
}

func TestAcceptRefusesSupersededAndExpired(t *testing.T) {
	accept := url.Values{"op": {"accept"}, "name": {"Priya Shah"}, "terms": {"on"}}
	e := newClientEnv(t, draftAcceptance)
	f := e.form(accept)
	f.Set("v", "1")
	if loc := e.location(e.post("/q/accept", f)); loc != "/quote?s=superseded&t="+e.token {
		t.Errorf("superseded location = %q", loc)
	}
	if len(e.writes()) != 0 || len(e.fetches) != 0 {
		t.Errorf("a superseded accept wrote: %+v", e.writes())
	}

	// The valid-until day ends at midnight in the site zone, not in UTC.
	e.version.ValidUntil = "2027-01-14"
	fixedNow(t, time.Date(2027, 1, 15, 0, 30, 0, 0, time.UTC))
	if loc := e.location(e.post("/q/accept", e.form(accept))); loc != "/quote?s=expired&t="+e.token {
		t.Errorf("expired location = %q", loc)
	}
	if len(e.writes()) != 0 {
		t.Errorf("an expired accept wrote: %+v", e.writes())
	}
	fixedNow(t, time.Date(2027, 1, 14, 23, 30, 0, 0, time.UTC))
	if loc := e.location(e.post("/q/accept", e.form(accept))); loc != "/quote?s=pay&t="+e.token {
		t.Errorf("last-day location = %q", loc)
	}
	if w := e.writes(); len(w) == 0 || w[0].sql != acceptSQL {
		t.Errorf("the last day was not accepted: %+v", w)
	}

	// An answered quote is closed.
	e2 := newClientEnv(t, `{"id":3,"state":"accepted","ticked":[]}`)
	if loc := e2.location(e2.post("/q/accept", e2.form(accept))); loc != "/quote?s=closed&t="+e2.token {
		t.Errorf("closed location = %q", loc)
	}
	e3 := newClientEnv(t, "null")
	e3.status = "lost"
	if loc := e3.location(e3.post("/q/accept", e3.form(accept))); loc != "/quote?s=closed&t="+e3.token || len(e3.writes()) != 0 {
		t.Errorf("lost location = %q, writes %v", loc, e3.writes())
	}
}

func TestAcceptNeedsNameAndTerms(t *testing.T) {
	e := newClientEnv(t, draftAcceptance)
	for name, f := range map[string]url.Values{
		"no name":     {"op": {"accept"}, "terms": {"on"}},
		"blank name":  {"op": {"accept"}, "name": {"   "}, "terms": {"on"}},
		"no terms":    {"op": {"accept"}, "name": {"Priya"}},
		"long name":   {"op": {"accept"}, "name": {strings.Repeat("x", 201)}, "terms": {"on"}},
		"terms false": {"op": {"accept"}, "name": {"Priya"}, "terms": {"off"}},
	} {
		if loc := e.location(e.post("/q/accept", e.form(f))); loc != "/quote?s=accept&t="+e.token {
			t.Errorf("%s: location = %q", name, loc)
		}
	}
	if len(e.writes()) != 0 {
		t.Errorf("writes = %+v", e.writes())
	}
}

func TestAcceptWithoutDepositNoStripe(t *testing.T) {
	e := newClientEnv(t, draftAcceptance)
	e.version.DepositRule, e.version.DepositPercent = "none", nil
	loc := e.location(e.post("/q/accept", e.form(url.Values{"op": {"accept"}, "name": {"Priya Shah"}, "terms": {"on"}})))
	if loc != "/quote?t="+e.token {
		t.Errorf("location = %q", loc)
	}
	if len(e.fetches) != 0 {
		t.Errorf("Stripe was called without a deposit")
	}
	w := e.writes()
	if len(w) != 1 || w[0].sql != acceptSQL || w[0].args[3] != "accepted" || w[0].args[10] != int64(0) {
		t.Errorf("writes = %+v", w)
	}
}

func TestEarlyStartOnlyWhenAsked(t *testing.T) {
	e := newClientEnv(t, draftAcceptance)
	e.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testWebhookSecret + `"}`
	e.post("/q/accept", e.form(url.Values{"op": {"accept"}, "name": {"Priya Shah"}, "terms": {"on"}, "early_start": {"on"}}))
	for _, c := range e.writes() {
		if c.sql == acceptSQL && (c.args[6] != false || c.args[7] != "") {
			t.Errorf("early start stored although the owner does not ask: %v %q", c.args[6], c.args[7])
		}
	}
	if len(e.mails) != 0 {
		t.Errorf("mailed without notify_email: %v", e.mails)
	}
}

func TestCheckoutReusesOpenSession(t *testing.T) {
	e := newClientEnv(t, pendingAcceptance)
	e.payment = `{"id":1,"attempt":0,"session_id":"cs_test_0","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_0","status":"pending","expires_at":"` +
		now().Add(20*time.Minute).UTC().Format(time.RFC3339) + `"}`
	if loc := e.location(e.post("/q/checkout", e.form(nil))); loc != "/quote?s=pay&t="+e.token {
		t.Errorf("location = %q", loc)
	}
	if len(e.fetches) != 0 || len(e.writes()) != 0 {
		t.Errorf("an open session was not reused: fetches %d writes %v", len(e.fetches), e.writes())
	}

	e.payment = `{"id":1,"attempt":0,"session_id":"cs_test_0","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_0","status":"pending","expires_at":"` +
		now().Add(4*time.Minute).UTC().Format(time.RFC3339) + `"}`
	e.attempts = "1"
	create := e.fetch
	e.fetch = func(a map[string]any) (string, error) {
		if a["method"] == "GET" {
			return `{"status":200,"body":"{\"id\":\"cs_test_0\",\"status\":\"expired\"}"}`, nil
		}
		return create(a)
	}
	if loc := e.location(e.post("/q/checkout", e.form(nil))); loc != "/quote?s=pay&t="+e.token {
		t.Errorf("location = %q", loc)
	}
	if len(e.fetches) != 2 || e.fetches[0]["method"] != "GET" || e.fetches[0]["url"] != "https://api.stripe.com/v1/checkout/sessions/cs_test_0" {
		t.Fatalf("fetches = %v", e.fetches)
	}
	if h, _ := e.fetches[1]["headers"].(map[string]string); !strings.HasPrefix(h["Idempotency-Key"], "quotes-3-1-") {
		t.Errorf("headers = %v", h)
	}
	w := e.writes()
	if len(w) != 1 || w[0].sql != insertPaymentSQL || w[0].args[1] != 1 || w[0].args[2] != "cs_test_1" || w[0].args[4] != int64(171360) {
		t.Errorf("writes = %+v", w)
	}
	if exp := w[0].args[6].(time.Time); !exp.Equal(now().Add(time.Hour)) {
		t.Errorf("expires_at = %v, want one hour from now", exp)
	}
}

// A wrong webhook secret means the payment never shows in the database: the
// last session is asked of Stripe, and a completed one blocks a second charge.
func TestCheckoutRefusesASecondSessionAfterAPaidOne(t *testing.T) {
	type try struct{ status, pay, local, want string }
	for _, tc := range []try{
		{"complete", "paid", "pending", "/quote?s=paid&t="},
		{"complete", "paid", "expired", "/quote?s=paid&t="},
		{"complete", "unpaid", "pending", "/quote?s=paid&t="},
		{"complete", "unpaid", "expired", "/quote?s=pay&t="}, // a failed delayed payment is retried
		{"open", "unpaid", "pending", "/quote?s=pay&t="},
	} {
		e := newClientEnv(t, pendingAcceptance)
		e.payment = `{"id":1,"attempt":0,"session_id":"cs_test_0","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_0","status":"` + tc.local + `","expires_at":"` +
			now().Add(time.Minute).UTC().Format(time.RFC3339) + `"}`
		e.attempts = "1"
		create := e.fetch
		e.fetch = func(a map[string]any) (string, error) {
			if a["method"] == "GET" {
				return `{"status":200,"body":"{\"id\":\"cs_test_0\",\"status\":\"` + tc.status + `\",\"payment_status\":\"` + tc.pay + `\"}"}`, nil
			}
			return create(a)
		}
		if loc := e.location(e.post("/q/checkout", e.form(nil))); loc != tc.want+e.token {
			t.Errorf("%+v: location = %q", tc, loc)
		}
		blocked := tc.want == "/quote?s=paid&t="
		if blocked && (len(e.fetches) != 1 || len(e.writes()) != 0) {
			t.Errorf("%+v: a second session was created: fetches %d, writes %v", tc, len(e.fetches), e.writes())
		}
		if !blocked && (len(e.fetches) != 2 || len(e.writes()) != 1) {
			t.Errorf("%+v: no new session: fetches %d, writes %v", tc, len(e.fetches), e.writes())
		}
	}
	// Stripe cannot be asked: nothing is created.
	e := newClientEnv(t, pendingAcceptance)
	e.payment = `{"id":1,"attempt":0,"session_id":"cs_test_0","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_0","status":"expired","expires_at":"2027-01-10T10:00:00Z"}`
	e.fetch = func(map[string]any) (string, error) { return `{"status":503,"body":""}`, nil }
	if loc := e.location(e.post("/q/checkout", e.form(nil))); loc != "/quote?s=nopay&t="+e.token || len(e.fetches) != 1 {
		t.Errorf("location = %q, fetches %d", loc, len(e.fetches))
	}
}

func TestCheckoutFailuresAreNopay(t *testing.T) {
	for name, tweak := range map[string]func(e *clientEnv){
		"no keys":   func(e *clientEnv) { e.settings = `{}` },
		"no origin": func(e *clientEnv) { e.entity = nil },
		"stripe down": func(e *clientEnv) {
			e.fetch = func(map[string]any) (string, error) { return `{"status":503,"body":"{}"}`, nil }
		},
	} {
		e := newClientEnv(t, pendingAcceptance)
		tweak(e)
		if loc := e.location(e.post("/q/checkout", e.form(nil))); loc != "/quote?s=nopay&t="+e.token {
			t.Errorf("%s: location = %q", name, loc)
		}
		if len(e.writes()) != 0 {
			t.Errorf("%s: wrote %+v", name, e.writes())
		}
		if strings.Contains(e.logsJoined(), e.token) || strings.Contains(e.logsJoined(), testStripeKey) {
			t.Errorf("%s: a log line holds a secret: %q", name, e.logsJoined())
		}
	}
	// A draft has nothing to pay yet.
	e := newClientEnv(t, draftAcceptance)
	if loc := e.location(e.post("/q/checkout", e.form(nil))); loc != "/quote?s=accept&t="+e.token || len(e.fetches) != 0 {
		t.Errorf("draft checkout: %q, fetches %d", loc, len(e.fetches))
	}
}

func TestDeclineAndAsk(t *testing.T) {
	e := newClientEnv(t, "null")
	loc := e.location(e.post("/q/decline", e.form(url.Values{"reason": {"price"}, "detail": {"too\nmuch"}})))
	if loc != "/quote?s=declined&t="+e.token {
		t.Errorf("decline location = %q", loc)
	}
	w := e.writes()
	if len(w) != 1 || w[0].sql != declineSQL || w[0].args[1] != "Declined: The price: too much" {
		t.Fatalf("decline writes = %+v", w)
	}
	if len(e.mails) != 1 || e.mails[0]["subject"] != "Quote Q-1042 declined" {
		t.Errorf("mails = %v", e.mails)
	}
	e.calls = nil
	if loc := e.location(e.post("/q/decline", e.form(url.Values{"reason": {"rude"}}))); loc != "/quote?s=decline&t="+e.token || len(e.writes()) != 0 {
		t.Errorf("bad decline reason: %q, writes %v", loc, e.writes())
	}

	e.mails = nil
	askCounts := `{"quote":1,"all":1}`
	base := e.answer
	e.answer = func(c call) (string, error) {
		if c.sql == askMailDueSQL {
			if askCounts == "fail" {
				return "", errors.New("db down")
			}
			return askCounts, nil
		}
		return base(c)
	}
	loc = e.location(e.post("/q/ask", e.form(url.Values{"text": {" Can you start in March? "}})))
	if loc != "/quote?s=asked&t="+e.token {
		t.Errorf("ask location = %q", loc)
	}
	w = e.writes()
	if len(w) != 1 || w[0].sql != askSQL || w[0].args[1] != "Asked for a change: Can you start in March?" {
		t.Fatalf("ask writes = %+v", w)
	}
	if len(e.mails) != 1 || !strings.Contains(e.mails[0]["text"].(string), "Can you start in March?") {
		t.Errorf("ask mail = %v", e.mails)
	}
	for name, counts := range map[string]string{"second on the quote": `{"quote":2,"all":2}`, "site limit": `{"quote":1,"all":21}`, "read error": "fail"} {
		askCounts = counts
		e.mails, e.calls = nil, nil
		loc := e.location(e.post("/q/ask", e.form(url.Values{"text": {"again"}})))
		if loc != "/quote?s=asked&t="+e.token || len(e.mails) != 0 || len(e.writes()) != 1 || e.writes()[0].sql != askSQL {
			t.Errorf("%s: location %q, %d mails, writes %v", name, loc, len(e.mails), e.writes())
		}
	}
	if !strings.Contains(askMailDueSQL, "count(DISTINCT e.request_id)") {
		t.Error("the site-wide ask cap must count quotes, not stored questions")
	}
	askCounts = "fail"
	e.logs = nil
	e.post("/q/ask", e.form(url.Values{"text": {"again"}}))
	if !strings.Contains(strings.Join(e.logs, "\n"), "limit unreadable") {
		t.Errorf("read error not logged: %v", e.logs)
	}
	askCounts = `{"quote":1,"all":1}`
	for name, text := range map[string]string{"empty": "  ", "long": strings.Repeat("x", 2001)} {
		e.calls = nil
		if loc := e.location(e.post("/q/ask", e.form(url.Values{"text": {text}}))); loc != "/quote?s=ask&t="+e.token || len(e.writes()) != 0 {
			t.Errorf("%s ask: %q, writes %v", name, loc, e.writes())
		}
	}
	e.calls = nil
	e.affected = func(call) int64 { return 0 }
	if loc := e.location(e.post("/q/ask", e.form(url.Values{"text": {"hi"}}))); loc != "/quote?s=closed&t="+e.token {
		t.Errorf("ask on a closed quote: %q", loc)
	}
}

func TestPublicRouteBadForms(t *testing.T) {
	e := newClientEnv(t, "null")
	r := sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/q/ask", Body: `{"t":"x"}`, Headers: map[string]string{"content-type": "application/json"}}
	if resp, _ := serve(r); resp.Status != http.StatusBadRequest {
		t.Errorf("JSON body answered %d", resp.Status)
	}
	if loc := e.location(e.post("/q/ask", url.Values{"t": {"short"}, "text": {"hi"}})); !strings.HasPrefix(loc, "/quote?") || strings.Contains(loc, "s=") {
		t.Errorf("bad token location = %q", loc)
	}
	if len(e.writes()) != 0 {
		t.Errorf("writes = %+v", e.writes())
	}
}
