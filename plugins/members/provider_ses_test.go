package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func sesSettings() nlSettings {
	var s nlSettings
	s.Provider, s.SESKey, s.SESSecret, s.SESRegion = "ses", "AKIATEST", "secret-key", "eu-west-1"
	s.SenderName, s.SenderEmail, s.ReplyTo = "The Site", "news@example.com", "reply@example.com"
	return s
}

func TestAdapterSES(t *testing.T) {
	h := useNLHost(t)
	clock := useClock(t, clock0)
	h.answer = func(r fetchReq) fetchResp {
		*clock = clock.Add(time.Second)
		return fetchResp{Status: 200, Body: `{"MessageId":"mid"}`}
	}
	if _, err := pickProvider(func() nlSettings { s := sesSettings(); s.SESRegion = "ap-south-1"; return s }()); err == nil {
		t.Error("region outside the allowlist accepted")
	}
	p, err := pickProvider(sesSettings())
	if err != nil {
		t.Fatal(err)
	}
	msgs := testMsgs(10, 10)
	batches := p.chunk(msgs)
	if len(batches) != 10 || p.maxClaim() != 26 {
		t.Fatalf("%d batches, claim %d", len(batches), p.maxClaim())
	}

	// A single call: URL, signature scope, headers.
	got := p.send(batches[0], testBudget(t))
	if len(got) != 1 || got[0].Outcome != outSent || got[0].MessageID != "mid" {
		t.Fatalf("result %+v", got)
	}
	r := h.reqs[0]
	if r.URL != "https://email.eu-west-1.amazonaws.com/v2/email/outbound-emails" {
		t.Errorf("url %s", r.URL)
	}
	date := clock0.Format("20060102")
	if !strings.HasPrefix(r.Headers["Authorization"], "AWS4-HMAC-SHA256 Credential=AKIATEST/"+date+"/eu-west-1/ses/aws4_request") {
		t.Errorf("authorization %q", r.Headers["Authorization"])
	}
	var w sesMsg
	if err := json.Unmarshal([]byte(r.Body), &w); err != nil {
		t.Fatal(err)
	}
	hd := w.Content.Simple.Headers
	if len(hd) != 2 || hd[0].Name != "List-Unsubscribe" || hd[1].Name != "List-Unsubscribe-Post" ||
		w.FromEmailAddress != "The Site <news@example.com>" || w.Destination.ToAddresses[0] != msgs[0].To ||
		w.EmailTags[0].Value != msgs[0].Code {
		t.Errorf("message %+v", w)
	}

	// 10 messages, 1 s per call: stops before the budget end, the rest is unsent.
	h.reqs = nil
	*clock = clock0
	b := testBudget(t)
	var res []sendResult
	for _, batch := range batches {
		res = append(res, p.send(batch, b)...)
	}
	if len(res) != 7 || len(h.reqs) != 7 {
		t.Fatalf("%d results, %d calls; want 7", len(res), len(h.reqs))
	}
	if b.left() < 0 {
		t.Errorf("budget overrun by %v", -b.left())
	}
}

func TestAdapterSESOutcomes(t *testing.T) {
	h := useNLHost(t)
	useClock(t, clock0)
	p := ses{sesSettings()}
	h.resp = []fetchResp{
		{Status: 400, Body: `{"__type":"MessageRejected"}`},
		{Status: 400, Body: `{"__type":"ThrottlingException"}`},
		{Status: 429}, {Status: 500}, {Code: "timeout"}, {Code: "rate_limited"},
	}
	for i, w := range []string{outFailed, outRetry, outRetry, outRetry, outUnknown, outRetry} {
		r := p.send(testMsgs(1, 1), testBudget(t))
		if len(r) != 1 || r[0].Outcome != w {
			t.Errorf("call %d: %+v, want %s", i, r, w)
		}
	}
	// A retryable answer stops the rest of the batch.
	h.resp = append(h.resp, fetchResp{Status: 503})
	if r := p.send(testMsgs(3, 1), testBudget(t)); len(r) != 1 || r[0].Outcome != outRetry {
		t.Errorf("batch after 503: %+v", r)
	}
}

// The error type comes in a header the plugin never sees, so a 400 is told
// apart by its message when the body has no type.
func TestSESAccountReasonFromBody(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{"message":"Email address is not verified. The following identities failed the check in region US-EAST-1: a@example.org"}`, senderUnverified},
		{`{"Message":"Email address is not verified."}`, senderUnverified},
		{`{"__type":"MailFromDomainNotVerifiedException"}`, senderUnverified},
		{`{"code":"AccountSuspendedException"}`, accountDenied},
		{`{"message":"Sending is paused for this account."}`, accountDenied},
		{`{"message":"The account is suspended."}`, accountDenied},
		{`{"message":"Account is in the sandbox."}`, sesSandbox},
		{`{"message":"Email address is not verified. The account is in the sandbox."}`, sesSandbox},
		{`{"__type":"MessageRejected"}`, ""},
		{`{"message":"Illegal address"}`, ""},
		{`not json`, ""},
	} {
		if got := sesAccountReason(tc.body); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.body, got, tc.want)
		}
	}
	h := useNLHost(t)
	useClock(t, clock0)
	h.resp = []fetchResp{{Status: 400, Body: `{"message":"Email address is not verified."}`}}
	r := ses{sesSettings()}.send(testMsgs(2, 1), testBudget(t))
	if len(r) == 0 || r[0].Outcome != outBlocked || r[0].Reason != senderUnverified {
		t.Errorf("send: %+v", r)
	}
}
