package main

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// quoteDoc is a loadQuote answer. draft and latest are JSON objects or "null".
func quoteDoc(email, status, draft, latest string) string {
	return fmt.Sprintf(`{"id":7,"ref":"Q-1042","request_id":3,"request_status":%q,"customer_name":"Ada Lovelace","customer_email":%q,
"mailed_at":"","mailed_version":null,"draft":%s,"latest":%s,"sent":[]}`, status, email, draft, latest)
}

const oneLineDraft = `{"version":1,"rev":2,"valid_until":"","deposit_rule":"","lines":[{"position":0,"description":"Blueprint","qty_h":100,"unit":"","unit_price_minor":680000}]}`

// quoteHost fakes a site that can send quotes; doc is what loadQuote reads.
func quoteHost(t *testing.T, doc string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"currency":"GBP","tax_rate_bp":2000}`
	h.entity = func(map[string]any) (string, error) { return `{"url":"https://shop.example.com/quote"}`, nil }
	h.siteInfo = `{"title":"Acme","time_zone":"UTC"}`
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "'ref', q.prefix") {
			return doc, nil
		}
		return "null", nil
	}
	return h
}

func quoteExecs(h *fakeHost) (n int) {
	for _, c := range h.dbCalls() {
		if c.fn == sdk.FnDBExec {
			n++
		}
	}
	return n
}

func sendReq(user *sdk.HTTPUser, rev int) sdk.HTTPRequest {
	return req(user, "7", fmt.Sprintf(`{"rev":%d}`, rev))
}

var tokenInText = regexp.MustCompile(`/quote\?t=([A-Za-z0-9_-]{43})`)

func TestQuoteSendNeedsEmailBeforeAnyWrite(t *testing.T) {
	h := quoteHost(t, quoteDoc("", "new", oneLineDraft, "null"))
	resp := serveQuoteSend(sendReq(owner, 2))
	if resp.Status != http.StatusConflict || replyMap(t, resp)["error"] != "Add the customer's email before sending the quote." {
		t.Fatalf("reply = %d %s", resp.Status, resp.Body)
	}
	if quoteExecs(h) != 0 || len(h.mails) != 0 {
		t.Fatalf("a write or a mail happened: exec %d mails %d", quoteExecs(h), len(h.mails))
	}
}

func TestQuoteSendFreezesAndMails(t *testing.T) {
	h := quoteHost(t, quoteDoc("ada@example.com", "new", oneLineDraft, "null"))
	resp := serveQuoteSend(sendReq(editor, 2))
	if resp.Status != 200 {
		t.Fatalf("reply = %d %s", resp.Status, resp.Body)
	}
	m := replyMap(t, resp)
	if m["ok"] != true || m["version"] != 1.0 || m["ref"] != "Q-1042" {
		t.Errorf("reply = %v", m)
	}
	if len(h.mails) != 1 || h.mails[0]["subject"] != "Your quote Q-1042 from Acme" {
		t.Fatalf("mails = %v", h.mails)
	}
	if to, _ := h.mails[0]["to"].([]string); len(to) != 1 || to[0] != "ada@example.com" {
		t.Errorf("recipient = %v", h.mails[0]["to"])
	}
	text, _ := h.mails[0]["text"].(string)
	mm := tokenInText.FindStringSubmatch(text)
	if mm == nil || !strings.Contains(text, "https://shop.example.com/quote?t=") {
		t.Fatalf("mail text = %q", text)
	}
	token := mm[1]
	var freeze *call
	for i, c := range h.dbCalls() {
		if c.sql == freezeSQL {
			freeze = &h.dbCalls()[i]
		}
	}
	if freeze == nil {
		t.Fatal("no freeze statement")
	}
	if freeze.args[18] != hashToken(token) {
		t.Errorf("token hash argument = %v", freeze.args[18])
	}
	if freeze.args[2] != "new" || freeze.args[1] != 2 || freeze.args[5] != "GBP" {
		t.Errorf("freeze args = %v", freeze.args)
	}
	// The raw token reaches the mail only: not the reply, a log or a db argument.
	if strings.Contains(resp.Body, token) {
		t.Error("reply holds the token")
	}
	for _, l := range h.logs {
		if strings.Contains(l, token) {
			t.Error("a log line holds the token")
		}
	}
	for _, c := range h.dbCalls() {
		if strings.Contains(fmt.Sprint(c.args), token) {
			t.Errorf("a db argument holds the token: %.60s", c.sql)
		}
	}
	if h.dbCalls()[len(h.dbCalls())-1].sql != markMailedSQL {
		t.Error("mailed flag not set last")
	}
}

func TestQuoteSendTotalsFrozenFromSettings(t *testing.T) {
	h := quoteHost(t, quoteDoc("a@b.c", "new", oneLineDraft, "null"))
	serveQuoteSend(sendReq(owner, 2))
	for _, c := range h.dbCalls() {
		if c.sql == freezeSQL {
			// 6800.00 at 20%: subtotal 680000, tax 136000, total 816000, deposit 20% = 163200.
			if c.args[10] != int64(680000) || c.args[11] != int64(136000) || c.args[12] != int64(816000) || c.args[13] != int64(163200) {
				t.Errorf("amounts = %v", c.args[10:14])
			}
			if c.args[14] != "percent" || c.args[8] != "" || c.args[17] == "" {
				t.Errorf("deposit rule/terms/hash = %v %v %v", c.args[14], c.args[8], c.args[17])
			}
			return
		}
	}
	t.Fatal("no freeze statement")
}

func TestQuoteSendMailFailureIsPlain(t *testing.T) {
	h := quoteHost(t, quoteDoc("a@b.c", "new", oneLineDraft, "null"))
	h.mailErr = &sdk.HostError{Code: sdk.ErrRateLimited}
	resp := serveQuoteSend(sendReq(owner, 2))
	want := "The quote is saved as sent (version 1) but the email did not go out: the hourly mail limit is reached. Press Send again to retry."
	if resp.Status != http.StatusServiceUnavailable || replyMap(t, resp)["error"] != want {
		t.Fatalf("reply = %d %s", resp.Status, resp.Body)
	}
	for _, c := range h.dbCalls() {
		if c.sql == markMailedSQL {
			t.Error("mailed flag set after a failed mail")
		}
	}
}

func TestQuoteSendRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		doc, want string
		rev       int
		noPage    bool
	}{
		"stale revision":  {quoteDoc("a@b.c", "new", oneLineDraft, "null"), msgQuoteChanged, 1, false},
		"accepted":        {quoteDoc("a@b.c", "accepted", oneLineDraft, "null"), "A accepted request cannot move to quoted.", 2, false},
		"no lines":        {quoteDoc("a@b.c", "new", `{"version":1,"rev":2,"lines":[]}`, "null"), "Add at least one line before sending the quote.", 2, false},
		"nothing to send": {quoteDoc("a@b.c", "new", "null", "null"), "Nothing to send yet.", 2, false},
		"past date":       {quoteDoc("a@b.c", "new", strings.Replace(oneLineDraft, `"valid_until":""`, `"valid_until":"2001-01-01"`, 1), "null"), "The valid-until date is in the past.", 2, false},
		"negative total":  {quoteDoc("a@b.c", "new", strings.Replace(oneLineDraft, `680000`, `-680000`, 1), "null"), "The quote total cannot be negative.", 2, false},
		"no quote page":   {quoteDoc("a@b.c", "new", oneLineDraft, "null"), msgNeedQuotePage, 2, true},
	} {
		h := quoteHost(t, c.doc)
		if c.noPage {
			h.entity = nil
		}
		resp := serveQuoteSend(sendReq(owner, c.rev))
		if resp.Status != http.StatusConflict || replyMap(t, resp)["error"] != c.want {
			t.Errorf("%s: reply = %d %s, want %q", name, resp.Status, resp.Body, c.want)
		}
		if quoteExecs(h) != 0 || len(h.mails) != 0 {
			t.Errorf("%s: wrote or mailed", name)
		}
	}
}

func TestQuoteResendMailsLatestWithFreshToken(t *testing.T) {
	latest := `{"version":2,"rev":3,"sent_at":"2026-12-01T10:00:00Z","valid_until":"2099-01-07","lines":[]}`
	h := quoteHost(t, quoteDoc("a@b.c", "quoted", "null", latest))
	resp := serveQuoteSend(sendReq(owner, 0))
	if resp.Status != 200 || replyMap(t, resp)["version"] != 2.0 {
		t.Fatalf("reply = %d %s", resp.Status, resp.Body)
	}
	var sawFreeze, sawRotate bool
	for _, c := range h.dbCalls() {
		sawFreeze = sawFreeze || c.sql == freezeSQL
		sawRotate = sawRotate || c.sql == rotateTokenSQL
	}
	if sawFreeze || !sawRotate || len(h.mails) != 1 {
		t.Errorf("freeze %v rotate %v mails %d", sawFreeze, sawRotate, len(h.mails))
	}
	if text, _ := h.mails[0]["text"].(string); !strings.Contains(text, "Valid until 7 January 2099.") {
		t.Errorf("text = %q", text)
	}
}

func TestQuoteResendRefusesExpiredQuote(t *testing.T) {
	latest := `{"version":2,"rev":3,"sent_at":"2001-01-01T10:00:00Z","valid_until":"2001-01-07","lines":[]}`
	h := quoteHost(t, quoteDoc("a@b.c", "quoted", "null", latest))
	resp := serveQuoteSend(sendReq(owner, 0))
	if resp.Status != http.StatusConflict || replyMap(t, resp)["error"] != "This quote has expired. Edit it to send a new version." {
		t.Fatalf("reply = %d %s", resp.Status, resp.Body)
	}
	if quoteExecs(h) != 0 || len(h.mails) != 0 {
		t.Error("an expired quote was rotated or mailed")
	}
}

func TestQuoteHandlersRefuseGuests(t *testing.T) {
	h := newFakeHost(t)
	for _, f := range []func(sdk.HTTPRequest) sdk.HTTPResponse{serveQuoteCreate, serveQuote, serveQuoteSave, serveQuoteSend} {
		if resp := f(req(nil, "7", `{}`)); resp.Status != http.StatusForbidden {
			t.Errorf("guest got %d", resp.Status)
		}
	}
	if len(h.dbCalls()) != 0 || len(h.other) != 0 {
		t.Error("a guest caused host calls")
	}
}

func saveBody(rev int, lines string, extra string) string {
	return fmt.Sprintf(`{"rev":%d,"valid_until":"","deposit":{"rule":""},"lines":%s%s}`, rev, lines, extra)
}

func TestQuoteSaveValidation(t *testing.T) {
	ok := `{"description":"A","qty_h":100,"unit":"","unit_price_minor":1000,"optional":false,"ticked":false}`
	many := "[" + strings.TrimSuffix(strings.Repeat(ok+",", 51), ",") + "]"
	for name, body := range map[string]string{
		"51 lines":        saveBody(1, many, ""),
		"no lines":        saveBody(1, `[]`, ""),
		"long text":       saveBody(1, `[{"description":"`+strings.Repeat("x", 201)+`","qty_h":100,"unit_price_minor":1}]`, ""),
		"blank text":      saveBody(1, `[{"description":"  ","qty_h":100,"unit_price_minor":1}]`, ""),
		"zero qty":        saveBody(1, `[{"description":"a","qty_h":0,"unit_price_minor":1}]`, ""),
		"huge price":      saveBody(1, `[{"description":"a","qty_h":100,"unit_price_minor":20000000000}]`, ""),
		"ticked":          saveBody(1, `[{"description":"a","qty_h":100,"unit_price_minor":1,"ticked":true}]`, ""),
		"bad date":        strings.Replace(saveBody(1, `[`+ok+`]`, ""), `"valid_until":""`, `"valid_until":"2027-13-01"`, 1),
		"past date":       strings.Replace(saveBody(1, `[`+ok+`]`, ""), `"valid_until":""`, `"valid_until":"2001-01-01"`, 1),
		"bad deposit":     strings.Replace(saveBody(1, `[`+ok+`]`, ""), `"rule":""`, `"rule":"half"`, 1),
		"percent 101":     strings.Replace(saveBody(1, `[`+ok+`]`, ""), `"rule":""`, `"rule":"percent","percent":101`, 1),
		"unknown key":     saveBody(1, `[`+ok+`]`, `,"x":1`),
		"oversized":       saveBody(1, `[`+ok+`]`, `,"pad":"`+strings.Repeat("x", maxQuoteBody)+`"`),
		"too large total": saveBody(1, `[{"description":"a","qty_h":10000,"unit_price_minor":10000000000},{"description":"b","qty_h":10000,"unit_price_minor":10000000000}]`, ""),
	} {
		h := quoteHost(t, quoteDoc("a@b.c", "new", oneLineDraft, "null"))
		resp := serveQuoteSave(req(owner, "7", body))
		if resp.Status != http.StatusBadRequest {
			t.Errorf("%s: status %d body %s", name, resp.Status, resp.Body)
		}
		if quoteExecs(h) != 0 {
			t.Errorf("%s: wrote", name)
		}
	}
	if m := replyMap(t, serveQuoteSave(req(owner, "7", saveBody(1, many, "")))); m["error"] != "A quote needs 1 to 50 lines." {
		t.Errorf("message = %v", m["error"])
	}
	if m := replyMap(t, serveQuoteSave(req(owner, "7", saveBody(1, `[{"description":"a","qty_h":10000,"unit_price_minor":10000000000},{"description":"b","qty_h":10000,"unit_price_minor":10000000000}]`, "")))); m["error"] != msgTooLarge {
		t.Errorf("too large message = %v", m["error"])
	}
}

func TestQuoteSaveStaleAndSaved(t *testing.T) {
	ok := `[{"description":" A ","qty_h":100,"unit":"h","unit_price_minor":1000}]`
	h := quoteHost(t, quoteDoc("a@b.c", "new", oneLineDraft, "null"))
	h.affected = func(call) int64 { return 0 }
	resp := serveQuoteSave(req(owner, "7", saveBody(1, ok, "")))
	if resp.Status != http.StatusConflict || replyMap(t, resp)["error"] != msgQuoteChanged {
		t.Fatalf("stale = %d %s", resp.Status, resp.Body)
	}
	h.affected = nil
	resp = serveQuoteSave(req(owner, "7", saveBody(2, ok, "")))
	m := replyMap(t, resp)
	if resp.Status != 200 || m["ref"] != "Q-1042" || m["currency"] != "GBP" {
		t.Fatalf("saved = %d %s", resp.Status, resp.Body)
	}
	draft := m["draft"].(map[string]any)
	if lines := draft["lines"].([]any); lines[0].(map[string]any)["line_total_minor"] != 680000.0 {
		t.Errorf("line total = %v", lines[0])
	}
	if tt := draft["totals"].(map[string]any); tt["total_minor"] != 816000.0 || tt["deposit_minor"] != 163200.0 {
		t.Errorf("totals = %v", tt)
	}
	for _, c := range h.dbCalls() {
		if c.sql == saveDraftSQL && !strings.Contains(c.args[6].(string), `"description":"A"`) {
			t.Errorf("description not trimmed: %v", c.args[6])
		}
	}
}

func TestQuoteCreate(t *testing.T) {
	for status, want := range map[string]int{"new": 200, "quoted": 200, "done": 409, "lost": 409, "": 404} {
		h := newFakeHost(t)
		h.settings = `{"quote_prefix":"X-"}`
		h.answer = func(c call) (string, error) {
			switch c.sql {
			case statusReadSQL:
				return fmt.Sprintf("%q", status), nil
			case quoteIDByRequestSQL:
				return "7", nil
			}
			return "null", nil
		}
		resp := serveQuoteCreate(req(editor, "3", ""))
		if resp.Status != want {
			t.Errorf("status %q: %d %s", status, resp.Status, resp.Body)
		}
		if want == 200 {
			if m := replyMap(t, resp); m["id"] != 7.0 {
				t.Errorf("reply = %v", m)
			}
			if h.dbCalls()[1].sql != createQuoteSQL || h.dbCalls()[1].args[1] != "X-" {
				t.Errorf("create call = %+v", h.dbCalls()[1])
			}
		} else if quoteExecs(h) != 0 {
			t.Errorf("status %q wrote", status)
		}
	}
}

func TestQuoteReadReply(t *testing.T) {
	quoteHost(t, quoteDoc("", "new", oneLineDraft, "null"))
	resp := serveQuote(req(owner, "7", ""))
	m := replyMap(t, resp)
	cs := m["can_send"].(map[string]any)
	if resp.Status != 200 || cs["ok"] != false || cs["reason"] != msgNeedEmail || m["defaults"].(map[string]any)["deposit_percent"] != 20.0 {
		t.Fatalf("reply = %s", resp.Body)
	}
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "null", nil }
	if resp := serveQuote(req(owner, "7", "")); resp.Status != 404 {
		t.Errorf("missing quote = %d", resp.Status)
	}
}

// olderHost is a quoteHost whose open-sessions query answers ids.
func olderHost(t *testing.T, ids string) *fakeHost {
	h := quoteHost(t, quoteDoc("ada@example.com", "new", oneLineDraft, "null"))
	h.settings = `{"currency":"GBP","tax_rate_bp":2000,"stripe_secret_key":"` + testStripeKey + `"}`
	base := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == olderSessionsSQL {
			return ids, nil
		}
		return base(c)
	}
	return h
}

func TestQuoteSendExpiresOlderSessions(t *testing.T) {
	h := olderHost(t, `["cs_old1"]`)
	h.fetch = func(map[string]any) (string, error) { return `{"status":200,"body":"{}"}`, nil }
	if resp := serveQuoteSend(sendReq(owner, 2)); resp.Status != 200 {
		t.Fatalf("reply = %d %s", resp.Status, resp.Body)
	}
	if len(h.fetches) != 1 || !strings.HasSuffix(fmt.Sprint(h.fetches[0]["url"]), "/v1/checkout/sessions/cs_old1/expire") {
		t.Fatalf("fetches = %v", h.fetches)
	}
	for _, c := range h.dbCalls() {
		if c.sql == olderSessionsSQL && (c.args[0] != int64(7) || c.args[1] != 1) {
			t.Errorf("older sessions args = %v", c.args)
		}
	}
}

func TestQuoteSendSurvivesExpireFailure(t *testing.T) {
	h := olderHost(t, `["cs_old1"]`)
	h.fetch = func(map[string]any) (string, error) { return `{"status":400,"body":"{}"}`, nil }
	if resp := serveQuoteSend(sendReq(owner, 2)); resp.Status != 200 || len(h.mails) != 1 {
		t.Fatalf("reply = %d %s mails %d", resp.Status, resp.Body, len(h.mails))
	}
	found := false
	for _, l := range h.logs {
		found = found || strings.Contains(l, "not closed")
	}
	if !found {
		t.Errorf("logs = %v", h.logs)
	}
}

func TestQuoteSendWithoutStripeKeyClosesNothing(t *testing.T) {
	h := olderHost(t, `["cs_old1"]`)
	h.settings = `{"currency":"GBP","tax_rate_bp":2000}`
	if resp := serveQuoteSend(sendReq(owner, 2)); resp.Status != 200 {
		t.Fatalf("reply = %d %s", resp.Status, resp.Body)
	}
	if len(h.fetches) != 0 {
		t.Errorf("fetches = %v", h.fetches)
	}
}

func TestQuoteResendLeavesSessionsAlone(t *testing.T) {
	latest := `{"version":2,"rev":3,"sent_at":"2026-12-01T10:00:00Z","valid_until":"2099-01-07","lines":[]}`
	h := quoteHost(t, quoteDoc("a@b.c", "quoted", "null", latest))
	serveQuoteSend(sendReq(owner, 0))
	for _, c := range h.dbCalls() {
		if c.sql == olderSessionsSQL {
			t.Error("resend looked for older sessions")
		}
	}
}

func TestQuoteSendClosesOlderSessionsAfterMail(t *testing.T) {
	ids := make([]string, maxOlderSessions+2)
	for i := range ids {
		ids[i] = fmt.Sprintf("%q", fmt.Sprintf("cs_%02d", i))
	}
	h := olderHost(t, "["+strings.Join(ids, ",")+"]")
	early := false
	h.fetch = func(map[string]any) (string, error) {
		early = early || len(h.mails) == 0
		return `{"status":200,"body":"{}"}`, nil
	}
	if resp := serveQuoteSend(sendReq(owner, 2)); resp.Status != 200 {
		t.Fatalf("reply = %d %s", resp.Status, resp.Body)
	}
	if early {
		t.Error("a session was closed before the quote mail went out")
	}
	if len(h.fetches) != maxOlderSessions || !strings.Contains(fmt.Sprint(h.fetches[0]["url"]), "cs_00") {
		t.Errorf("%d fetches, first %v", len(h.fetches), h.fetches[0])
	}
	if !strings.Contains(olderSessionsSQL, "ORDER BY p.id DESC") {
		t.Error("older sessions are not read newest first")
	}
}
