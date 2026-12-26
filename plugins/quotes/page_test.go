package main

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func pageReq(e *clientEnv, query map[string]string) sdk.PageContext {
	q := map[string]string{"t": e.token}
	for k, v := range query {
		q[k] = v
	}
	return sdk.PageContext{Path: "/quote", Query: q, Blocks: []sdk.Block{
		{ID: "intro", Type: "text"},
		{ID: "slot", Type: "placeholder", Title: "Quote", Fields: map[string]any{"anchor": "quotes"}},
	}}
}

func pageContent(t *testing.T, p sdk.PageContext) map[string]any {
	t.Helper()
	if len(p.Blocks) != 2 || p.Blocks[0].ID != "intro" || p.Blocks[1].ID != "slot" || p.Blocks[1].Type != "quotes_quote" {
		t.Fatalf("blocks = %+v", p.Blocks)
	}
	return p.Blocks[1].Content
}

func TestPageFilterSkipsOtherPaths(t *testing.T) {
	h := newFakeHost(t)
	for _, path := range []string{"/", "/quote/extra", "/coverage/extra"} {
		in := sdk.PageContext{Path: path, Query: map[string]string{"t": "x"}}
		out, err := pageFilter(in)
		if err != nil || out.Path != path || len(out.Blocks) != 0 {
			t.Errorf("%s: %+v, %v", path, out, err)
		}
	}
	if len(h.dbCalls()) != 0 || len(h.other) != 0 {
		t.Errorf("host calls on other paths: db %d, other %v", len(h.dbCalls()), h.other)
	}
}

func TestPageFilterFailsOpen(t *testing.T) {
	e := newClientEnv(t, draftAcceptance)
	in := pageReq(e, nil)
	callHost = func(string, any, any) error { panic("host exploded") }
	out, err := pageFilter(in)
	if err != nil || out.Blocks[1].Type != "placeholder" {
		t.Errorf("after a panic: %+v, %v", out.Blocks, err)
	}
	callHost = func(string, any, any) error { return errors.New("down") }
	out, err = pageFilter(in)
	if err != nil || out.Blocks[1].Type != "placeholder" {
		t.Errorf("after a host error: %+v, %v", out.Blocks, err)
	}
}

func TestPageBadLinks(t *testing.T) {
	e := newClientEnv(t, draftAcceptance)
	// A malformed token never reaches the database.
	out, _ := pageFilter(pageReq(e, map[string]string{"t": "short"}))
	if c := pageContent(t, out); c["state"] != "bad_link" || c["banner_title"] != "This link does not work" {
		t.Errorf("content = %v", c)
	}
	if len(e.dbCalls()) != 0 {
		t.Error("a malformed token caused a db call")
	}
	// An unknown token is a bad link too.
	e.answer = func(call) (string, error) { return "null", nil }
	out, _ = pageFilter(pageReq(e, nil))
	if c := pageContent(t, out); c["state"] != "bad_link" {
		t.Errorf("content = %v", c)
	}
	// With no placeholder the block is appended.
	in := pageReq(e, nil)
	in.Blocks = nil
	out, _ = pageFilter(in)
	if len(out.Blocks) != 1 || out.Blocks[0].ID != "quotes-main" || out.Blocks[0].Type != "quotes_quote" {
		t.Errorf("blocks = %+v", out.Blocks)
	}
}

func TestPageStates(t *testing.T) {
	e := newClientEnv(t, "null")
	state := func(q map[string]string) string {
		out, _ := pageFilter(pageReq(e, q))
		return pageContent(t, out)["state"].(string)
	}
	if got := state(nil); got != "quote" {
		t.Errorf("state = %q", got)
	}
	if got := state(map[string]string{"s": "ask"}); got != "ask" {
		t.Errorf("state = %q", got)
	}
	if got := state(map[string]string{"s": "bogus"}); got != "quote" {
		t.Errorf("unknown s: state = %q", got)
	}
	e.status = "lost"
	if got := state(nil); got != "closed" {
		t.Errorf("lost: state = %q", got)
	}

	// Expired by the clock: no form.
	e = newClientEnv(t, "null")
	fixedNow(t, time.Date(2027, 1, 15, 0, 30, 0, 0, time.UTC))
	out, _ := pageFilter(pageReq(e, nil))
	c := pageContent(t, out)
	if c["state"] != "expired" || c["show_quote_form"] != false || c["show_accept"] != false {
		t.Errorf("expired content = %v", c)
	}
}

