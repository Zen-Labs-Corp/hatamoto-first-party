package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestMailTextExpand(t *testing.T) {
	v := mailVars{Order: "A-1001", Name: "Alex", Shop: "Mug {order}"}
	for _, c := range []struct{ in, want string }{
		{"{order} {name} {shop}", "A-1001 Alex Mug {order}"},
		{"{orders} {Name} {x} {", "{orders} {Name} {x} {"},
		{"{{name}}", "{Alex}"},
		{"", ""},
	} {
		if got := expand(c.in, v); got != c.want {
			t.Errorf("expand(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestMailTextValidate(t *testing.T) {
	long := func(n int) string { return strings.Repeat("é", n) }
	for _, c := range []struct {
		name string
		t    mailText
		bad  int
	}{
		{"subject 150", mailText{Subject: long(150)}, 0},
		{"subject 151", mailText{Subject: long(151)}, 1},
		{"subject newline", mailText{Subject: "a\nb"}, 1},
		{"subject return", mailText{Subject: "a\rb"}, 1},
		{"intro 2000", mailText{Intro: long(2000)}, 0},
		{"intro 2001", mailText{Intro: long(2001)}, 1},
		{"footer 2000", mailText{Footer: long(2000)}, 0},
		{"footer 2001", mailText{Footer: long(2001)}, 1},
		{"intro lines", mailText{Intro: "a\n\nb"}, 0},
		{"subject url", mailText{Subject: "see https://x"}, 1},
		{"intro www", mailText{Intro: "go to WWW.x"}, 1},
		{"footer mailto", mailText{Footer: "MailTo:a@example.com"}, 1},
		{"intro url", mailText{Intro: "HTTPS://x"}, 1},
		{"all broken", mailText{Subject: "http://x", Intro: "www.x", Footer: "mailto:x"}, 3},
		{"bare domain", mailText{Intro: "example.com"}, 0},
	} {
		if got := c.t.validate(); len(got) != c.bad {
			t.Errorf("%s: validate = %v, want %d messages", c.name, got, c.bad)
		}
	}
}

func TestMailTextClean(t *testing.T) {
	got := mailText{Subject: " a\tb ", Intro: "a\r\n\r\nb\n c ", Footer: "  x  "}.clean()
	want := mailText{Subject: "a b", Intro: "a\n\nb\n c", Footer: "x"}
	if got != want {
		t.Errorf("clean = %#v, want %#v", got, want)
	}
}

func TestMailParagraphs(t *testing.T) {
	got := paragraphs("a\r\n\r\nb\n c ")
	if !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("paragraphs = %q", got)
	}
	m, _, err := mailDoc{Intro: got}.out()
	if err != nil {
		t.Fatal(err)
	}
	if m.Text != "a\n\nb\n\nc\n\n" {
		t.Errorf("text = %q", m.Text)
	}
	if m.HTML != "<p>a</p>\n<p>b</p>\n<p>c</p>\n" {
		t.Errorf("html = %q", m.HTML)
	}
}

func TestMailTextEscapes(t *testing.T) {
	d := mailText{Intro: "<b>&"}.apply(mailDoc{}, mailVars{})
	m, _, err := d.out()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(m.HTML, "&lt;b&gt;&amp;") || strings.Contains(m.HTML, "<b>") {
		t.Errorf("html not escaped: %q", m.HTML)
	}
	if m.Text != "<b>&\n\n" {
		t.Errorf("text = %q", m.Text)
	}
}

func TestMailTextEmptyKeepsDoc(t *testing.T) {
	d := mailDoc{Subject: "S", To: "a@example.com", Lead: []string{"l"}, Rows: [][2]string{{"k", "v"}},
		After: []string{"after"}, DefaultIntro: []string{"def"}, Links: [][2]string{{"L", "https://x.example/o"}}}
	got := mailText{}.apply(d, mailVars{Order: "1"})
	if !reflect.DeepEqual(got, d) {
		t.Fatalf("empty text changed the doc: %#v", got)
	}
	a, _, _ := d.out()
	b, _, _ := got.out()
	if a != b {
		t.Errorf("out differs: %#v vs %#v", a, b)
	}
}

func TestMailTextApplyIgnoresBadField(t *testing.T) {
	d := mailDoc{Subject: "S", DefaultIntro: []string{"def"}}
	got := mailText{Subject: "see https://x", Intro: "www.x", Footer: "ok"}.apply(d, mailVars{})
	if got.Subject != "S" || len(got.Intro) != 0 || !reflect.DeepEqual(got.DefaultIntro, []string{"def"}) {
		t.Errorf("bad fields were not ignored: %#v", got)
	}
	if !reflect.DeepEqual(got.Footer, []string{"ok"}) {
		t.Errorf("good footer lost: %#v", got)
	}
}

func TestMailDocOrder(t *testing.T) {
	d := mailDoc{
		Subject: "S", To: "a@example.com",
		Intro: []string{"intro"}, Lead: []string{"lead"}, Rows: [][2]string{{"k", "v"}},
		After: []string{"after"}, DefaultIntro: []string{"def"},
		Links: [][2]string{{"Order", "https://x.example/o"}}, Footer: []string{"foot"},
	}
	m, ok, err := d.out()
	if err != nil || !ok {
		t.Fatal(err)
	}
	wantText := "intro\n\nlead\n\nk: v\n\nafter\n\ndef\n\nOrder: https://x.example/o\n\nfoot\n\n"
	if m.Text != wantText {
		t.Errorf("text = %q, want %q", m.Text, wantText)
	}
	wantHTML := "<p>intro</p>\n<p>lead</p>\n<table><tr><td>k</td><td>v</td></tr>\n</table>\n<p>after</p>\n<p>def</p>\n" +
		"<p>Order: <a href=\"https://x.example/o\">https://x.example/o</a></p>\n<p>foot</p>\n"
	if m.HTML != wantHTML {
		t.Errorf("html = %q, want %q", m.HTML, wantHTML)
	}
}

func TestShopLabel(t *testing.T) {
	for _, c := range []struct {
		f    flow
		want string
	}{
		{flow{ShopName: "Mugs", Sender: "S"}, "Mugs"},
		{flow{Sender: "S"}, "S"},
		{flow{}, "our shop"},
	} {
		if got := shopLabel(c.f); got != c.want {
			t.Errorf("shopLabel = %q, want %q", got, c.want)
		}
	}
}

func TestMailInfos(t *testing.T) {
	if len(mailInfos) != 14 {
		t.Fatalf("%d emails, want 14", len(mailInfos))
	}
	if i, ok := mailInfoOf(mailOwnerLowStock); !ok || i.To != "owner" {
		t.Errorf("owner_low_stock = %v %v", i, ok)
	}
	if _, ok := mailInfoOf("nope"); ok {
		t.Error("unknown name found")
	}
}
