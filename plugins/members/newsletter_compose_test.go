package main

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const composeContent = `<p>Free <a href="/about">intro</a> and <a href="https://other.example/x">outside</a>.</p>` +
	`<hr class="hm-cut">` +
	`<p>Paid secret text<sup><a href="#fn-1" id="fnref-1">1</a></sup></p>` +
	`<iframe src="https://www.youtube.com/embed/abc" data-thumbnail="https://img.example/t.jpg"></iframe>` +
	`<ol><li id="fn-1">Note <a href="#fnref-1">back</a></li></ol>`

func composeEntity(status string, attrs map[string]any) map[string]any {
	return map[string]any{
		"id": "e1", "status": status, "name": "A title", "path": "/p/post",
		"url": "https://example.org/p/post", "attributes": attrs,
	}
}

func composeHost(t *testing.T, e map[string]any) *fakeHost {
	h := newFakeHost(t)
	h.entities = []map[string]any{e}
	return h
}

var composeSettings = nlSettings{settings: settings{SenderName: "The Paper", PostalAddress: "1 Main St\nTown"}, Footer: "You signed up on our site."}

func TestIssueBody(t *testing.T) {
	composeHost(t, composeEntity("published", map[string]any{attrBody: composeContent, attrAccess: "paid"}))
	b, err := buildIssueBody("e1", composeSettings)
	if err != nil {
		t.Fatal(err)
	}
	if !b.Gated || b.Level != "paid" || b.Subject != "A title" || len(b.Links) != 1 || b.Links[0] != "/about" {
		t.Fatalf("body %+v", b)
	}
	key := []byte("0123456789abcdef0123456789abcdef")
	code := "00112233445566778899aabbccddeeff"
	p := newPersonal(key, b.Origin, code, true)

	full, fullText := b.render("full", p, composeSettings)
	for _, want := range []string{
		"Paid secret text", `id="fnref-1"`, `<li id="fn-1"`, `href="https://example.org/p/post#fnref-1"`,
		`<img src="https://img.example/t.jpg" alt="Watch on www.youtube.com"`,
		`href="https://other.example/x"`, `style="` + emailCSS["p"] + `"`,
		"1 Main St<br>\nTown", "You signed up on our site.", "The Paper",
		`href="` + p.UnsubURL + `"`, "Unsubscribe (one click)", `<img src="` + p.OpenURL + `" width="1" height="1"`,
	} {
		if !strings.Contains(full, want) {
			t.Errorf("full html lacks %s", want)
		}
	}
	if strings.Contains(full, "Subscribe to keep reading") || strings.Contains(full, "hm-link") {
		t.Error("full html has a gate or an unfilled link")
	}
	if !strings.Contains(fullText, "Paid secret text") || !strings.Contains(fullText, "Unsubscribe (one click): "+p.UnsubURL) || !strings.Contains(fullText, "1 Main St\nTown") {
		t.Errorf("full text:\n%s", fullText)
	}
	// The tracked link carries a signed token and its index; the target is stored, not in the query.
	m := regexp.MustCompile(`href="(https://example\.org/p/members/c/([0-9a-f.]+)\?l=0)"`).FindStringSubmatch(full)
	if m == nil {
		t.Fatalf("no tracked link in:\n%s", full)
	}
	if got, ok := verifyTok(key, kindClick(0), m[2]); !ok || got != code {
		t.Error("click token does not verify for link 0")
	}
	if _, ok := verifyTok(key, kindClick(1), m[2]); ok {
		t.Error("click token verifies for another link")
	}

	teaser, teaserText := b.render("teaser", p, composeSettings)
	for _, want := range []string{"Free", "Paid readers only below this line.", `href="https://example.org/subscribe?from=%2Fp%2Fpost"`, "Subscribe to keep reading", `href="` + p.UnsubURL + `"`} {
		if !strings.Contains(teaser, want) {
			t.Errorf("teaser html lacks %s", want)
		}
	}
	for _, bad := range []string{"Paid secret", "youtube", "fnref", "t.jpg"} {
		if strings.Contains(teaser, bad) || strings.Contains(teaserText, bad) {
			t.Errorf("teaser leaks %q", bad)
		}
	}
	if !strings.Contains(teaserText, "Subscribe to keep reading: https://example.org/subscribe?from=%2Fp%2Fpost") {
		t.Errorf("teaser text:\n%s", teaserText)
	}
}

func TestIssueBodyUntracked(t *testing.T) {
	composeHost(t, composeEntity("scheduled", map[string]any{attrBody: composeContent, attrAccess: "members"}))
	b, err := buildIssueBody("e1", composeSettings)
	if err != nil {
		t.Fatal(err)
	}
	p := newPersonal([]byte("0123456789abcdef0123456789abcdef"), b.Origin, "00112233445566778899aabbccddeeff", false)
	h, text := b.render("teaser", p, composeSettings)
	if strings.Contains(h, "/p/members/c/") || strings.Contains(h, "/p/members/o/") || strings.Contains(h, "<img") {
		t.Errorf("tracking present with track off:\n%s", h)
	}
	if !strings.Contains(h, `href="https://example.org/about"`) || !strings.Contains(text, "https://example.org/about") || !strings.Contains(h, "Members only below this line.") {
		t.Errorf("plain link or gate line missing:\n%s\n%s", h, text)
	}
	if !strings.Contains(h, "/p/members/unsubscribe?t=") {
		t.Error("unsubscribe link missing")
	}
}