func TestPageSupersededViewShowsNoForm(t *testing.T) {
	e := newClientEnv(t, "null")
	old := briefVersion()
	old.Version, old.Hash = 1, strings.Repeat("a", 64)
	prev := e.answer
	e.answer = func(c call) (string, error) {
		if c.sql == sentVersionSQL {
			b, _ := json.Marshal(old)
			return string(b), nil
		}
		return prev(c)
	}
	out, _ := pageFilter(pageReq(e, map[string]string{"v": "1"}))
	c := pageContent(t, out)
	if c["state"] != "superseded_view" || c["show_quote_form"] != false || c["show_accept"] != false || c["form_version"] != "1" {
		t.Errorf("content = %v", c)
	}
	html := renderSection(t, "quotes_quote", c)
	if len(formActions(html)) != 0 || !strings.Contains(html, "See the current quote") {
		t.Errorf("superseded page has a form or no link: %s", html)
	}
}

func TestPagePayLinkNeedsTimeLeft(t *testing.T) {
	e := newClientEnv(t, pendingAcceptance)
	e.payment = `{"status":"pending","checkout_url":"https://checkout.stripe.com/c/pay/cs_test_1","amount_minor":171360,"currency":"GBP","expires_at":"2027-01-10T12:50:00Z"}`
	out, _ := pageFilter(pageReq(e, nil))
	if c := pageContent(t, out); c["state"] != "pay" || c["pay_href"] != "https://checkout.stripe.com/c/pay/cs_test_1" {
		t.Errorf("content = %v", c)
	}
	e.payment = strings.Replace(e.payment, "12:50", "12:03", 1)
	out, _ = pageFilter(pageReq(e, nil))
	if c := pageContent(t, out); c["state"] != "nopay" || c["retry"] != true || c["pay_href"] != nil {
		t.Errorf("a nearly over session: %v", c)
	}
	out, _ = pageFilter(pageReq(e, map[string]string{"s": "paid"}))
	if c := pageContent(t, out); c["state"] != "paid_wait" {
		t.Errorf("after paying: %v", c)
	}
}

func TestPagePendingPastValidUntilIsExpired(t *testing.T) {
	e := newClientEnv(t, pendingAcceptance)
	fixedNow(t, time.Date(2027, 1, 15, 0, 30, 0, 0, time.UTC))
	out, _ := pageFilter(pageReq(e, nil))
	if c := pageContent(t, out); c["state"] != "expired" || c["retry"] != false {
		t.Errorf("pending past valid_until: %v", c)
	}
}

func TestPageDepositReceivedNeedsPayment(t *testing.T) {
	const unpaid = `{"id":3,"version":2,"state":"pending","ticked":[4]}`
	const paid = `{"id":3,"version":2,"state":"accepted","ticked":[4],"typed_name":"Sam Lee","accepted_at":"2027-01-10T12:00:00Z","paid_at":"2027-01-10T12:05:00Z"}`
	for _, tc := range []struct {
		name, acc string
		want      bool
	}{{"owner accepted, no acceptance", "null", false}, {"pending", unpaid, false}, {"paid", paid, true}} {
		e := newClientEnv(t, tc.acc)
		e.status = "accepted"
		out, _ := pageFilter(pageReq(e, nil))
		c := pageContent(t, out)
		html := renderSection(t, "quotes_quote", c)
		if c["state"] != "accepted" || strings.Contains(html, " received.</p>") != tc.want || strings.Contains(html, "Receipt sent to") {
			t.Errorf("%s: state %v, deposit received shown = %v", tc.name, c["state"], !tc.want)
		}
		if !tc.want && strings.Contains(html, "Signed ") && c["typed_name"] == "" {
			t.Errorf("%s: empty typed name shown", tc.name)
		}
	}
}

