package main

import (
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func ledgerBlock(text map[string]any) sdk.Block {
	c := map[string]any{"kind": "credits"}
	if text != nil {
		c["text"] = text
	}
	return sdk.Block{ID: "lp", Type: plansType, Content: c}
}

const ledgerDoc = `{"plans":[
 {"id":1,"title":"Five entries","price":9900,"currency":"GBP","credits":5,"days":30,"featured_days":0},
 {"id":2,"title":"Featured week","price":1900,"currency":"GBP","credits":0,"days":30,"featured_days":7}],
 "entry":3,"feature":1,"until":"2027-06-01T10:00:00+00:00","has_rows":true,"purchase":null}`

// ledgerEnv is a fake host that answers the session (when in) and the credits
// document. One host per test keeps the signing key stable across renders.
type ledgerEnv struct {
	*fakeHost
	in  bool
	doc string
}

func ledgerHost(t *testing.T) *ledgerEnv {
	e := &ledgerEnv{fakeHost: newFakeHost(t), doc: ledgerDoc}
	e.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "lst_sessions"):
			if e.in {
				return `{"id":7,"email":"jo@shop.example.org"}`, nil
			}
		case strings.Contains(c.sql, "FROM lst_credit_plans p"):
			return e.doc, nil
		case strings.Contains(c.sql, "FROM lst_plans p"):
			return plansDoc, nil
		}
		return "null", nil
	}
	return e
}

// view signs a view token the page accepts.
func (e *ledgerEnv) view(kind, id string) string {
	key, _ := hmacSecret()
	return signView(key, view{K: kind, M: id, X: now().Add(viewMsgTTL).Unix()})
}

func (e *ledgerEnv) render(in bool, q string, blocks ...sdk.Block) sdk.PageContext {
	e.in = in
	p := sdk.PageContext{Path: "/pricing", Query: map[string]string{}, Blocks: blocks, Cookies: map[string]string{}}
	if q != "" {
		p.Query["t"] = q
	}
	if in {
		p.Cookies["sid"] = testSID
	}
	out, _ := searchPage(p)
	return out
}

func TestLedgerPageSignedOut(t *testing.T) {
	out := ledgerHost(t).render(false, "", ledgerBlock(nil))
	html := renderSection(t, "placement_plans", out.Blocks[0].Content)
	for _, want := range []string{"Five entries", "£99", "5 entries", "30 days", "Sign in to buy credits.", "Use within 12 months"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "<form") || strings.Contains(html, "<input") || strings.Contains(html, "credits left") {
		t.Errorf("signed-out markup has a form or balance:\n%s", html)
	}
}

func TestLedgerPageSignedInForms(t *testing.T) {
	out := ledgerHost(t).render(true, "", ledgerBlock(nil))
	html := renderSection(t, "placement_plans", out.Blocks[0].Content)
	for _, want := range []string{`name="cplan" value="1"`, `name="cplan" value="2"`, `name="addon" value="2"`, `name="c"`, `name="b"`,
		"3 credits left. Use them by 1 June 2027.", "1 featured upgrade left."} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "name=\"price\"") || strings.Contains(html, "name=\"amount\"") {
		t.Errorf("form sends a price:\n%s", html)
	}
}

func TestLedgerPageLeaveOnlyForOwnOpenPurchase(t *testing.T) {
	e := ledgerHost(t)
	tok := e.view("leave_credits", "9")
	doc := func(purchase string) string {
		return strings.Replace(ledgerDoc, `"purchase":null`, `"purchase":`+purchase, 1)
	}
	cases := map[string]bool{
		`{"status":"open","checkout_url":"https://checkout.stripe.com/c/pay/cs_1"}`: true,
		`{"status":"paid","checkout_url":"https://checkout.stripe.com/c/pay/cs_1"}`: false,
		`{"status":"open","checkout_url":"https://evil.example.org/x"}`:             false,
		`null`: false,
	}
	for purchase, want := range cases {
		e.doc = doc(purchase)
		out := e.render(true, tok, ledgerBlock(nil))
		html := renderSection(t, "placement_plans", out.Blocks[0].Content)
		if got := strings.Contains(html, "https://checkout.stripe.com/c/pay/cs_1"); got != want {
			t.Errorf("%s: leave link = %v, want %v", purchase, got, want)
		}
	}
}

