package main

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

func readTestdata(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMarkdownGolden(t *testing.T) {
	got := toMarkdown("Back up and restore", "Take a full backup and restore it.", readTestdata(t, "doc.html"))
	if want := readTestdata(t, "doc.md"); got != want {
		t.Fatalf("golden mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestMarkdownNoStrayHTML(t *testing.T) {
	got := toMarkdown("T", "", readTestdata(t, "doc.html"))
	if strings.Contains(got, "alert(1)") || strings.Contains(got, "<span") || strings.Contains(got, "<div") {
		t.Fatalf("markup leaked:\n%s", got)
	}
	if strings.Contains(got, "T\n\n\n") {
		t.Fatal("empty description must be skipped")
	}
}

func TestCalloutDivAndAside(t *testing.T) {
	div := `<div class="hm-callout hm-callout--warning"><p class="hm-callout__title">Careful</p><p>Body.</p></div>`
	aside := `<aside class="hm-callout hm-callout--warning"><p class="hm-callout__title">Careful</p><p>Body.</p></aside>`
	a, b := toMarkdown("T", "", div), toMarkdown("T", "", aside)
	if a != b || !strings.Contains(a, "> [!WARNING]\n> **Careful**\n>\n> Body.") {
		t.Fatalf("div:\n%s\naside:\n%s", a, b)
	}
}

func TestPlainText(t *testing.T) {
	got := plainText("<p>One   two</p><script>x()</script><p>three<br>four</p><ul><li>five</li><li>six</li></ul>", 2000)
	if got != "One two three four five six" {
		t.Fatalf("got %q", got)
	}
	long := "<p>" + strings.Repeat("mot\u00e9 ", 800) + "</p>"
	cut := plainText(long, 2000)
	if n := utf8.RuneCountInString(cut); n > 2000 || n < 1990 || !utf8.ValidString(cut) || !strings.HasSuffix(cut, "mot\u00e9") {
		t.Fatalf("cut: %d runes, valid %v, tail %q", n, utf8.ValidString(cut), cut[len(cut)-8:])
	}
	if got := plainText("<p>short</p>", 2000); got != "short" {
		t.Fatalf("got %q", got)
	}
}