func TestIssueBodyTeaserRules(t *testing.T) {
	words := strings.TrimSpace(strings.Repeat("word ", 80))
	for name, tc := range map[string]struct {
		attrs map[string]any
		want  string
		not   string
	}{
		"excerpt": {map[string]any{attrBody: "<p>" + words + "</p>", attrExcerpt: "The excerpt.", attrAccess: "paid"}, "The excerpt.", "word"},
		"words":   {map[string]any{attrBody: "<p>" + words + "</p>", attrAccess: map[string]any{"level": "tiers", "tiers": []string{"gold"}}}, strings.TrimSpace(strings.Repeat("word ", 55)), strings.Repeat("word ", 56)},
		"unknown": {map[string]any{attrBody: "<p>x</p><hr class='hm-cut'><p>hidden</p>", attrAccess: 7}, "<p", "hidden"},
	} {
		composeHost(t, composeEntity("published", tc.attrs))
		b, err := buildIssueBody("e1", composeSettings)
		if err != nil || !b.Gated {
			t.Fatalf("%s: %v %+v", name, err, b)
		}
		if !strings.Contains(b.TeaserHTML, tc.want) || strings.Contains(b.TeaserHTML, tc.not) || strings.Contains(b.TeaserText, "hidden") {
			t.Errorf("%s: teaser %q", name, b.TeaserHTML)
		}
	}
	composeHost(t, composeEntity("published", map[string]any{attrBody: "<p>x</p>", attrAccess: map[string]any{"level": "tiers", "tiers": []string{"gold", "silver"}}}))
	if b, _ := buildIssueBody("e1", composeSettings); b.Level != "tiers" || len(b.Tiers) != 2 {
		t.Errorf("tiers %+v", b)
	}
}

func TestIssueBodyPublicIsFullForEveryone(t *testing.T) {
	composeHost(t, composeEntity("published", map[string]any{attrBody: composeContent}))
	b, err := buildIssueBody("e1", composeSettings)
	if err != nil || b.Gated || b.Level != "public" {
		t.Fatalf("%v %+v", err, b)
	}
	p := newPersonal([]byte("0123456789abcdef0123456789abcdef"), b.Origin, "00112233445566778899aabbccddeeff", true)
	full, _ := b.render("full", p, composeSettings)
	teaser, _ := b.render("teaser", p, composeSettings)
	if full != teaser || !strings.Contains(full, "Paid secret text") || strings.Contains(full, "Subscribe to keep reading") {
		t.Error("a public post is not sent whole to everyone")
	}
}

func TestIssueBodyRefusals(t *testing.T) {
	for _, status := range []string{"draft", "archived", "trashed", ""} {
		composeHost(t, composeEntity(status, map[string]any{attrBody: "<p>x</p>"}))
		if _, err := buildIssueBody("e1", composeSettings); !errors.Is(err, errNotSendable) {
			t.Errorf("status %q: %v", status, err)
		}
	}
	composeHost(t, composeEntity("published", map[string]any{attrBody: "<p>x</p>"}))
	if _, err := buildIssueBody("gone", composeSettings); !errors.Is(err, errNotSendable) {
		t.Errorf("not found: %v", err)
	}

	h := composeHost(t, composeEntity("published", map[string]any{attrBody: "<p>x</p>"}))
	h.hostErr[sdk.FnEntitiesGet] = &sdk.HostError{Code: sdk.ErrInternal, Message: "x"}
	if _, err := buildIssueBody("e1", composeSettings); err == nil || errors.Is(err, errNotSendable) {
		t.Errorf("a host failure must not read as not sendable: %v", err)
	}

	// A gated post whose body is withheld is never built from the teaser.
	e := composeEntity("published", map[string]any{attrBody: "<p>teaser</p>", attrAccess: "paid"})
	e["body_withheld"] = true
	composeHost(t, e)
	if _, err := buildIssueBody("e1", composeSettings); !errors.Is(err, errWithheld) {
		t.Errorf("withheld: %v", err)
	}
	e["attributes"] = map[string]any{attrBody: "<p>whole</p>"}
	composeHost(t, e)
	if _, err := buildIssueBody("e1", composeSettings); err != nil {
		t.Errorf("a public post is sendable even with the flag: %v", err)
	}

	// No origin: relative url and no sign-in page.
	e = composeEntity("published", map[string]any{attrBody: "<p>x</p>"})
	e["url"] = "/p/post"
	composeHost(t, e)
	if _, err := buildIssueBody("e1", composeSettings); !errors.Is(err, errNoOrigin) {
		t.Errorf("no origin: %v", err)
	}

	composeHost(t, composeEntity("published", map[string]any{attrBody: "<p>" + strings.Repeat("x", 300<<10) + "</p>"}))
	if _, err := buildIssueBody("e1", composeSettings); !errors.Is(err, errTooLarge) {
		t.Errorf("too large: %v", err)
	}
}

