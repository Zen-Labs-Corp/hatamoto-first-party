package main

import (
	"bytes"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// sectionFiles lists every section and partial template of the plugin.
func sectionFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, glob := range []string{"sections/*.html", "partials/*.html"} {
		f, err := filepath.Glob(glob)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f...)
	}
	if len(files) == 0 {
		t.Fatal("no templates found")
	}
	return files
}

// renderSection renders the section type with the given content, through
// html/template as the host's section renderer does.
func renderSection(t *testing.T, typ string, content map[string]any) string {
	t.Helper()
	tpl, err := template.ParseFiles("sections/" + typ + ".html")
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := tpl.ExecuteTemplate(&b, "section-"+typ, map[string]any{"Content": content, "Page": map[string]any{"Path": "/posts/a"}}); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// The host refuses a whole plugin template pack that breaks its markup rules,
// so every section and partial is checked against the same banned list here.
func TestSectionsAvoidBannedMarkup(t *testing.T) {
	routes := map[string]bool{}
	for _, r := range loadManifest(t).Routes {
		if r.Public && r.Method == "POST" {
			routes["/p/members"+r.Path] = true
		}
	}
	for _, file := range sectionFiles(t) {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		lower := strings.ToLower(src)
		for _, bad := range []string{"<textarea", "<script", "<meta", "<iframe", "<svg", "<link", "<object", "<embed", "<base", "<noscript",
			"<dialog", "<template", "<title", "<math", "formaction", "http-equiv", "srcdoc", "xlink:href", "javascript:", "data:", "vbscript:"} {
			if strings.Contains(lower, bad) {
				t.Errorf("%s contains %q", file, bad)
			}
		}
		if regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(src) {
			t.Errorf("%s has an on* attribute", file)
		}
		if strings.HasPrefix(file, "sections/") {
			base := strings.TrimSuffix(filepath.Base(file), ".html")
			if strings.Contains(base, "-") || !strings.Contains(src, `{{define "section-`+base+`"}}`) {
				t.Errorf("%s does not define section-%s", file, base)
			}
		}
		if regexp.MustCompile(`<input\s*\{\{`).MatchString(src) {
			t.Errorf("%s switches an attribute with an action inside a tag", file)
		}
		// Printing actions sit in text or quoted attribute values only: no
		// action directly inside a tag outside quotes.
		if regexp.MustCompile(`<[a-z][^>"']*\{\{`).MatchString(src) {
			t.Errorf("%s has an action inside a tag outside quotes", file)
		}
		for _, f := range regexp.MustCompile(`(?s)<form[^>]*>`).FindAllString(src, -1) {
			m := regexp.MustCompile(`^<form method="post" action="([^"]+)"( data-hm-attr)?>$`).FindStringSubmatch(f)
			if m == nil || !routes[m[1]] {
				t.Errorf("%s: form is not a POST to a declared public route: %s", file, f)
			}
		}
	}
}

// The consent record names the page the form sits on, whatever the owner put
// in the section's source content.
func TestSignupSectionPostsPagePath(t *testing.T) {
	for _, content := range []map[string]any{{}, {"source": "newsletter"}} {
		out := renderSection(t, "members_signup", content)
		if !strings.Contains(out, `name="page" value="/posts/a"`) {
			t.Errorf("content %v: page not the page path: %s", content, out)
		}
	}
	if out := renderSection(t, "members_signup", map[string]any{}); !strings.Contains(out, `data-hm-attr`) {
		t.Errorf("the form does not ask core for the arrival touch: %s", out)
	}
	if out := renderSection(t, "members_signup", map[string]any{}); !strings.Contains(out, `name="source" value="/posts/a"`) {
		t.Errorf("source does not default to the page path: %s", out)
	}
	if out := renderSection(t, "members_signup", map[string]any{"source": "newsletter"}); !strings.Contains(out, `name="source" value="newsletter"`) {
		t.Errorf("owner source lost: %s", out)
	}
}

func TestSignupPlaceholder(t *testing.T) {
	if out := renderSection(t, "members_signup", map[string]any{}); !strings.Contains(out, `autocomplete="email" placeholder="Your email"`) || !strings.Contains(out, "<label>Email<input") {
		t.Errorf("signup input: %s", out)
	}
}

func TestSectionEmailAutocomplete(t *testing.T) {
	re := regexp.MustCompile(`<input[^>]*type="email"[^>]*>`)
	for typ, content := range map[string]map[string]any{
		"members_signin":  {},
		"members_signup":  {},
		"members_pricing": pricingSample(true),
	} {
		inputs := re.FindAllString(renderSection(t, typ, content), -1)
		if len(inputs) == 0 {
			t.Errorf("%s renders no email input", typ)
		}
		for _, in := range inputs {
			if !strings.Contains(in, `autocomplete="email"`) {
				t.Errorf("%s: %s lacks autocomplete", typ, in)
			}
		}
	}
}
