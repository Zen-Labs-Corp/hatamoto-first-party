package main

import (
	"strings"
	"testing"
)

func TestStripHTML(t *testing.T) {
	long := strings.Repeat("word ", 800)
	long = strings.TrimSpace(long)
	for _, c := range []struct{ in, want string }{
		{"<p>Soft &amp; warm</p>", "Soft & warm"},
		{"<p>One</p><p>Two</p>", "One Two"},
		{"a<br>b", "a b"},
		{"a < b", "a < b"},
		{"x<1", "x<1"},
		{"<p><strong>Bold</strong> text</p>", "Bold text"},
		{"<script>alert(1)</script>Hi", "Hi"},
		{"<STYLE>p{}</STYLE>Hi", "Hi"},
		{"<script>alert(1)", ""},
		{"<p></p>", ""},
		{"&nbsp;Soft&nbsp;", "Soft"},
		{"&lt;b&gt;", "<b>"},
		{"<!-- c -->Hi", "Hi"},
		{"Soft <p", "Soft <p"},
		{"Fits sizes <M and up", "Fits sizes <M and up"},
		{"<b>cotton</b>.", "cotton."},
		{"<strong>Soft</strong>, <em>warm</em>", "Soft, warm"},
		{"a<span>b</span>c<p>d</p>", "abc d"},
		{"Pens &notebooks", "Pens &notebooks"},
		{"Fish &amp chips &amp; more", "Fish &amp chips & more"},
		{"<style>Ⱥ</style>x", "x"},
		{"<style>İ</style>x", "x"},
		{"<script>K</SCRIPT>x", "x"},
		{"İ<script>a</script>K", "İ K"},
		{"  Soft. ", "Soft."},
		{long, long},
	} {
		if got := stripHTML(c.in); got != c.want {
			t.Errorf("stripHTML(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
