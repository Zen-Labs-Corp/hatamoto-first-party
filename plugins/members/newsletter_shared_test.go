package main

import (
	"regexp"
	"strings"
	"testing"
)

var tagRe = regexp.MustCompile(`\{\{([a-z0-9]+)\}\}`)

// fill is the one-pass tag fill a template engine does for plain values.
func fill(tpl string, model map[string]string) string {
	return tagRe.ReplaceAllStringFunc(tpl, func(m string) string { return model[m[2:len(m)-2]] })
}

func TestSharedBodyEqualsRender(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	code := "00112233445566778899aabbccddeeff"
	posts := map[string]string{
		"plain":   composeContent,
		"braces":  `<p>Use {{name}} and }} and {{{x}}} here {</p><p><a href="/about">a</a></p>`,
		"brace-a": `<p>{ <a href="/about">a</a> } {{ }}</p>`,
		"links": `<p><a href="/a">1</a> <a href="/b">2</a> <a href="/a">3</a> <a href="/c">4</a> <a href="/d">5</a> <a href="/e">6</a></p>` +
			`<hr class="hm-cut"><p>Paid {{secret}}</p>`,
	}
	for name, content := range posts {
		for _, access := range []any{"paid", "public"} {
			composeHost(t, composeEntity("published", map[string]any{attrBody: content, attrAccess: access}))
			b, err := buildIssueBody("e1", composeSettings)
			if err != nil {
				t.Fatal(err)
			}
			for _, idx := range [][]int{nil, {0, -1, 2, 3, 4, 5}} {
				b.ClickIdx = idx
				for _, variant := range []string{"full", "teaser"} {
					for _, track := range []bool{true, false} {
						sb, ok := b.shared(b.Subject, variant, track, composeSettings)
						if !ok {
							t.Fatalf("%s/%v/%s/%v: not ok", name, access, variant, track)
						}
						for _, v := range []string{sb.HTML, sb.Text, sb.Subject} {
							if strings.Contains(v, "{{{") || strings.Contains(v, tokMark) {
								t.Fatalf("%s: template has a triple brace or a sentinel:\n%s", name, v)
							}
						}
						h, tx := b.render(variant, newPersonal(key, b.Origin, code, track), composeSettings)
						m := sharedModel(key, code, track, sb)
						if fill(sb.HTML, m) != h || fill(sb.Text, m) != tx || fill(sb.Subject, m) != b.Subject {
							t.Errorf("%s/%v/%s/track=%v/idx=%v: filled template differs from render", name, access, variant, track, idx)
						}
						if !track && len(sb.Clicks) != 0 {
							t.Errorf("clicks listed with tracking off")
						}
					}
				}
			}
		}
	}
}

func TestSharedBodyClicksAreDeduped(t *testing.T) {
	composeHost(t, composeEntity("published", map[string]any{attrBody: `<p><a href="/a">1</a> <a href="/a">2</a></p>`}))
	b, _ := buildIssueBody("e1", composeSettings)
	sb, ok := b.shared(b.Subject, "full", true, composeSettings)
	if !ok {
		t.Fatal("not ok")
	}
	seen := map[int]bool{}
	for _, c := range sb.Clicks {
		if seen[c] {
			t.Fatalf("click %d listed twice: %v", c, sb.Clicks)
		}
		seen[c] = true
	}
	if len(sb.Clicks) == 0 {
		t.Fatal("no clicks")
	}
}

func TestSharedBodyRefusesTripleBrace(t *testing.T) {
	composeHost(t, composeEntity("published", map[string]any{attrBody: "<p>a {}} b</p>"}))
	b, _ := buildIssueBody("e1", composeSettings)
	if _, ok := b.shared(b.Subject, "full", true, composeSettings); ok {
		t.Fatal("text that escapes to a triple brace accepted")
	}
}

func TestSharedBodyRefusesSentinel(t *testing.T) {
	composeHost(t, composeEntity("published", map[string]any{attrBody: "<p>x\x01k\x01</p>"}))
	b, _ := buildIssueBody("e1", composeSettings)
	if _, ok := b.shared(b.Subject, "full", true, composeSettings); ok {
		t.Fatal("sentinel in the post accepted")
	}
	composeHost(t, composeEntity("published", map[string]any{attrBody: "<p>x</p>"}))
	b, _ = buildIssueBody("e1", composeSettings)
	s := composeSettings
	s.Footer = "a\x01b"
	if _, ok := b.shared(b.Subject, "full", true, s); ok {
		t.Fatal("sentinel in the footer accepted")
	}
}
