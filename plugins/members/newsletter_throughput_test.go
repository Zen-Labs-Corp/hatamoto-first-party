package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const (
	paceRTT = 400 * time.Millisecond
	paceDB  = 20 * time.Millisecond
)

// longPost is paras paragraphs of 100 words with 30 same-site links.
func longPost(paras int) string {
	var b strings.Builder
	for i := 0; i < paras; i++ {
		b.WriteString("<p>" + strings.TrimSpace(strings.Repeat("word ", 100)))
		if i < 30 {
			fmt.Fprintf(&b, ` <a href="https://example.org/p/x-%d">link %d</a>`, i, i)
		}
		b.WriteString("</p>")
	}
	return b.String()
}

// paceFixture is 2000 queued rows of a long post through the real Postmark
// adapter: Postmark answers in paceRTT and every db call costs paceDB, on the
// test clock.
func paceFixture(t *testing.T, paras int) (*nlHost, *qmodel, *pmFake) {
	t.Helper()
	p := &qprov{claim: 1, batch: 1}
	h, m := queueFixture(t, 2000, p)
	providerFn = pickProvider
	h.settings = strings.Replace(pmQueueSettings, `"postmark_stream"`, `"track_opens":true,"postmark_stream"`, 1)
	h.entities = []map[string]any{composeEntity("published", map[string]any{attrBody: longPost(paras)})}
	f := newPMFake(p.clock)
	f.rtt = paceRTT
	h.answer = f.answer
	next := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDBQuery || fn == sdk.FnDBExec {
			*p.clock = p.clock.Add(paceDB)
		}
		return next(fn, args, out)
	}
	return h, m, f
}

// TestQueuePostmarkLongPostPace: one tick (one minute) of a long post with
// tracking on, Postmark answering in 400 ms and each DB call costing 20 ms,
// sends at least 670 messages, within the request cap and without a repeat.
func TestQueuePostmarkLongPostPace(t *testing.T) {
	for name, paras := range map[string]int{"4000 words 30 links": 40, "8000 words": 80} {
		t.Run(name, func(t *testing.T) {
			h, m, f := paceFixture(t, paras)
			// Through the cron, fired 0.9 s before the call and cut to whole seconds by core.
			ev := sdk.CronEvent{Name: "send", ScheduledAt: clock0.Add(-900 * time.Millisecond).Truncate(time.Second).Format(time.RFC3339)}
			if err := cronSend(ev); err != nil {
				t.Fatal(err)
			}
			if n := m.count("sent"); n < 670 {
				t.Fatalf("%d sent in one tick, want at least 670 (%s)", n, m.states())
			}
			for code, n := range f.posted {
				if n != 1 {
					t.Fatalf("code %s posted %d times", code, n)
				}
			}
			var wire, msgs int
			for _, r := range h.reqs {
				if r.Method != "POST" || (r.URL != pmURL && r.URL != pmTplURL) {
					continue
				}
				if len(r.Body) > pmMaxBytes {
					t.Fatalf("request of %d bytes", len(r.Body))
				}
				wire += len(r.Body)
				msgs += strings.Count(r.Body, `"hm_send"`)
			}
			if r := h.reqs[len(h.reqs)-1]; r.URL == pmURL {
				t.Fatal("the long post went to the plain path")
			}
			t.Logf("%d sent, %d bytes on the wire per message", m.count("sent"), wire/max(msgs, 1))
			for _, tpl := range f.templates {
				t.Logf("template: html %d bytes, text %d bytes", len(tpl["HtmlBody"]), len(tpl["TextBody"]))
			}
		})
	}
}

// TestQueuePostmarkTemplateRefusedSendsPlain: when Postmark refuses the
// template the issue still sends on the plain path, and the refusal is asked
// once per template, not once a claim or a tick.
func TestQueuePostmarkTemplateRefusedSendsPlain(t *testing.T) {
	h, m, f := paceFixture(t, 40)
	f.refuseTemplates = true
	sendTick(newBudget())
	sendTick(newBudget())
	if m.count("sent") == 0 {
		t.Fatalf("nothing sent on the plain path: %s", m.states())
	}
	creates := 0
	for _, r := range h.reqs {
		switch {
		case r.Method == "POST" && strings.HasSuffix(r.URL, "/templates"):
			creates++
		case r.URL == pmTplURL:
			var in struct{ Messages []json.RawMessage }
			_ = json.Unmarshal([]byte(r.Body), &in)
			t.Fatalf("template batch sent after a refusal (%d messages)", len(in.Messages))
		}
	}
	if creates != 1 {
		t.Fatalf("%d template creates, want 1", creates)
	}
}

// TestQueuePostmarkTemplateUsesIssueSubject: the template carries the subject
// frozen on the issue ("Hello"), not the post's title ("A title").
func TestQueuePostmarkTemplateUsesIssueSubject(t *testing.T) {
	_, _, f := paceFixture(t, 40)
	sendTick(newBudget())
	if len(f.templates) == 0 {
		t.Fatal("no template was stored")
	}
	for alias, tpl := range f.templates {
		if tpl["Subject"] != "Hello" {
			t.Fatalf("template %s subject %q, want the issue subject", alias, tpl["Subject"])
		}
	}
}

// TestQueuePostmarkSendTimeTemplateErrorGoesPlain: Postmark refuses every
// template send (11xx) although the template exists. The issue goes plain
// instead of failing its readers after five attempts.
func TestQueuePostmarkSendTimeTemplateErrorGoesPlain(t *testing.T) {
	_, m, f := paceFixture(t, 40)
	f.rejectSend = 1120
	clock, off := now, time.Duration(0)
	now = func() time.Time { return clock().Add(off) }
	t.Cleanup(func() { now = clock })
	tplSends := func() (n int) {
		for _, r := range f.reqs {
			if r.Method == "POST" && r.URL == pmTplURL {
				n++
			}
		}
		return n
	}
	sendTick(newBudget())
	first := tplSends()
	for i := 0; i < 5; i++ {
		off += 2 * time.Minute // past each retry delay
		sendTick(newBudget())
	}
	if m.count("failed") != 0 || m.count("sent") == 0 {
		t.Fatalf("rows %s", m.states())
	}
	if n := tplSends(); n != first {
		t.Fatalf("%d template sends after the first tick, want none", n-first)
	}
}
