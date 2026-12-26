package main

import (
	"strings"
	"testing"
)

const testOrigin = "https://example.org"

func TestEmbedsAsLinkedThumbnail(t *testing.T) {
	hook := blocks(testOrigin, testOrigin+"/p/post", &linkSet{})
	out := emailHTML(
		`<iframe src="https://www.youtube.com/embed/abc" data-thumbnail="https://img.example/t.jpg"><script>x()</script></iframe>`+
			`<iframe src="https://player.example/e/1"></iframe>`+
			`<iframe src="javascript:alert(1)"></iframe><iframe></iframe>`+
			`<audio src="/a.mp3" controls><source src="/a.mp3"></audio><video poster="/v.jpg"><source src="/v.mp4"></video>`+
			`<p>after</p>`, testOrigin, hook)
	for _, want := range []string{
		`<a href="https://www.youtube.com/embed/abc"`, `<img src="https://img.example/t.jpg" alt="Watch on www.youtube.com"`,
		`>Open the embedded player.example content</a>`,
		`<a href="https://example.org/p/post"`, `>Listen on the site</a>`, `>Watch on the site</a>`, "after",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in\n%s", want, out)
		}
	}
	for _, bad := range []string{"<iframe", "<audio", "<video", "<source", "<script", "x()", "javascript", "a.mp3", "v.mp4"} {
		if strings.Contains(out, bad) {
			t.Errorf("found %q in\n%s", bad, out)
		}
	}
	if n := strings.Count(out, "<p"); n != 5 {
		t.Errorf("%d paragraphs, want 5 (2 embeds, audio, video, text):\n%s", n, out)
	}
}

func TestFootnotesKept(t *testing.T) {
	src := `<p>Claim<sup><a href="#fn-1" id="fnref-1" class="fn">1</a></sup></p>` +
		`<ol class="footnotes"><li id="fn-1">Source. <a href="#fnref-1">back</a></li></ol>`
	out := emailHTML(src, testOrigin, blocks(testOrigin, testOrigin+"/p/post", &linkSet{}))
	for _, want := range []string{
		`href="#fn-1"`, `id="fnref-1"`, `<ol `, `<li id="fn-1"`, `href="https://example.org/p/post#fnref-1"`, "Source.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in\n%s", want, out)
		}
	}
	if strings.Contains(out, `href="#fnref-1"`) || strings.Contains(out, "footnotes") {
		t.Errorf("back link not made absolute or class kept:\n%s", out)
	}
}

func TestLinkCaptureSameSiteOnly(t *testing.T) {
	links := &linkSet{}
	out := emailHTML(
		`<a href="/a?x=1#top">1</a><a href="https://example.org/b">2</a><a href="/a?x=1#top">3</a>`+
			`<a href="https://EXAMPLE.org/c">4</a><a href="https://other.example/d">5</a><a href="mailto:a@b.c">6</a>`+
			`<a href="//other.example/e">7</a><a href="https://example.org//evil.example/x">8</a><a href="https://example.org.evil.example/y">9</a>`+
			`<a href="#top">10</a><a>11</a>`, testOrigin, blocks(testOrigin, "", links))
	want := []string{"/a?x=1#top", "/b", "/c"}
	if strings.Join(links.paths, " ") != strings.Join(want, " ") {
		t.Fatalf("paths %q, want %q", links.paths, want)
	}
	for _, p := range links.paths {
		if !safePath(p) || strings.Contains(p, "://") {
			t.Errorf("unsafe recorded path %q", p)
		}
	}
	for _, w := range []string{`href="hm-link:0"`, `href="hm-link:1"`, `href="hm-link:2"`,
		`href="https://other.example/d"`, `href="mailto:a@b.c"`, `href="https://other.example/e"`,
		`href="https://example.org//evil.example/x"`, `href="https://example.org.evil.example/y"`, `href="#top"`} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %s in\n%s", w, out)
		}
	}
	if strings.Count(out, "hm-link:0") != 2 {
		t.Errorf("duplicate link not shared:\n%s", out)
	}
	if got := fillLinks(out, func(i int) string { return "https://example.org/c/" + string(rune('a'+i)) }); strings.Contains(got, "hm-link") || !strings.Contains(got, "/c/c") {
		t.Errorf("fillLinks:\n%s", got)
	}
}

func TestLinkSetBounded(t *testing.T) {
	l := &linkSet{}
	for i := 0; i < maxLinks+5; i++ {
		l.add("/p/" + strings.Repeat("a", i%7) + string(rune('A'+i%26)) + strings.Repeat("b", i/26))
	}
	if len(l.paths) != maxLinks || l.add("/one/more") != -1 {
		t.Fatalf("%d paths", len(l.paths))
	}
}

func TestTextPart(t *testing.T) {
	src := `<h2>Title</h2><p>Hello <a href="https://example.org/x">the site</a> &amp; <a href="https://example.org/y">https://example.org/y</a>.</p>` +
		`<ul><li>one</li><li>two<br>lines</li></ul><p><sup><a href="#fn-1">1</a></sup> <img src="https://i.example/p.png" alt="Pic"></p>` +
		`<script>x()</script><hr><p>end</p>`
	got := textPart(src)
	want := "Title\n\nHello the site (https://example.org/x) & https://example.org/y.\n\n- one\n- two\nlines\n\n1 [Pic]\n\n---\n\nend"
	if got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestListenBlock(t *testing.T) {
	links := &linkSet{}
	got := listenBlock(49, 3, testOrigin+"/episodes/hello?x=1", testOrigin, links)
	if !strings.HasPrefix(got, "<p") || !strings.Contains(got, "Episode 49 · Season 3</p>") || !strings.Contains(got, `href="hm-link:0"`) || !strings.Contains(got, "&#9654; Listen</a>") {
		t.Errorf("same-site: %s", got)
	}
	if len(links.paths) != 1 || links.paths[0] != "/episodes/hello?x=1" {
		t.Errorf("links %v", links.paths)
	}

	links = &linkSet{}
	got = listenBlock(0, 0, "https://other.example/e/1", testOrigin, links)
	if strings.Contains(got, "Episode") || strings.Contains(got, "Season") || !strings.Contains(got, `href="https://other.example/e/1"`) || len(links.paths) != 0 {
		t.Errorf("off-site: %s %v", got, links.paths)
	}

	if got := listenBlock(7, 0, testOrigin+"/e", testOrigin, &linkSet{}); !strings.Contains(got, ">Episode 7</p>") || strings.Contains(got, "Season") {
		t.Errorf("number only: %s", got)
	}
	if got := listenBlock(0, 2, testOrigin+"/e", testOrigin, &linkSet{}); !strings.Contains(got, ">Season 2</p>") || strings.Contains(got, "Episode") {
		t.Errorf("season only: %s", got)
	}
	if got := listenBlock(0, 0, testOrigin+`/e"><b>`, testOrigin, &linkSet{}); strings.Contains(got, "<b>") {
		t.Errorf("href not escaped: %s", got)
	}
}