func TestIssueBodySubject(t *testing.T) {
	e := composeEntity("published", map[string]any{attrBody: "<p>x</p>"})
	e["name"] = "Line one\r\nLine two " + strings.Repeat("é", 300)
	composeHost(t, e)
	b, err := buildIssueBody("e1", composeSettings)
	if err != nil || strings.ContainsAny(b.Subject, "\r\n") || len(b.Subject) < 199 || len(b.Subject) > 200 || !utf8.ValidString(b.Subject) {
		t.Fatalf("%v subject %q (%d bytes)", err, b.Subject, len(b.Subject))
	}
}

// The host refuses a subject over 200 bytes: the cut is by bytes, on a rune
// boundary, whatever the script.
func TestTruncateBytes(t *testing.T) {
	jp := strings.Repeat("日本語", 40) // 3 bytes a letter
	for _, tc := range []struct {
		in   string
		want int
	}{{"short", 5}, {strings.Repeat("a", 250), 200}, {jp, 198}, {"x" + strings.Repeat("é", 150), 199}} {
		got := truncateBytes(tc.in, 200)
		if len(got) != tc.want || !utf8.ValidString(got) || !strings.HasPrefix(tc.in, got) {
			t.Errorf("%.12q... -> %d bytes, want %d", tc.in, len(got), tc.want)
		}
	}
	e := composeEntity("published", map[string]any{attrBody: "<p>x</p>"})
	e["name"] = strings.Repeat("日", 80)
	composeHost(t, e)
	if b, err := buildIssueBody("e1", composeSettings); err != nil || len(b.Subject) > 200 || b.Subject == "" {
		t.Errorf("subject of a long Japanese title: %v %d bytes", err, len(b.Subject))
	}
}

func TestListUnsubHeadersValues(t *testing.T) {
	got := listUnsubHeaders("https://example.org/p/members/unsubscribe?t=abc")
	want := [][2]string{
		{"List-Unsubscribe", "<https://example.org/p/members/unsubscribe?t=abc>"},
		{"List-Unsubscribe-Post", "List-Unsubscribe=One-Click"},
	}
	if mustJSON(got) != mustJSON(want) {
		t.Fatalf("%s", mustJSON(got))
	}
}

// Each mail part is within maxMailPart, but Postmark carries both in one
// message capped at pmMaxOne: the plan refuses it instead of failing every row.
func TestIssueBodyPostmarkSingleMessageCap(t *testing.T) {
	composeHost(t, composeEntity("published", map[string]any{attrBody: "<p>" + strings.Repeat("x", 200<<10) + "</p>"}))
	if _, err := buildIssueBody("e1", composeSettings); err != nil {
		t.Fatalf("site mail has no single-message cap: %v", err)
	}
	pm := composeSettings
	pm.Provider = "postmark"
	if _, err := buildIssueBody("e1", pm); !errors.Is(err, errTooLarge) {
		t.Errorf("postmark: %v", err)
	}
	composeHost(t, composeEntity("published", map[string]any{attrBody: "<p>" + strings.Repeat("x", 20<<10) + "</p>"}))
	if _, err := buildIssueBody("e1", pm); err != nil {
		t.Errorf("a normal post is planned: %v", err)
	}
}

// An entry with audio opens with its episode line and a Listen button in both
// bodies; one without audio is mailed as before.
func TestIssueBodyListenBlock(t *testing.T) {
	attrs := map[string]any{attrBody: "<p>Show notes.</p>", "audio": "https://example.org/a.mp3", "episode_number": 49, "season": "3"}
	composeHost(t, composeEntity("published", attrs))
	b, err := buildIssueBody("e1", composeSettings)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"full": b.FullHTML, "teaser": b.TeaserHTML} {
		if !strings.Contains(body, "Episode 49 · Season 3") || !strings.Contains(body, `href="hm-link:0"`) || !strings.Contains(body, "Listen</a>") || strings.Index(body, "Listen") > strings.Index(body, "Show notes.") {
			t.Errorf("%s: %s", name, body)
		}
	}
	if len(b.Links) != 1 || b.Links[0] != "/p/post" || !strings.Contains(b.FullText, "Listen") {
		t.Errorf("links %v text %q", b.Links, b.FullText)
	}

	delete(attrs, "audio")
	composeHost(t, composeEntity("published", attrs))
	plain, err := buildIssueBody("e1", composeSettings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain.FullHTML, "Listen") || strings.Contains(plain.FullHTML, "Episode") || len(plain.Links) != 0 || plain.FullHTML != "<p"+strings.SplitN(plain.FullHTML, "<p", 2)[1] {
		t.Errorf("no audio: %s %v", plain.FullHTML, plain.Links)
	}
}
