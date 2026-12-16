package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func pmSettings() nlSettings {
	var s nlSettings
	s.Provider, s.PostmarkToken, s.PostmarkStream = "postmark", "tok-secret", "broadcast"
	s.SenderName, s.SenderEmail = "The Site", "news@example.com"
	return s
}

func testMsgs(n, bodyLen int) []outMsg {
	msgs := make([]outMsg, n)
	for i := range msgs {
		msgs[i] = outMsg{
			SendID: int64(i + 1), Code: "c" + strings.Repeat("x", 3), To: "m" + string(rune('a'+i%26)) + strings.Repeat("z", i/26) + "@example.com",
			Variant: "full", Subject: "Hello", HTML: strings.Repeat("a", bodyLen), Text: "t",
			Headers: listUnsubHeaders("https://example.com/p/members/unsubscribe?t=abc"),
		}
	}
	return msgs
}

// pmDefault answers the template and look-up endpoints for answerPM. Every
// test that installs the newsletter host starts it fresh.
var pmDefault = newPMFake(nil)

// answerPM answers every plain batch with one ErrorCode-0 row per message and
// every other Postmark endpoint (templates, template batches) like pmDefault.
func answerPM(r fetchReq) fetchResp {
	if r.URL != pmURL {
		return pmDefault.answer(r)
	}
	var in []pmMsg
	_ = json.Unmarshal([]byte(r.Body), &in)
	rows := make([]map[string]any, len(in))
	for i := range in {
		rows[i] = map[string]any{"ErrorCode": 0, "MessageID": "id-" + in[i].To}
	}
	return fetchResp{Status: 200, Body: mustJSON(rows)}
}

func TestAdapterPostmark(t *testing.T) {
	h := useNLHost(t)
	useClock(t, clock0)
	h.answer = answerPM
	p, err := pickProvider(pmSettings())
	if err != nil || p.name() != "postmark" {
		t.Fatalf("pick: %v", err)
	}
	var sizes []int
	for _, b := range p.chunk(testMsgs(1200, 10)) {
		sizes = append(sizes, len(b))
		for _, r := range p.send(b, testBudget(t)) {
			if r.Outcome != outSent || r.MessageID == "" {
				t.Fatalf("result %+v", r)
			}
		}
	}
	total := 0
	for _, n := range sizes {
		total += n
		if n > pmMaxMsgs {
			t.Fatalf("batch of %d", n)
		}
	}
	if total != 1200 || len(h.reqs) != len(sizes) {
		t.Fatalf("batches %v, %d calls", sizes, len(h.reqs))
	}
	for _, r := range h.reqs {
		if r.URL != pmURL || r.Headers["X-Postmark-Server-Token"] != "tok-secret" || r.TimeoutMS == 0 {
			t.Errorf("request %s %v %d", r.URL, r.Headers, r.TimeoutMS)
		}
		var in []pmMsg
		_ = json.Unmarshal([]byte(r.Body), &in)
		for _, m := range in {
			if m.MessageStream != "broadcast" || m.TrackOpens || m.TrackLinks != "None" ||
				m.From != "The Site <news@example.com>" || m.Metadata["hm_send"] == "" ||
				len(m.Headers) != 2 || m.Headers[0].Name != "List-Unsubscribe" || m.Headers[1].Name != "List-Unsubscribe-Post" {
				t.Fatalf("message %+v", m)
			}
		}
	}

	// Byte bound on the marshalled body.
	h.reqs = nil
	batches := p.chunk(testMsgs(100, 20<<10))
	if len(batches) < 2 {
		t.Fatalf("%d batches for 100 x 20 KiB", len(batches))
	}
	for _, b := range batches {
		p.send(b, testBudget(t))
	}
	for _, r := range h.reqs {
		if len(r.Body) > pmMaxBytes {
			t.Errorf("body %d bytes", len(r.Body))
		}
	}

	// One message over the bound is its own failed result, no call.
	h.reqs = nil
	big := p.chunk(testMsgs(1, 1<<20))
	res := p.send(big[0], testBudget(t))
	if len(big) != 1 || res[0].Outcome != outFailed || len(h.reqs) != 0 {
		t.Fatalf("oversize: %+v, %d calls", res, len(h.reqs))
	}

	// A message between the batch cap and pmMaxOne goes alone and is sent.
	h.reqs = nil
	mid := p.chunk(testMsgs(1, 300<<10))
	res = p.send(mid[0], testBudget(t))
	if len(mid) != 1 || res[0].Outcome != outSent || len(h.reqs) != 1 {
		t.Fatalf("300 KiB: %+v, %d calls", res, len(h.reqs))
	}
}

func TestAdapterPostmarkBodyCap(t *testing.T) {
	h := useNLHost(t)
	useClock(t, clock0)
	h.answer = answerPM
	p := postmark{pmSettings()}
	msgs := testMsgs(1200, 2<<10)
	for i := range msgs {
		msgs[i].HTML = "<p>" + msgs[i].HTML + "</p>"
	}
	sent := 0
	for _, b := range p.chunk(msgs) {
		if len(b) > pmMaxMsgs {
			t.Fatalf("batch of %d", len(b))
		}
		for _, r := range p.send(b, testBudget(t)) {
			if r.Outcome != outSent {
				t.Fatalf("result %+v", r)
			}
			sent++
		}
	}
	if sent != 1200 {
		t.Fatalf("%d sent", sent)
	}
	for _, r := range h.reqs {
		if len(r.Body) > pmMaxBytes {
			t.Errorf("body %d bytes, cap %d", len(r.Body), pmMaxBytes)
		}
		if strings.Contains(r.Body, "\\u003c") {
			t.Fatal("HTML is escaped")
		}
		if !json.Valid([]byte(r.Body)) {
			t.Fatal("body is not JSON")
		}
	}
}

func TestAdapterPostmarkMapping(t *testing.T) {
	h := useNLHost(t)
	useClock(t, clock0)
	p := postmark{pmSettings()}
	msgs := testMsgs(5, 10)
	h.resp = []fetchResp{
		{Status: 200, Body: `[{"ErrorCode":0,"MessageID":"a"},{"ErrorCode":406},{"ErrorCode":300},{"ErrorCode":405}]`},
		{Status: 401}, {Status: 422}, {Status: 503}, {Code: "timeout"},
		{Status: 200, Body: `not json`},
	}
	got := p.send(msgs, testBudget(t))
	want := []struct{ out, sup string }{{outSent, ""}, {outFailed, "bounce"}, {outFailed, ""}, {outBlocked, ""}, {outUnknown, ""}}
	for i, w := range want {
		if got[i].Outcome != w.out || got[i].Suppress != w.sup || got[i].SendID != msgs[i].SendID {
			t.Errorf("row %d: %+v, want %v", i, got[i], w)
		}
	}
	for i, w := range []string{outBlocked, outFailed, outRetry, outUnknown, outUnknown} {
		r := p.send(msgs[:1], testBudget(t))[0]
		if r.Outcome != w || strings.Contains(r.Reason, "tok-secret") {
			t.Errorf("call %d: %+v, want %s", i, r, w)
		}
	}
}
