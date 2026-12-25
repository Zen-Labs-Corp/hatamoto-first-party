package main

import (
	"strings"
	"testing"
	"time"
)

func TestMentionsImageMarkup(t *testing.T) {
	for in, want := range map[string]bool{
		`<img src="https://cdn.example/k.jpg">`:                            true,
		`<IMG SRC=x>`:                                                      true,
		`<img src="/%6Dedia/k.jpg">`:                                       true,
		`<a href=x><img srcset="a 1x"></a>`:                                true,
		`<div srcset="a 1x">x</div>`:                                       true,
		`<picture><source srcset="a"></picture>`:                           true,
		`<video poster=x></video>`:                                         true,
		`<div style="background:url(x)">`:                                  true,
		`<div style="BACKGROUND: URL( x )">`:                               true,
		`<style>p{background:url(x)}</style>`:                              true,
		`<table background="x">`:                                           true,
		`<svg><image href="x"/></svg>`:                                     true,
		`<svg><use xlink:href="#a"/></svg>`:                                true,
		`<object data=x></object>`:                                         true,
		`<embed src=x>`:                                                    true,
		`<iframe src=x></iframe>`:                                          true,
		`<audio src=x></audio>`:                                            true,
		`![a](x)`:                                                          true,
		`&lt;img src=x&gt;`:                                                true,
		`&amp;lt;img src=x&amp;gt;`:                                        true,
		`%3Cimg src=x%3E`:                                                  true,
		`<img src="data:image/png;base64,AAAA">`:                           true,
		`see data:text/html,hi`:                                            true,
		`<p>&lt;img src=x onerror=alert(2)&gt;</p>`:                        true,
		`<p>Hello <a href="https://example.com/a">a</a></p><h2>Title</h2>`: false,
		`<p>Images are great! Use the metadata: field.</p>`:                false,
		`<div style="color:red">x</div>`:                                   false,
		"":                                                                 false, "plain text": false, `a < b and c > d`: false,
	} {
		if got := mentionsImageMarkup(in); got != want {
			t.Errorf("mentionsImageMarkup(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestLooksLikeURLOrPath(t *testing.T) {
	yes := []string{
		"https://partner.example/flyer.jpg", "http://x", "ftp://x/y", "a://b",
		"/name.jpg", "//cdn.example/x", `\media\x`, "  /x", "/%6Dedia/x", "&#47;x",
		"name.jpg", "logo.PNG", "photo.jpeg?v=2", "a.webp#top", "clip.mp4", "doc.pdf", "icon.svg",
		"www.example.com/logo", "WWW.example.com",
		"data:text/html,x", "javascript:alert(1)", "vbscript:x", "file:x", "blob:x",
		"mailto:a@b.example", "tel:+123", "Call tel:+44 20 7946 0000", "TEL:+1", "sms:123", "about:blank", "data:text/html,x", `<a href="mailto:a@b">x</a>`,
		`<a href="//partner.example/buy">x</a>`, `<a href="/tickets">x</a>`, `<a href="https://site-linked-host/x">x</a>`,
		`<p class="lead">x</p><a href="/tickets">x</a>`, `<form action="//x.example/p"><button formaction="/go">x</button></form>`,
		`<blockquote cite="/src">x</blockquote>`, `<svg><a xlink:href="//x.example/y">x</a></svg>`, `<object data="/f">x</object>`,
		`<a href="&#47;tickets">x</a>`, `<A HREF="//Partner.example">x</A>`,
		`<a href="tickets">x</a>`, `<a href="../../shop/x">x</a>`, `<a href="?aff=x">x</a>`, `<a href="#more">x</a>`,
		`<a data-entity-id="0b3c1d52-0000-4000-8000-000000000000">x</a>`, `<img SRC=x>`, `<p ping="x">x</p>`,
		`<a x="http://h">x</a>`,
		`background:image-set("x.png" 1x)`, "image-set ('a')", "url(x)", "URL (x)",
		`<p>&lt;a href=x&gt;go&lt;/a&gt;</p>`,
	}
	for _, s := range yes {
		if !looksLikeURLOrPath(s) {
			t.Errorf("%q: want a match", s)
		}
	}
	no := []string{
		"", "  ", "Doors: 7pm", "19:30", "Wow, 3 pm", "see page 3/4", "Profile: done", "hotel: open",
		"Hello world.", "e.g. a jpg file", "Price 12.50", "2026-11-10", "draft", "<p>Hello <strong>you</strong>.</p>",
		"Tel: 020 7946 0000", "About: the venue", "Data: n/a", "File: see desk", "SMS: 123 456", "Mailto: a@b", "a.pdfx", "Dr. Smith", "caller id: 5",
		`<p class="lead">Doors 7pm</p><h2>Line-up</h2>`, `<a id="top" title="Tickets">x</a>`,
		`<h2 id="line-up">x</h2>`, `<p>5 / 6</p>`,
	}
	for _, s := range no {
		if looksLikeURLOrPath(s) {
			t.Errorf("%q: want no match", s)
		}
	}
}

func TestMentionsMediaPath(t *testing.T) {
	for in, want := range map[string]bool{
		"/media/a.jpg": true, "media/a.jpg": true, "%2Fuploads%2Fx": true,
		"multimedia studio": false, "": false,
	} {
		if got := mentionsMediaPath(in); got != want {
			t.Errorf("mentionsMediaPath(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestHasMarkdownLink(t *testing.T) {
	if !hasMarkdownLink("read [this](notes)") || hasMarkdownLink("plain (text)") {
		t.Error("markdown link scan is wrong")
	}
}

func TestAnyString(t *testing.T) {
	if !anyString(map[string]any{"<img src=x>": ""}, mentionsImageMarkup) {
		t.Error("map key not scanned")
	}
	if !anyString([]any{map[string]any{"a": "![x](y)"}}, mentionsImageMarkup) {
		t.Error("nested value not scanned")
	}
	if !anyString([]string{"ok", "![x](y)"}, mentionsImageMarkup) {
		t.Error("string slice not scanned")
	}
	if anyString(map[string]any{"a": 3.0}, mentionsImageMarkup) {
		t.Error("a number must not match")
	}
}

func TestScanDecodeIsBounded(t *testing.T) {
	s := strings.Repeat("&amp;", 40_000)
	start := time.Now()
	mentionsImageMarkup(s)
	looksLikeURLOrPath(s)
	mentionsMediaPath(s)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("scan took %v", d)
	}
}
