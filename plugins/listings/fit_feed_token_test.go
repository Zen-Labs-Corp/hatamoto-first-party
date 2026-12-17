package main

import (
	"encoding/json"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func feedOf(t *testing.T, out sdk.PageContext) map[string]any {
	t.Helper()
	lst, _ := out.Blocks[0].Content["lst"].(map[string]any)
	if lst == nil {
		t.Fatal("block not filled")
	}
	f, _ := lst["feed"].(map[string]any)
	return f
}

func TestFitFeedTokenDomains(t *testing.T) {
	key := []byte("k")
	raw := []byte(`{"v":1}`)
	feed, alert := signFeed(key, raw), signFilters(key, raw)
	if feed == alert {
		t.Fatal("the two domains sign alike")
	}
	if got, ok := verifyFeed(key, feed); !ok || string(got) != string(raw) {
		t.Errorf("feed token: %q %v", got, ok)
	}
	if _, ok := verifyFilters(key, feed); ok {
		t.Error("a feed token passed as an alert field")
	}
	if _, ok := verifyFeed(key, alert); ok {
		t.Error("an alert token passed as a feed token")
	}
	if _, ok := verifyFeed([]byte("other"), feed); ok {
		t.Error("another key verified")
	}
	if _, ok := verifyFeed(key, strings.Repeat("a", 20000)+".x"); ok {
		t.Error("oversized payload verified")
	}
	if _, ok := verifyFeed(key, "nodot"); ok {
		t.Error("shapeless token verified")
	}
}

func TestFitSearchPageHasSignedFeedLink(t *testing.T) {
	searchHost(t, 30)
	p := searchPageCtx(t, map[string]string{"min": "200000", "q": "orchard"}, sdk.Block{ID: "s1", Type: sectionType, Content: searchFixtureProps(t)})
	out, _ := searchPage(p)
	f := feedOf(t, out)
	href, _ := f["href"].(string)
	if !strings.HasPrefix(href, "/p/listings/feed?s=") || f["label"] != "RSS feed of this search" {
		t.Fatalf("feed = %v", f)
	}
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	raw, ok := verifyFeed(key, strings.TrimPrefix(href, "/p/listings/feed?s="))
	if !ok {
		t.Fatal("token does not verify")
	}
	var snap alertFilters
	if err := json.Unmarshal(raw, &snap); err != nil || snap.Q["q"] != "orchard" || snap.Q["min"] != "200000" || snap.IAT != 0 {
		t.Errorf("snapshot = %+v (%v)", snap, err)
	}
	// the same search gives the same link
	again := feedOf(t, func() sdk.PageContext { o, _ := searchPage(p); return o }())
	if again["href"] != href {
		t.Error("the link changes between renders")
	}
}

func TestFitSearchPageNoFeedOnArchiveOrWithoutKey(t *testing.T) {
	searchHost(t, 3)
	props := searchFixtureProps(t)
	props["fixed"] = map[string]any{"status": "sold"}
	out, _ := searchPage(searchPageCtx(t, nil, sdk.Block{ID: "s1", Type: sectionType, Content: props}))
	if f := feedOf(t, out); f != nil {
		t.Errorf("archive feed = %v", f)
	}
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnKVGet || fn == sdk.FnKVSet {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "down"}
		}
		return orig(fn, args, out)
	}
	out, _ = searchPage(searchPageCtx(t, nil, sdk.Block{ID: "s1", Type: sectionType, Content: searchFixtureProps(t)}))
	if f := feedOf(t, out); f != nil {
		t.Errorf("feed without key = %v", f)
	}
}

func TestFitSectionRendersFeedLink(t *testing.T) {
	l := sampleLst()
	l["feed"] = map[string]any{"href": "/p/listings/feed?s=a.b", "label": "RSS <feed>"}
	out := renderSection(t, "listing_search", map[string]any{"lst": l})
	for _, want := range []string{`<a href="/p/listings/feed?s=a.b" rel="alternate" type="application/rss+xml">RSS &lt;feed&gt;</a>`} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q in %s", want, out)
		}
	}
	if strings.Contains(out, "<script") {
		t.Error("the link needs no script")
	}
	if out := renderSection(t, "listing_search", map[string]any{"lst": sampleLst()}); strings.Contains(out, "lst-feed") {
		t.Error("a link without feed content")
	}
}
