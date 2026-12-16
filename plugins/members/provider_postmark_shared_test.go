package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func sharedMsgs(n int) []outMsg {
	msgs := testMsgs(n, 10)
	model := map[string]string{"k": strings.Repeat("a", 32), "u": strings.Repeat("b", 22), "o": strings.Repeat("c", 22)}
	for i := 0; i < 30; i++ {
		model["c"+string(rune('a'+i%26))+strings.Repeat("z", i/26)] = strings.Repeat("d", 22)
	}
	for i := range msgs {
		msgs[i].Shared, msgs[i].Model = "hm-nl-1-full-0123456789abcdef", model
		msgs[i].HTML, msgs[i].Text, msgs[i].Subject = "", "", ""
		msgs[i].Code = "code" + strings.Repeat("x", 20) + string(rune('a'+i%26)) + strings.Repeat("y", i/26)
	}
	return msgs
}

func TestPostmarkChunkSharedStaysSmall(t *testing.T) {
	p := postmark{pmSettings()}
	batches := p.chunk(sharedMsgs(600))
	total := 0
	for _, b := range batches {
		total += len(b)
		if len(b) > pmMaxMsgs {
			t.Fatalf("batch of %d", len(b))
		}
		size := len(`{"Messages":[`) + len(`]}`) + len(b) - 1
		for _, m := range b {
			size += len(m.Wire)
		}
		if size > pmMaxBytes {
			t.Fatalf("body %d bytes", size)
		}
	}
	if total != 600 || len(batches) < 2 {
		t.Fatalf("%d messages in %d batches", total, len(batches))
	}
}

func TestPostmarkChunkNeverMixesKinds(t *testing.T) {
	p := postmark{pmSettings()}
	in := append(append(sharedMsgs(3), testMsgs(2, 10)...), sharedMsgs(2)...)
	var sizes []int
	for _, b := range p.chunk(in) {
		sizes = append(sizes, len(b))
		for _, m := range b {
			if (m.Shared != "") != (b[0].Shared != "") {
				t.Fatal("a batch mixes template and plain messages")
			}
		}
	}
	if len(sizes) != 3 || sizes[0] != 3 || sizes[1] != 2 || sizes[2] != 2 {
		t.Fatalf("batch sizes %v", sizes)
	}
}

func TestPostmarkSendShared(t *testing.T) {
	h := useNLHost(t)
	clock := clock0
	useClock(t, clock0)
	f := newPMFake(&clock)
	f.templates["hm-nl-1-full-0123456789abcdef"] = map[string]string{}
	h.answer = f.answer
	p := postmark{pmSettings()}
	msgs := sharedMsgs(3)
	res := p.send(p.chunk(msgs)[0], testBudget(t))
	for _, r := range res {
		if r.Outcome != outSent || r.MessageID == "" {
			t.Fatalf("result %+v", r)
		}
	}
	if len(h.reqs) != 1 || h.reqs[0].URL != pmTplURL {
		t.Fatalf("requests %+v", h.reqs)
	}
	var in struct{ Messages []map[string]any }
	if err := json.Unmarshal([]byte(h.reqs[0].Body), &in); err != nil || len(in.Messages) != 3 {
		t.Fatalf("body %v %v", err, h.reqs[0].Body)
	}
	m := in.Messages[1]
	if m["TemplateAlias"] != "hm-nl-1-full-0123456789abcdef" || m["InlineCss"] != false || m["MessageStream"] != "broadcast" ||
		m["TrackLinks"] != "None" || m["Metadata"].(map[string]any)["hm_send"] != msgs[1].Code ||
		m["TemplateModel"].(map[string]any)["k"] == nil || len(m["Headers"].([]any)) != 2 {
		t.Fatalf("message %v", m)
	}
	if _, ok := m["HtmlBody"]; ok {
		t.Fatal("template message carries a body")
	}
}

func TestPostmarkSendSharedTemplateErrors(t *testing.T) {
	h := useNLHost(t)
	clock := time.Time(clock0)
	useClock(t, clock0)
	f := newPMFake(&clock)
	h.answer = f.answer
	p := postmark{pmSettings()}
	// The template is unknown to Postmark: every row answers 1101.
	for _, r := range p.send(p.chunk(sharedMsgs(2))[0], testBudget(t)) {
		if r.Outcome != outRetry || r.Reason != "postmark_template" {
			t.Fatalf("row 1101: %+v", r)
		}
	}
	// A whole-request 422 with a template code retries too.
	h.answer = func(fetchReq) fetchResp { return fetchResp{Status: 422, Body: `{"ErrorCode":1122}`} }
	for _, r := range p.send(p.chunk(sharedMsgs(2))[0], testBudget(t)) {
		if r.Outcome != outRetry || r.Reason != "postmark_template" {
			t.Fatalf("422 1122: %+v", r)
		}
	}
	// A plain batch is unchanged: it goes to /email/batch as a JSON array.
	h.answer = answerPM
	h.reqs = nil
	for _, r := range p.send(p.chunk(testMsgs(2, 10))[0], testBudget(t)) {
		if r.Outcome != outSent {
			t.Fatalf("plain: %+v", r)
		}
	}
	if h.reqs[0].URL != pmURL || !strings.HasPrefix(h.reqs[0].Body, "[{") {
		t.Fatalf("plain request %s %.20s", h.reqs[0].URL, h.reqs[0].Body)
	}
}
