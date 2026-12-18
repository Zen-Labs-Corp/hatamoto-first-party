package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// readUI reads a file of ui/ only.
func readUI(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("ui/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The admin page runs under a strict CSP: no inline script or style, no HTML
// from strings, no navigation, no network.
func TestUIHasNoInlineCodeOrMarkupInjection(t *testing.T) {
	banned := []string{
		"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function",
		" style=", `setAttribute("style"`, `setAttribute('style'`, ".style.", ".style[", "cssText",
		"onclick=", "onload=", "onchange=", "<style", "<a ", "javascript:", "fetch(", "XMLHttpRequest",
		" download=", ".download", "location.href", "window.open",
	}
	for _, name := range []string{"index.html", "app.js", "app.css"} {
		src := readUI(t, name)
		for _, b := range banned {
			if strings.Contains(src, b) {
				t.Errorf("ui/%s contains %q", name, b)
			}
		}
	}
	for _, name := range []string{"index.html", "app.css"} {
		if m := regexp.MustCompile(`https?://[^"')\s]*`).FindString(readUI(t, name)); m != "" {
			t.Errorf("ui/%s loads or links %q", name, m)
		}
	}
}

func TestUIIndexLoadsOnlyBridgeAndApp(t *testing.T) {
	html := readUI(t, "index.html")
	var srcs []string
	for _, m := range regexp.MustCompile(`<script[^>]*>`).FindAllString(html, -1) {
		s := regexp.MustCompile(`src="([^"]*)"`).FindStringSubmatch(m)
		if s == nil {
			t.Fatalf("inline script %q", m)
		}
		srcs = append(srcs, s[1])
	}
	if len(srcs) != 2 || srcs[0] != "/plugin-ui/_sdk/bridge.js" || srcs[1] != "app.js" {
		t.Fatalf("scripts %v", srcs)
	}
}

// The page ships one stylesheet of its own: the frame cannot reach the admin
// tokens, so app.css carries them.
func TestUIHasOneOwnStylesheet(t *testing.T) {
	links := regexp.MustCompile(`<link[^>]*>`).FindAllString(readUI(t, "index.html"), -1)
	if len(links) != 1 || !strings.Contains(links[0], `href="app.css"`) {
		t.Fatalf("links %v", links)
	}
	css := readUI(t, "app.css")
	for _, bad := range []string{"100vh", "height: 100%"} {
		if strings.Contains(css, bad) {
			t.Errorf("ui/app.css contains %q", bad)
		}
	}
}

func TestUIHasTabsAndColumns(t *testing.T) {
	html := readUI(t, "index.html")
	for _, id := range []string{"tab-inventory", "tab-enquiries", "tab-map", "tab-alerts"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("ui/index.html lacks the %s button", id)
		}
	}
	if m := regexp.MustCompile(`<button id="tab-alerts"[^>]*>`).FindString(html); !strings.Contains(m, "hidden") || strings.Contains(m, "disabled") {
		t.Errorf("tab-alerts must start hidden (the owner sees it) and not disabled: %q", m)
	}
	if m := regexp.MustCompile(`<button id="tab-enquiries"[^>]*>`).FindString(html); m == "" || strings.Contains(m, "disabled") {
		t.Errorf("tab-enquiries must be enabled: %q", m)
	}
	for _, h := range []string{"Entry", "Status", "Price", "Days listed", "Enquiries", "Booked", "Alert matches", "State", "Attempts", "Next try"} {
		if !strings.Contains(html, "<th>"+h+"</th>") {
			t.Errorf("ui/index.html lacks the %q column", h)
		}
	}
	for _, id := range []string{"q", "status", "market", "export", "rows", "footer", "pager", "csv", "notice",
		"panel-enquiries", "enq-status", "enq-entry", "enq-rows", "enq-export", "enq-csv", "enq-notice",
		"panel-alerts", "alerts-rows", "alerts-counts", "alerts-pager", "panel-map", "map-geocoder", "map-counts", "map-rows", "map-queue-all"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("ui/index.html lacks #%s", id)
		}
	}
}