func TestLedgerPagePaidAndCancelWords(t *testing.T) {
	e := ledgerHost(t)
	paid := e.view("credits_paid", "9")
	for status, want := range map[string]string{"paid": "Payment received.", "open": "being confirmed"} {
		e.doc = strings.Replace(ledgerDoc, `"purchase":null`, `"purchase":{"status":"`+status+`","checkout_url":""}`, 1)
		out := e.render(true, paid, ledgerBlock(nil))
		if html := renderSection(t, "placement_plans", out.Blocks[0].Content); !strings.Contains(html, want) {
			t.Errorf("%s: html lacks %q:\n%s", status, want, html)
		}
	}
	e.doc = ledgerDoc
	out := e.render(true, e.view("credits_cancel", "9"), ledgerBlock(nil))
	if html := renderSection(t, "placement_plans", out.Blocks[0].Content); !strings.Contains(html, "Nothing was charged.") {
		t.Errorf("cancel html:\n%s", html)
	}
}

func TestLedgerPageFreeFirstNote(t *testing.T) {
	// the setting is off by default: no note even for a contributor without rows
	e := ledgerHost(t)
	e.doc = strings.Replace(ledgerDoc, `"has_rows":true`, `"has_rows":false`, 1)
	out := e.render(true, "", ledgerBlock(nil))
	if l, _ := out.Blocks[0].Content["lst"].(map[string]any); l["free_first"] != nil {
		t.Errorf("free_first note without the setting: %v", l["free_first"])
	}
	if got := ledgerPlanViews(nil, ledgerText, true); len(got) != 0 {
		t.Errorf("no plans = %v", got)
	}
}

func TestLedgerPageWordsOverride(t *testing.T) {
	out := ledgerHost(t).render(false, "", ledgerBlock(map[string]any{"title": "Buy packs"}))
	if html := renderSection(t, "placement_plans", out.Blocks[0].Content); !strings.Contains(html, "Buy packs") {
		t.Errorf("html lacks the override:\n%s", html)
	}
}

func TestLedgerBlockIsNotFilledAsPlans(t *testing.T) {
	e := ledgerHost(t)
	out := e.render(false, "", ledgerBlock(nil), plansBlock(nil))
	if l, _ := out.Blocks[0].Content["lst"].(map[string]any); l["kind"] != "credits" || l["plans"] != nil {
		t.Errorf("credits lst = %v", l)
	}
	if l, _ := out.Blocks[1].Content["lst"].(map[string]any); l == nil || l["plans"] == nil {
		t.Errorf("placement block lst = %v", l)
	}
	for _, c := range e.dbCalls() {
		if strings.Contains(c.sql, "FROM lst_plans p") && !strings.Contains(c.sql, "lst_placements") {
			t.Errorf("unexpected plans query: %s", c.sql)
		}
	}
}

func TestLedgerPageFailsOpen(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"} }
	p := sdk.PageContext{Path: "/pricing", Query: map[string]string{}, Blocks: []sdk.Block{ledgerBlock(nil)}, Cookies: map[string]string{}}
	out, _ := searchPage(p)
	if out.Blocks[0].Content["lst"] != nil {
		t.Errorf("lst set on a database error: %v", out.Blocks[0].Content["lst"])
	}
}

func TestLedgerSectionHasNoCardField(t *testing.T) {
	out := ledgerHost(t).render(true, "", ledgerBlock(nil))
	html := strings.ToLower(renderSection(t, "placement_plans", out.Blocks[0].Content))
	for _, bad := range []string{"cvc", "card-number", "cardnumber", "name=\"card", "<script", "style="} {
		if strings.Contains(html, bad) {
			t.Errorf("markup has %q", bad)
		}
	}
}

func TestLedgerBalanceLinesSingular(t *testing.T) {
	until := time.Date(2027, 3, 4, 0, 0, 0, 0, time.UTC)
	words := ledgerWords(ledgerBlock(nil))
	one := ledgerBalanceLines(ledgerPageData{Entry: 1, Feature: 1, Until: &until}, words)
	if len(one) != 2 || one[0] != "1 credit left. Use it by 4 March 2027." || one[1] != "1 featured upgrade left." {
		t.Errorf("singular lines = %q", one)
	}
	three := ledgerBalanceLines(ledgerPageData{Entry: 3, Feature: 2, Until: &until}, words)
	if len(three) != 2 || three[0] != "3 credits left. Use them by 4 March 2027." || three[1] != "2 featured upgrades left." {
		t.Errorf("plural lines = %q", three)
	}
	custom := ledgerWords(ledgerBlock(map[string]any{"balance_one": "One pack left until %s."}))
	got := ledgerBalanceLines(ledgerPageData{Entry: 1, Until: &until}, custom)
	if len(got) != 1 || got[0] != "One pack left until 4 March 2027." {
		t.Errorf("override lines = %q", got)
	}
}