// TestAcceptStoresTextShown (ISC-7): the notice and the early start text the
// customer saw are the ones the acceptance stores.
func TestAcceptStoresTextShown(t *testing.T) {
	e := newClientEnv(t, draftAcceptance)
	notice := "Your right to cancel is 14 days.\nThe form is attached."
	e.version.Notice = notice
	e.settings = strings.Replace(e.settings, `"early_start_request":true`, `"early_start_request":true,"early_start_text":"Please start early, I accept I pay for work done."`, 1)
	out, _ := pageFilter(pageReq(e, map[string]string{"s": "accept"}))
	c := pageContent(t, out)
	shownNotice, _ := c["notice"].(string)
	shownEarly, _ := c["early_start_text"].(string)
	if shownNotice != notice || shownEarly != "Please start early, I accept I pay for work done." {
		t.Fatalf("shown = %q, %q", shownNotice, shownEarly)
	}

	e.post("/q/accept", e.form(url.Values{"op": {"accept"}, "name": {"Sam Lee"}, "terms": {"on"}, "early_start": {"on"}}))
	var accept call
	for _, w := range e.writes() {
		if w.sql == acceptSQL {
			accept = w
		}
	}
	if len(accept.args) != 13 {
		t.Fatalf("accept call = %+v", accept)
	}
	if accept.args[5] != "Sam Lee" || accept.args[6] != true || accept.args[2] != e.version.Hash {
		t.Errorf("name, early start, hash = %v, %v, %v", accept.args[5], accept.args[6], accept.args[2])
	}
	if accept.args[7] != shownEarly || accept.args[8] != shownNotice {
		t.Errorf("stored texts = %q, %q", accept.args[7], accept.args[8])
	}
	if at, ok := accept.args[12].(time.Time); !ok || at.Format(time.RFC3339) != "2027-01-10T12:00:00Z" {
		t.Errorf("accepted_at = %v", accept.args[12])
	}
}

func TestQuoteHeadingQtyAndReviewLabel(t *testing.T) {
	at := time.Date(2027, 1, 5, 12, 0, 0, 0, time.UTC)
	view := briefVersion()
	view.Lines[1].QtyH, view.Lines[1].UnitPriceMinor = 11000, 6800
	content := func(cq *clientQuote) map[string]any {
		cq.Latest = view
		return quoteContent(cq, settings{}, "tok", "", view, at, "UTC")
	}

	c := content(&clientQuote{Ref: "Q-7", EventDate: "2027-06-12", EventSpace: "Great Hall"})
	if c["heading"] != "Saturday 12 June 2027, Great Hall" {
		t.Errorf("heading = %v", c["heading"])
	}
	if c["review_label"] != "Accept this quote" {
		t.Errorf("review_label = %v", c["review_label"])
	}
	lines := c["lines"].([]map[string]any)
	if lines[1]["qty_text"] != "110 x £68" || lines[0]["qty_text"] != "" {
		t.Errorf("qty_text = %q, %q", lines[1]["qty_text"], lines[0]["qty_text"])
	}
	if c := content(&clientQuote{Ref: "Q-7", EventDate: "2027-06-12"}); c["heading"] != "Saturday 12 June 2027" {
		t.Errorf("heading without space = %v", c["heading"])
	}
	if c := content(&clientQuote{Ref: "Q-7"}); c["heading"] != "Quote Q-7" {
		t.Errorf("fallback heading = %v", c["heading"])
	}
	hold := &holdView{Date: "2027-06-12", ResourceName: "Great Hall", State: "held", ExpiresAt: "2027-02-01T00:00:00Z"}
	c = content(&clientQuote{Ref: "Q-7", Hold: hold})
	if c["heading"] != "Saturday 12 June 2027, Great Hall" || c["review_label"] != "Accept and secure the date" {
		t.Errorf("held content = %v / %v", c["heading"], c["review_label"])
	}
	c["show_accept"] = true
	html := renderSection(t, "quotes_quote", c)
	for _, want := range []string{`autocomplete="name"`, "<thead>", "110 x £68", "Accept and secure the date", "<h2 class=\"hm-quotes-event\">"} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %q", want)
		}
	}
}