func TestUIHasSuggestTabs(t *testing.T) {
	html := readUI(t, "index.html")
	for _, id := range []string{"tab-edits", "tab-submissions"} {
		m := regexp.MustCompile(`<button id="` + id + `"[^>]*>`).FindString(html)
		if m == "" || !strings.Contains(m, "hidden") || strings.Contains(m, "disabled") {
			t.Errorf("%s must exist, start hidden and not disabled: %q", id, m)
		}
	}
	for _, id := range []string{"panel-edits", "edits-off", "edits-switch", "edits", "edits-rows", "edits-pager",
		"panel-submissions", "subs-switch", "subs", "subs-rows", "subs-pager"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("ui/index.html lacks #%s", id)
		}
	}
	for _, h := range []string{"Change", "From", "Sent", "Actions", "Name", "Details", "Possible duplicate"} {
		if !strings.Contains(html, "<th>"+h+"</th>") {
			t.Errorf("ui/index.html lacks the %q column", h)
		}
	}
}

// The placement tabs come last, hidden until the owner is known, each with
// its panel, and the page never shows a key.
func TestUIHasPlacementTabs(t *testing.T) {
	html := readUI(t, "index.html")
	tabs := regexp.MustCompile(`id="tab-([a-z]+)"`).FindAllStringSubmatch(html, -1)
	if n := len(tabs); n < 2 || tabs[n-2][1] != "featured" || tabs[n-1][1] != "plans" {
		t.Errorf("the featured and plans tabs are not last: %v", tabs)
	}
	for _, id := range []string{"tab-featured", "tab-plans"} {
		if !regexp.MustCompile(`id="` + id + `"[^>]*\bhidden\b`).MatchString(html) {
			t.Errorf("%s is not hidden by default", id)
		}
	}
	for _, id := range []string{"panel-featured", "panel-plans", "featured-rows", "plans-rows", "plans-form", "featured-comp"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("ui/index.html lacks %s", id)
		}
	}
	js := readUI(t, "app.js")
	for _, bad := range []string{"stripe_secret_key", "stripe_webhook_secret", "payment_intent", "confirm("} {
		if strings.Contains(js, bad) {
			t.Errorf("ui/app.js mentions %q", bad)
		}
	}
	if m := regexp.MustCompile(`(?i)\bhome\b`).FindString(js + html); m != "" {
		t.Errorf("ui uses the word %q", m)
	}
}

// The Credits and sales tab sits before the Featured tab, starts hidden, has its
// panel, and the page never shows a key or a card.
func TestUISalesTab(t *testing.T) {
	html := readUI(t, "index.html")
	tabs := regexp.MustCompile(`id="tab-([a-z]+)"`).FindAllStringSubmatch(html, -1)
	idx := map[string]int{}
	for i, m := range tabs {
		idx[m[1]] = i
	}
	if s, ok := idx["sales"]; !ok || s >= idx["featured"] {
		t.Errorf("tab-sales is missing or not before tab-featured: %v", tabs)
	}
	if m := regexp.MustCompile(`<button id="tab-sales"[^>]*>`).FindString(html); !strings.Contains(m, "hidden") || strings.Contains(m, "disabled") {
		t.Errorf("tab-sales must start hidden and not disabled: %q", m)
	}
	for _, id := range []string{"panel-sales", "sales-summary", "sales-notes", "cplans", "cplans-rows", "cplans-form", "sales", "sales-rows", "sales-pager", "sales-csv"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("ui/index.html lacks #%s", id)
		}
	}
	for _, want := range []string{"Promotion codes, receipts and refunds are handled in your Stripe account.", "After a refund, remove the buyer's unused credits in Contributors."} {
		if !strings.Contains(html, want) {
			t.Errorf("ui/index.html lacks %q", want)
		}
	}
	js := readUI(t, "app.js")
	for _, bad := range []string{"stripe_secret_key", "stripe_webhook_secret", "payment_intent", "confirm(", "/admin/packages", "/admin/sales.csv"} {
		if strings.Contains(js, bad) {
			t.Errorf("ui/app.js mentions %q", bad)
		}
	}
	if n := strings.Count(js, `"reports", "sales", "featured"`); n != 2 {
		t.Errorf("sales is in %d of the 2 tab lists", n)
	}
}

