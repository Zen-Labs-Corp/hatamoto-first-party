package main

import (
	"strings"
	"testing"
)

func TestCoverageResultSection(t *testing.T) {
	yes := renderSection(t, "quotes_coverage_result", map[string]any{
		"state": "yes", "code": "KF3", "towns": "Ashby and Upper Ashby", "reply_time": "4 working hours", "no_match_url": "/contact"})
	for _, want := range []string{"Yes, we cover KF3.", "That's Ashby and Upper Ashby.", "Usual reply time: 4 working hours.",
		`href="/get-a-quote"`, `href="/appointments"`, "hm-quotes-result--yes"} {
		if !strings.Contains(yes, want) {
			t.Errorf("yes lacks %q in %s", want, yes)
		}
	}
	bare := renderSection(t, "quotes_coverage_result", map[string]any{"state": "yes", "code": "KF3"})
	if strings.Contains(bare, "That") || strings.Contains(bare, "reply time") {
		t.Errorf("empty towns and reply time must print nothing: %s", bare)
	}
	no := renderSection(t, "quotes_coverage_result", map[string]any{"state": "no", "code": "KF9", "no_match_url": "/contact"})
	for _, want := range []string{"Sorry, KF9 is outside", `href="/contact"`, "hm-quotes-result--no"} {
		if !strings.Contains(no, want) {
			t.Errorf("no lacks %q", want)
		}
	}
	un := renderSection(t, "quotes_coverage_result", map[string]any{"state": "unavailable", "no_match_url": "/help"})
	if !strings.Contains(un, "could not check") || !strings.Contains(un, `href="/help"`) {
		t.Errorf("unavailable = %s", un)
	}
	if out := renderSection(t, "quotes_coverage_result", map[string]any{}); strings.Contains(out, "<section") {
		t.Errorf("empty content rendered %s", out)
	}
	esc := renderSection(t, "quotes_coverage_result", map[string]any{"state": "no", "code": "<script>x</script>", "no_match_url": "/contact"})
	if strings.Contains(esc, "<script>") {
		t.Errorf("code not escaped: %s", esc)
	}
}

func TestCoverageFormSection(t *testing.T) {
	out := renderSection(t, "quotes_coverage", map[string]any{})
	for _, want := range []string{"Do you cover me?", `placeholder="Your postcode"`, ">Check</button>", `action="/p/quotes/coverage"`, `name="postcode"`} {
		if !strings.Contains(out, want) {
			t.Errorf("defaults lack %q in %s", want, out)
		}
	}
	custom := renderSection(t, "quotes_coverage", map[string]any{"heading": "Where we work", "placeholder": "ZIP", "button_label": "Go", "value": `"><script>x</script>`})
	for _, want := range []string{"Where we work", `placeholder="ZIP"`, ">Go</button>"} {
		if !strings.Contains(custom, want) {
			t.Errorf("custom lacks %q in %s", want, custom)
		}
	}
	if strings.Contains(custom, "<script>") {
		t.Errorf("value not escaped: %s", custom)
	}
}
