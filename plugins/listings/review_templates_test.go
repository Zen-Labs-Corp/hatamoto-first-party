package main

import (
	"fmt"
	"html/template"
	"regexp"
	"strings"
	"testing"
)

const reviewsDocJSON = `{"entry":{"name":"Cedar Hall"},"rating":{"avg":"4.3","count":2,"stars":"★★★★☆"},
"items":[{"id":7,"stars":5,"stars_text":"5 out of 5","name":"Sam <b>","visited":"Oct 2026","date":"2026-10-12","body":"Lovely <i>place</i>.","reply":{"body":"Thank you."}},
{"id":6,"stars":4,"stars_text":"4 out of 5","name":"Lee","visited":"Sep 2026","date":"2026-10-01","body":"Fine.","reply":null}],
"more":3,"form":{"min":50,"max":2000,"months":[{"v":"2026-12","l":"Dec 2026"},{"v":"2026-11","l":"Nov 2026"}]}}`

const reviewsEmptyDocJSON = `{"entry":{"name":"Cedar Hall"},"rating":{"avg":"","count":0,"stars":""},"items":[],"more":0,"form":{"min":50,"max":2000,"months":[{"v":"2026-12","l":"Dec 2026"}]}}`

// renderReviews renders the named template of the review files with the
// reviews func answering doc for an entry.
func renderReviews(t *testing.T, name string, dot any, doc string) string {
	t.Helper()
	reviewsStub = func(kind string, arg any) string {
		if kind == "entry" {
			return doc
		}
		return ""
	}
	t.Cleanup(func() { reviewsStub = func(string, any) string { return "" } })
	tpl, err := template.New("r").Funcs(template.FuncMap{
		"plugin_listings_reviews": func(kind string, arg any) string { return reviewsStub(kind, arg) },
		"fromJSON":                fromJSONStub,
	}).ParseFiles("partials/listing_reviews.html", "sections/listing_reviews.html", "sections/latest_reviews.html")
	if err != nil {
		t.Fatal(err)
	}
	var sb strings.Builder
	if err := tpl.ExecuteTemplate(&sb, name, dot); err != nil {
		t.Fatal(err)
	}
	return sb.String()
}

func TestReviewBlockForm(t *testing.T) {
	out := renderReviews(t, "section-listing_reviews", map[string]any{"Content": map[string]any{"entry": "e1"}}, reviewsDocJSON)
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
	out := renderReviews(t, "section-listing_reviews", map[string]any{"Content": map[string]any{"entry": "e1"}}, reviewsDocJSON)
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
	out := renderReviews(t, "section-listing_reviews", map[string]any{"Content": map[string]any{"entry": "e1"}}, reviewsEmptyDocJSON)
	if strings.Contains(out, `<ul class="lst-reviews">`) || strings.Contains(out, "lst-report") || !strings.Contains(out, "No reviews yet.") {
		t.Errorf("empty block: %s", out)
	}
	if !strings.Contains(out, `action="/p/listings/r/new"`) {
		t.Error("no review form")
	}
	// No answer from the func (unknown entry, host error): nothing at all.
	if got := strings.TrimSpace(renderReviews(t, "section-listing_reviews", map[string]any{"Content": map[string]any{"entry": "e1"}}, "")); got != "" {
		t.Errorf("no doc rendered %q", got)
	}
}

func TestReviewSectionPolicyLinks(t *testing.T) {
	content := map[string]any{"entry": "e1", "text": map[string]any{"review_policy_path": "/review-policy", "content_rules_path": "/content-rules"}}
	out := renderReviews(t, "section-listing_reviews", map[string]any{"Content": content}, reviewsDocJSON)
	if !strings.Contains(out, `<p class="lst-review-links"><a href="/review-policy">How we check reviews</a> · <a href="/content-rules">Content rules</a></p>`) {
		t.Errorf("links: %s", out)
	}
	content["text"] = map[string]any{"review_policy_path": "/review-policy"}
	out = renderReviews(t, "section-listing_reviews", map[string]any{"Content": content}, reviewsDocJSON)
	if !strings.Contains(out, `<a href="/review-policy">How we check reviews</a></p>`) || strings.Contains(out, "Content rules") {
		t.Errorf("one link: %s", out)
	}
	if got := renderReviews(t, "section-listing_reviews", map[string]any{"Content": map[string]any{"text": map[string]any{}}}, reviewsDocJSON); strings.TrimSpace(got) != "" {
		t.Errorf("no entry rendered %q", got)
	}
}

func TestReviewPartialDot(t *testing.T) {
	for name, dot := range map[string]any{
		"id string": "e1",
		"id map":    map[string]any{"id": "e1"},
		"map text":  map[string]any{"id": "e1", "text": map[string]any{"review_policy_path": "/p"}},
	} {
		out := renderReviews(t, "plugin/listings/listing_reviews", dot, reviewsDocJSON)
		if !strings.Contains(out, `<input type="hidden" name="e" value="e1">`) {
			t.Errorf("%s: no entry id in the form", name)
		}
		if links := strings.Contains(out, "How we check reviews"); links != (name == "map text") {
			t.Errorf("%s: policy link = %v", name, links)
		}
	}
}

func renderLatest(t *testing.T, content map[string]any, doc string) (out string, limit any) {
	t.Helper()
	reviewsStub = func(kind string, arg any) string {
		if kind == "latest" {
			limit = arg
			return doc
		}
		return ""
	}
	t.Cleanup(func() { reviewsStub = func(string, any) string { return "" } })
	tpl := parseSection(t, "sections/latest_reviews.html")
	var sb strings.Builder
	if err := tpl.ExecuteTemplate(&sb, "section-latest_reviews", map[string]any{"Content": content}); err != nil {
		t.Fatal(err)
	}
	return sb.String(), limit
}

func TestLatestReviewsSection(t *testing.T) {
	doc := `[{"stars":5,"stars_text":"5 out of 5","name":"Sam","entry":"Cedar <Hall>","href":"/places/cedar-hall","body":"Lovely."},
{"stars":3,"stars_text":"3 out of 5","name":"Lee","entry":"Birch House","href":"/places/birch-house","body":"Fine."}]`
	out, limit := renderLatest(t, nil, doc)
	if fmt.Sprint(limit) != "6" {
		t.Errorf("default limit %v", limit)
	}
	for _, want := range []string{`<section class="lst lst-latest">`, `<h2>Latest reviews</h2>`, `<ul class="lst-reviews">`,
		`<li><p class="lst-stars" aria-label="5 out of 5">5 out of 5</p><a href="/places/cedar-hall">Cedar &lt;Hall&gt;</a><p>Lovely.</p></li>`,
		`<a href="/places/birch-house">Birch House</a>`} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if _, limit := renderLatest(t, map[string]any{"limit": 3}, doc); fmt.Sprint(limit) != "3" {
		t.Errorf("limit from content = %v", limit)
	}
	for _, empty := range []string{"[]", ""} {
		if got, _ := renderLatest(t, nil, empty); strings.TrimSpace(got) != "" {
			t.Errorf("empty list %q rendered %q", empty, got)
		}
	}
	if strings.Contains(out, "@") {
		t.Error("address in output")
	}
}