// The Reviews and Reports tabs start hidden (the owner sees them), have their
// panels, and call only the owner routes the manifest declares.
func TestUIReviewsAndReportsTabs(t *testing.T) {
	html := readUI(t, "index.html")
	for _, id := range []string{"tab-reviews", "tab-reports"} {
		if m := regexp.MustCompile(`<button id="` + id + `"[^>]*>`).FindString(html); !strings.Contains(m, "hidden") || strings.Contains(m, "disabled") {
			t.Errorf("%s must start hidden and not disabled: %q", id, m)
		}
	}
	for _, id := range []string{"panel-reviews", "reviews-rows", "reviews-pager", "panel-reports", "reports-switch", "reports-rows", "reports-pager"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("ui/index.html lacks #%s", id)
		}
	}
	if !strings.Contains(html, "only you remove reviews. Every decision goes by email with the reason.") {
		t.Error("ui/index.html lacks the fairness note of the Reports tab")
	}
	js := readUI(t, "app.js")
	declared := string(mustRead(t, "plugin.json"))
	calls := regexp.MustCompile("api\\(\"(?:GET|POST)\", `?\"?(/admin/(?:reviews|reports)[^`\",]*)").FindAllStringSubmatch(js, -1)
	if len(calls) != 4 {
		t.Fatalf("app.js has %d review or report route calls, want 4", len(calls))
	}
	for _, call := range calls {
		path := regexp.MustCompile(`\$\{[^}]*\}`).ReplaceAllString(call[1], "{x}")
		want := map[string]string{"/admin/reviews": "/admin/reviews", "/admin/reviews/{x}/{x}": "/admin/reviews/{id}/{action}",
			"/admin/reports": "/admin/reports", "/admin/reports/{x}/{x}": "/admin/reports/{id}/{action}"}[path]
		if want == "" || !strings.Contains(declared, `"path": "`+want+`"`) {
			t.Errorf("app.js calls %q, which the manifest does not declare", call[1])
		}
	}
}

func mustRead(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A panel section that is never closed swallows the panels after it: they end
// up inside a hidden panel and never show. Every tag must balance and every
// panel-* section must sit at the same depth.
func TestUIPanelsAreSiblings(t *testing.T) {
	tag := regexp.MustCompile(`(?s)<!--.*?-->|<(/?)([a-zA-Z][a-zA-Z0-9]*)([^>]*)>`)
	void := map[string]bool{"input": true, "meta": true, "link": true, "br": true, "img": true, "hr": true}
	var stack []string
	depth := map[string]int{}
	for _, m := range tag.FindAllStringSubmatch(readUI(t, "index.html"), -1) {
		if m[2] == "" || void[strings.ToLower(m[2])] || strings.HasSuffix(m[3], "/") {
			continue
		}
		name := strings.ToLower(m[2])
		if m[1] == "/" {
			if len(stack) == 0 || stack[len(stack)-1] != name {
				t.Fatalf("</%s> closes %v", name, stack)
			}
			stack = stack[:len(stack)-1]
			continue
		}
		if id := regexp.MustCompile(`\bid="(panel-[a-z]+)"`).FindStringSubmatch(m[3]); name == "section" && id != nil {
			depth[id[1]] = len(stack)
		}
		stack = append(stack, name)
	}
	if len(stack) != 0 {
		t.Errorf("unclosed tags: %v", stack)
	}
	if len(depth) < 5 {
		t.Fatalf("found %d panels", len(depth))
	}
	for id, d := range depth {
		if d != depth["panel-map"] {
			t.Errorf("%s is at depth %d, panel-map at %d: a panel is not closed", id, d, depth["panel-map"])
		}
	}
}

func TestUIHasWaitingTab(t *testing.T) {
	html := readUI(t, "index.html")
	if m := regexp.MustCompile(`<button id="tab-waiting"[^>]*>`).FindString(html); m == "" || !strings.Contains(m, "hidden") || strings.Contains(m, "disabled") {
		t.Errorf("tab-waiting must exist, start hidden and not disabled: %q", m)
	}
	for _, id := range []string{"panel-waiting", "waiting", "waiting-rows", "waiting-pager"} {
		if !strings.Contains(html, `id="`+id+`"`) {
			t.Errorf("ui/index.html lacks #%s", id)
		}
	}
	for _, h := range []string{"Entry", "Contributor", "Why it waits", "Actions"} {
		if !strings.Contains(html, "<th>"+h+"</th>") {
			t.Errorf("ui/index.html lacks the %q column", h)
		}
	}
	js := readUI(t, "app.js")
	if n := strings.Count(js, `"waiting", "reviews"`); n != 2 {
		t.Errorf("waiting is in %d of the 2 tab lists", n)
	}
	for _, want := range []string{`"/admin/submissions", null`, `view: "posts"`, "post_approve", "post_stage", "post_reject", `runInputs("stage_suggestion"`} {
		if !strings.Contains(js, want) {
			t.Errorf("ui/app.js lacks %s", want)
		}
	}
}
