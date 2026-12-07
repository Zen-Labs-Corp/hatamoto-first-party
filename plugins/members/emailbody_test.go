package main

import (
	"strings"
	"testing"
)

func TestCutVariants(t *testing.T) {
	for name, cut := range map[string]string{
		"plain":           `<hr class="hm-cut">`,
		"single quotes":   `<hr class='x hm-cut'/>`,
		"upper unquoted":  `<HR CLASS=hm-cut >`,
		"attribute first": `<hr data-x="1" class="hm-cut">`,
		"extra classes":   `<hr class="a hm-cut b" />`,
		"spaced slash":    `<hr class="hm-cut" />`,
	} {
		teaser, full, ok := splitAtCut("<p>one</p>" + cut + "<p>two</p>")
		if !ok || teaser != "<p>one</p>" || full != "<p>one</p><p>two</p>" {
			t.Errorf("%s: ok %v teaser %q full %q", name, ok, teaser, full)
		}
	}
	// Only the first cut splits; a later one stays in the body.
	teaser, full, ok := splitAtCut(`<p>a</p><hr class="hm-cut"><p>b</p><hr class="hm-cut"><p>c</p>`)
	if !ok || teaser != "<p>a</p>" || strings.Count(full, "hm-cut") != 1 || !strings.HasPrefix(full, "<p>a</p><p>b</p>") {
		t.Errorf("two cuts: ok %v teaser %q full %q", ok, teaser, full)
	}
	// Not cuts: another hr, a similar class.
	for _, src := range []string{`<p>a</p><hr><p>b</p>`, `<hr class="hm-cutter">`, `<hr class="not-hm-cut">`, `<p class="hm-cut">x</p>`} {
		if _, full, ok := splitAtCut(src); ok || full != src {
			t.Errorf("%q split", src)
		}
	}
}

func TestTeaserFallback(t *testing.T) {
	if got := teaserFallback("  An excerpt. ", "<p>body</p>"); got != "An excerpt." {
		t.Errorf("excerpt: %q", got)
	}
	var words []string
	for i := 0; i < 80; i++ {
		words = append(words, "w")
	}
	got := teaserFallback("", "<p>"+strings.Join(words, " ")+"</p><script>evil()</script>")
	if n := len(strings.Fields(got)); n != 55 || strings.Contains(got, "<") {
		t.Errorf("%d words, %q", n, got)
	}
	if got := teaserFallback("", "<p>Tom &amp; <em>Jerry</em></p><style>p{}</style>"); got != "Tom & Jerry" {
		t.Errorf("short body: %q", got)
	}
}

func TestAbsoluteURLs(t *testing.T) {
	out := emailHTML(`<p><a href="/a">1</a><a href="a">2</a><a href="//cdn.example.net/x">3</a>`+
		`<a href="https://other.example/y?q=1&amp;r=2">4</a><a href="javascript:alert(1)">5</a>`+
		`<a href="JaVaScRiPt:x">6</a><a href="data:text/html,x">7</a><a href="mailto:a@b.c">8</a><a href="#fn-1">9</a></p>`+
		`<img src="/i.png" alt="x"><img src="javascript:x">`, "https://example.org", nil)
	for _, want := range []string{
		`href="https://example.org/a"`, `href="https://example.org/a"`, `href="https://cdn.example.net/x"`,
		`href="https://other.example/y?q=1&amp;r=2"`, `href="mailto:a@b.c"`, `href="#fn-1"`,
		`src="https://example.org/i.png"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in %s", want, out)
		}
	}
	for _, bad := range []string{"javascript", "JaVaScRiPt", "data:", `href="a"`, `href="/a"`} {
		if strings.Contains(out, bad) {
			t.Errorf("found %q in %s", bad, out)
		}
	}
	if strings.Count(out, "<img") != 1 {
		t.Errorf("an img without a usable src stayed: %s", out)
	}
	if !strings.Contains(out, ">5</a>") {
		t.Errorf("link text of a dropped address lost: %s", out)
	}
}

func TestInlineCSS(t *testing.T) {
	out := emailHTML(`<p style="color:red" class="x" onclick="evil()">Hi <strong>there</strong></p><h2>T</h2><hr>`, "https://example.org", nil)
	if !strings.Contains(out, `<p style="`+emailCSS["p"]+`">`) {
		t.Errorf("p style: %s", out)
	}
	if strings.Contains(out, "red") || strings.Contains(out, "onclick") || strings.Contains(out, "class=") || strings.Count(out, "style=") != 3 {
		t.Errorf("source attributes kept or style appended: %s", out)
	}
	if !strings.Contains(out, "<strong>there</strong>") || !strings.Contains(out, "</p>") {
		t.Errorf("markup: %s", out)
	}
}

func TestEmailHTMLDropsUnsafeMarkup(t *testing.T) {
	out := emailHTML(`<p>a</p><script>alert(1)</script><style>p{}</style><iframe src="https://x.example/e"><p>inside</p></iframe>`+
		`<form action="/x"><input name="q"><p>kept text</p></form><!-- note --><p>1 < 2 and 3 > 2</p><div>loose</div><span>s</span>`, "https://example.org", nil)
	for _, bad := range []string{"alert", "<script", "<style", "iframe", "inside", "<form", "<input", "note", "<div", "<span"} {
		if strings.Contains(out, bad) {
			t.Errorf("found %q in %s", bad, out)
		}
	}
	for _, want := range []string{"kept text", "loose", "1 &lt; 2 and 3 &gt; 2"} {
		if !strings.Contains(out, want) {
			t.Errorf("lost %q in %s", want, out)
		}
	}
}

func TestEmailHTMLClosesTags(t *testing.T) {
	out := emailHTML(`<ul><li>a<li>b</ul><p>open <em>x</p>stray</b>`, "https://example.org", nil)
	if strings.Count(out, "<li") != 2 || strings.Count(out, "</li>") != 2 || strings.Count(out, "<em") != 1 || strings.Count(out, "</em>") != 1 || strings.Contains(out, "</b>") {
		t.Errorf("unbalanced: %s", out)
	}
}

func TestEmailHTMLHook(t *testing.T) {
	hook := func(tag string, attrs []attr) (string, bool) {
		if tag == "iframe" {
			return `<p>[` + attrVal(attrs, "src") + `]</p>`, true
		}
		return "", false
	}
	out := emailHTML(`<p>a</p><iframe src="/e"><b>x</b></iframe><p>b</p>`, "https://example.org", hook)
	if out != `<p style="`+emailCSS["p"]+`">a</p><p>[https://example.org/e]</p><p style="`+emailCSS["p"]+`">b</p>` {
		t.Errorf("got %s", out)
	}
}
