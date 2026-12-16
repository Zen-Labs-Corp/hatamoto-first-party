package main

import (
	"fmt"
	"strings"
	"testing"
)

func TestHomePlacedEntriesSection(t *testing.T) {
	old := placedStub
	t.Cleanup(func() { placedStub = old })
	var scopes []any
	placedStub = func(scope any, i int, field string) string { return "" }
	if out := renderSection(t, "placed_entries", map[string]any{"scope": "home"}); strings.Contains(out, "<section") {
		t.Errorf("empty section printed a wrapper: %q", out)
	}
	placedStub = func(scope any, i int, field string) string {
		scopes = append(scopes, scope)
		if i >= 3 {
			return ""
		}
		return map[string]string{"name": fmt.Sprintf("Spot %d", i), "href": "/e/x", "placement": "Featured · paid placement", "rating": "★★★★☆ 4.0 (2)"}[field]
	}
	out := renderSection(t, "placed_entries", map[string]any{"scope": "home"})
	if n := strings.Count(out, "<li"); n != 3 {
		t.Errorf("%d cards, want 3:\n%s", n, out)
	}
	if n := strings.Count(out, "Featured · paid placement"); n != 3 {
		t.Errorf("%d labels, want 3", n)
	}
	if !strings.Contains(out, `<a class="lst-name" href="/e/x">Spot 2</a>`) || !strings.Contains(out, "4.0") {
		t.Errorf("card incomplete:\n%s", out)
	}
	if scopes[0] != "home" {
		t.Errorf("scope prop not passed: %v", scopes[0])
	}
}

func TestHomeLatestReviewsSection(t *testing.T) {
	old := latestStub
	t.Cleanup(func() { latestStub = old })
	latestStub = func(limit any, i int, field string) string { return "" }
	if out := renderSection(t, "latest_reviews", map[string]any{"limit": 6}); strings.Contains(out, "<section") {
		t.Errorf("empty section printed a wrapper: %q", out)
	}
	var limits []any
	latestStub = func(limit any, i int, field string) string {
		limits = append(limits, limit)
		if i >= 2 {
			return ""
		}
		return map[string]string{"entry": fmt.Sprintf("Place %d", i), "href": "/e/p", "stars_text": "5 out of 5", "body": "Lovely"}[field]
	}
	out := renderSection(t, "latest_reviews", map[string]any{"limit": 4})
	if n := strings.Count(out, "<li"); n != 2 {
		t.Errorf("%d reviews, want 2:\n%s", n, out)
	}
	for _, want := range []string{`aria-label="5 out of 5"`, `<a href="/e/p">Place 1</a>`, "<p>Lovely</p>", "Latest reviews"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if limits[0] != 4 {
		t.Errorf("limit prop not passed: %v", limits[0])
	}
}
