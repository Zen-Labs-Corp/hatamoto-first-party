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

// answerPM answers every batch with one ErrorCode-0 row per message.
func answerPM(r fetchReq) fetchResp {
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
	if len(sizes) != 3 || sizes[0] != 500 || sizes[1] != 500 || sizes[2] != 200 || len(h.reqs) != 3 {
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
	if len(batches) != 3 {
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
