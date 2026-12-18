package main

import (
	"regexp"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const reviewsDocJSON = `{"entry":{"name":"Cedar Hall"},"rating":{"avg":"4.3","count":2,"stars":"★★★★☆"},
"items":[{"id":7,"stars":5,"stars_text":"5 out of 5","name":"Sam <b>","visited":"Oct 2026","date":"2026-10-12","body":"Lovely <i>place</i>.","reply":{"body":"Thank you."}},
{"id":6,"stars":4,"stars_text":"4 out of 5","name":"Lee","visited":"Sep 2026","date":"2026-10-01","body":"Fine.","reply":null}],
"more":3,"form":{"min":50,"max":2000,"months":[{"v":"2026-12","l":"Dec 2026"},{"v":"2026-11","l":"Nov 2026"}]}}`

const reviewsEmptyDocJSON = `{"entry":{"name":"Cedar Hall"},"rating":{"avg":"","count":0,"stars":""},"items":[],"more":0,"form":{"min":50,"max":2000,"months":[{"v":"2026-12","l":"Dec 2026"}]}}`

// renderReviews renders the review section with doc as the view model the
// render.page filter sets for the entry in content (no doc: no view model).
func renderReviews(t *testing.T, content map[string]any, doc string) string {
	t.Helper()
	c := map[string]any{}
	for k, v := range content {
		c[k] = v
	}
	if m, ok := reviewsDoc(doc).(map[string]any); ok && c["entry"] != nil {
		m["id"] = c["entry"]
		c["lst"] = m
	}
	return renderSection(t, "listing_reviews", c)
}

func TestReviewBlockForm(t *testing.T) {
	out := renderReviews(t, map[string]any{"entry": "e1"}, reviewsDocJSON)
	radios := regexp.MustCompile(`<label><input type="radio" name="stars" value="[1-5]" required> [1-5]</label>`).FindAllString(out, -1)
	if len(radios) != 5 {
		t.Errorf("%d labelled radios, want 5", len(radios))
	}
	if strings.Count(out, `type="radio"`) != 5 {
		t.Error("a radio sits outside a label")
	}
	for _, want := range []string{
		`<fieldset>`, `<legend>Your rating</legend>`, `</fieldset>`,
		`<form method="post" action="/p/listings/r/new" class="lst-form"><input type="hidden" name="e" value="e1">`,
		`<label>Your review (at least 50 characters) <input type="text" name="text" required minlength="50" maxlength="2000"></label>`,
		`<option value="2026-12">Dec 2026</option>`, `<option value="2026-11">Nov 2026</option>`,
		`<label>Name shown <input name="name" maxlength="60" required></label>`,
		`<label>Email (never shown) <input type="email" name="email" required></label>`,
		`<input type="checkbox" name="declare" value="1" required>`, `<button type="submit">Send review</button>`,
		`<section class="lst lst-reviews-block" id="reviews">`,
		`<span class="lst-stars" aria-label="4.3 out of 5">★★★★☆</span> 4.3 · 2 reviews`,
		`<strong>Sam &lt;b&gt;</strong> visited Oct 2026`, `Lovely &lt;i&gt;place&lt;/i&gt;.`,
		`<div class="lst-reply"><p><strong>Reply from Cedar Hall</strong></p><p>Thank you.</p></div>`,
		`3 more reviews`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	for _, bad := range []string{"<script", "<textarea", "@", "<b>", "<i>"} {
		if strings.Contains(out, bad) {
			t.Errorf("output holds %q", bad)
		}
	}
	if regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(out) {
		t.Error("output has an on* attribute")
	}
	if strings.Contains(out, "How we check reviews") {
		t.Error("policy link without text content")
	}
}

func TestReviewBlockReportForms(t *testing.T) {
	out := renderReviews(t, map[string]any{"entry": "e1"}, reviewsDocJSON)
	if n := strings.Count(out, `action="/p/listings/r/report"`); n != 3 {
		t.Fatalf("%d report forms, want 3 (two reviews, one reply)", n)
	}
	for _, want := range []string{
		`<input type="hidden" name="review" value="7"><input type="hidden" name="target" value="review">`,
		`<input type="hidden" name="review" value="7"><input type="hidden" name="target" value="reply">`,
		`<input type="hidden" name="review" value="6"><input type="hidden" name="target" value="review">`,
		`<summary>Report this review</summary>`, `<summary>Report this reply</summary>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	if strings.Contains(out, `value="6"><input type="hidden" name="target" value="reply"`) {
		t.Error("a review without a reply offers a reply report")
	}
}

func TestReviewBlockEmptyShowsFormOnly(t *testing.T) {
	out := renderReviews(t, map[string]any{"entry": "e1"}, reviewsEmptyDocJSON)
	if strings.Contains(out, `<ul class="lst-reviews">`) || strings.Contains(out, "lst-report") || !strings.Contains(out, "No reviews yet.") {
		t.Errorf("empty block: %s", out)
	}
	if !strings.Contains(out, `action="/p/listings/r/new"`) {
		t.Error("no review form")
	}
	// No answer from the func (unknown entry, host error): nothing at all.
	if got := strings.TrimSpace(renderReviews(t, map[string]any{"entry": "e1"}, "")); got != "" {
		t.Errorf("no doc rendered %q", got)
	}
}

func TestReviewSectionPolicyLinks(t *testing.T) {
	content := map[string]any{"entry": "e1", "text": map[string]any{"review_policy_path": "/review-policy", "content_rules_path": "/content-rules"}}
	out := renderReviews(t, content, reviewsDocJSON)
	if !strings.Contains(out, `<p class="lst-review-links"><a href="/review-policy">How we check reviews</a> · <a href="/content-rules">Content rules</a></p>`) {
		t.Errorf("links: %s", out)
	}
	content["text"] = map[string]any{"review_policy_path": "/review-policy"}
	out = renderReviews(t, content, reviewsDocJSON)
	if !strings.Contains(out, `<a href="/review-policy">How we check reviews</a></p>`) || strings.Contains(out, "Content rules") {
		t.Errorf("one link: %s", out)
	}
	if got := renderReviews(t, map[string]any{"text": map[string]any{}}, reviewsDocJSON); strings.TrimSpace(got) != "" {
		t.Errorf("no entry rendered %q", got)
	}
}

func renderLatest(t *testing.T, content map[string]any, doc string) string {
	t.Helper()
	c := map[string]any{}
	for k, v := range content {
		c[k] = v
	}
	if items := reviewsDoc(doc); items != nil {
		c["lst"] = map[string]any{"latest": true, "items": items}
	}
	return renderSection(t, "listing_reviews", c)
}

func TestLatestReviewsSection(t *testing.T) {
	doc := `[{"stars":5,"stars_text":"5 out of 5","name":"Sam","entry":"Cedar <Hall>","href":"/places/cedar-hall","body":"Lovely."},
{"stars":3,"stars_text":"3 out of 5","name":"Lee","entry":"Birch House","href":"/places/birch-house","body":"Fine."}]`
	out := renderLatest(t, nil, doc)
	for _, want := range []string{`<section class="lst lst-latest">`, `<h2>Latest reviews</h2>`, `<ul class="lst-reviews">`,
		`<li><p class="lst-stars" aria-label="5 out of 5">5 out of 5</p><a href="/places/cedar-hall">Cedar &lt;Hall&gt;</a><p>Lovely.</p></li>`,
		`<a href="/places/birch-house">Birch House</a>`} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, empty := range []string{"[]", ""} {
		if got := renderLatest(t, nil, empty); strings.TrimSpace(got) != "" {
			t.Errorf("empty list %q rendered %q", empty, got)
		}
	}
	if strings.Contains(out, "@") {
		t.Error("address in output")
	}
}

func TestLatestLimit(t *testing.T) {
	for in, want := range map[any]int{nil: 6, 3: 3, 4.0: 4, "5": 5, " 7 ": 7, "x": 6, true: 6} {
		if got := latestLimit(in); got != want {
			t.Errorf("latestLimit(%v) = %d, want %d", in, got, want)
		}
	}
}

func TestFillReviewsLeavesUnavailableBlocksAlone(t *testing.T) {
	blocks := []sdk.Block{
		{Type: reviewsSectionType, Content: map[string]any{"entry": "bad id!"}},
		{Type: reviewsSectionType, Hidden: true, Content: map[string]any{"entry": "e1"}},
		{Type: "other"},
	}
	fillReviews(blocks, loadSettings())
	for i, b := range blocks {
		if _, has := b.Content["lst"]; has {
			t.Errorf("block %d got a view model", i)
		}
	}
}

func renderReviewsClaimed(t *testing.T, content map[string]any, claimed bool) string {
	t.Helper()
	m := reviewsDoc(reviewsDocJSON).(map[string]any)
	m["id"] = content["entry"]
	if claimed {
		m["claimed"] = true
	}
	if truthyProp(content["claim"]) {
		m["claim"] = true
	}
	c := map[string]any{"lst": m}
	for k, v := range content {
		c[k] = v
	}
	return renderSection(t, "listing_reviews", c)
}

func TestReviewBlockClaimLink(t *testing.T) {
	out := renderReviewsClaimed(t, map[string]any{"entry": "e1", "claim": true}, false)
	if !strings.Contains(out, `<a class="lst-claim-link" href="/claim?t=e1">Is this yours? Claim it</a>`) || strings.Contains(out, "Claimed") {
		t.Errorf("out = %s", out)
	}
}

func TestReviewBlockClaimed(t *testing.T) {
	out := renderReviewsClaimed(t, map[string]any{"entry": "e1", "claim": true}, true)
	if !strings.Contains(out, "✓ Claimed") || strings.Contains(out, "lst-claim-link") {
		t.Errorf("out = %s", out)
	}
}

func TestReviewBlockNoClaimWithoutProp(t *testing.T) {
	out := renderReviewsClaimed(t, map[string]any{"entry": "e1"}, true)
	if strings.Contains(out, "lst-claim") {
		t.Errorf("claim markup without the prop: %s", out)
	}
}
