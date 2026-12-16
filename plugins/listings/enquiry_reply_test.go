package main

import (
	"strings"
	"testing"
)

func TestReplyKindText(t *testing.T) {
	e := &entryRef{Name: "Flat 2", URL: "https://site.example/entries/flat-2"}
	s := defaultSettings()
	s.Replies = map[string]string{"finance": "We will call you about <finance> & more."}
	_, text, html := replyBodyFor(s, e, "finance")
	if !strings.HasPrefix(text, "We will call you about <finance> & more.\n\n") {
		t.Errorf("text = %q", text)
	}
	if !strings.Contains(html, "We will call you about &lt;finance&gt; &amp; more.") {
		t.Errorf("html = %q", html)
	}
	for _, k := range []string{"viewing", ""} {
		_, text, html := replyBodyFor(s, e, k)
		if !strings.HasPrefix(text, defaultReply+"\n\n") || !strings.Contains(html, "<p>"+defaultReply+"</p>") {
			t.Errorf("kind %q: %q %q", k, text, html)
		}
	}
}

func TestReplyBodyIsDefaultKind(t *testing.T) {
	e := &entryRef{Name: "Flat 2", URL: "https://site.example/entries/flat-2"}
	s := defaultSettings()
	a1, a2, a3 := replyBody(s, e)
	b1, b2, b3 := replyBodyFor(s, e, "")
	if a1 != b1 || a2 != b2 || a3 != b3 {
		t.Error("replyBody differs from replyBodyFor with no kind")
	}
}
