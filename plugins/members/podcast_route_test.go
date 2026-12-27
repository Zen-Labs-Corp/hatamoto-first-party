package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func feedRequest(headers map[string]string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "GET", Pattern: "/podcast.xml", Path: "/p/members/podcast.xml", Headers: headers}
}

func builtFeed(t *testing.T) (*fakeHost, *podcastModel) {
	t.Helper()
	h := podcastFixture(t)
	m := fakePodcastDB(h)
	storeFixtureItems(t, h)
	if err := rebuildFeed(); err != nil {
		t.Fatal(err)
	}
	return h, m
}

func TestPodcastRouteServesFeedThenNotModified(t *testing.T) {
	h, m := builtFeed(t)
	res, err := serve(feedRequest(nil))
	if err != nil {
		t.Fatal(err)
	}
	etag := res.Headers["ETag"]
	if res.Status != http.StatusOK || res.Body != m.body() || etag == "" || len(res.SetCookies) != 0 {
		t.Fatalf("status %d etag %q body %d bytes", res.Status, etag, len(res.Body))
	}
	if res.Headers["Content-Type"] != "application/rss+xml; charset=utf-8" || res.Headers["Cache-Control"] != "public, max-age=300" {
		t.Fatalf("headers %v", res.Headers)
	}
	for _, gated := range []string{"Gated Paid Ep", "Gated Members Ep"} {
		if strings.Contains(res.Body, gated) {
			t.Fatalf("%q in the public feed", gated)
		}
	}
	h.calls = nil
	res = servePodcastFeed(feedRequest(map[string]string{"if-none-match": etag}))
	if res.Status != http.StatusNotModified || res.Body != "" || res.Headers["ETag"] != etag {
		t.Fatalf("status %d body %d bytes headers %v", res.Status, len(res.Body), res.Headers)
	}
	for _, c := range h.dbCalls() {
		if c.sql == sqlPodcastFeedPart {
			t.Fatal("a 304 read the body")
		}
	}
}

func TestPodcastRouteConditionalForms(t *testing.T) {
	_, m := builtFeed(t)
	etag := m.feed[[2]int64{m.show.FeedGen, 0}].ETag
	for _, h := range []string{"W/" + etag, `"nope", ` + etag, "*", ` ` + etag + ` `} {
		if got := servePodcastFeed(feedRequest(map[string]string{"if-none-match": h})).Status; got != http.StatusNotModified {
			t.Errorf("If-None-Match %q: status %d", h, got)
		}
	}
	for _, h := range []string{`"other"`, "", "W/"} {
		if got := servePodcastFeed(feedRequest(map[string]string{"if-none-match": h})).Status; got != http.StatusOK {
			t.Errorf("If-None-Match %q: status %d", h, got)
		}
	}
}

func TestPodcastRouteBuildsWhenNoGeneration(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastDB(h)
	storeFixtureItems(t, h)
	res := servePodcastFeed(feedRequest(nil))
	if res.Status != http.StatusOK || !strings.Contains(res.Body, "Plain Ep") || m.show.FeedGen != 1 {
		t.Fatalf("status %d gen %d", res.Status, m.show.FeedGen)
	}
}

func TestPodcastRouteRetriesWhenGenerationMoves(t *testing.T) {
	h, m := builtFeed(t)
	moves := 0
	inner := h.db[sqlPodcastFeedPart]
	h.db[sqlPodcastFeedPart] = func(a []any) (string, int64, error) {
		if moves == 0 { // a rebuild replaces the part between head and read
			moves++
			return "[]", 0, nil
		}
		return inner(a)
	}
	res := servePodcastFeed(feedRequest(nil))
	if res.Status != http.StatusOK || res.Body != m.body() || moves != 1 {
		t.Fatalf("status %d, moves %d", res.Status, moves)
	}
	publicBody.etag = "" // the body is in memory now; force a read
	h.db[sqlPodcastFeedPart] = func([]any) (string, int64, error) { return "[]", 0, nil }
	if got := servePodcastFeed(feedRequest(nil)).Status; got != http.StatusServiceUnavailable {
		t.Fatalf("status %d when the generation never settles", got)
	}
}

func TestPodcastRouteHostErrorIs503WithoutText(t *testing.T) {
	h, _ := builtFeed(t)
	h.db[sqlPodcastFeedHead] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret db text user@example.org"}
	}
	res := servePodcastFeed(feedRequest(nil))
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "secret") {
		t.Fatalf("status %d body %q", res.Status, res.Body)
	}
	assertNoSecrets(t, h.logs, "secret")
}

func TestEtagMatch(t *testing.T) {
	cases := []struct {
		header string
		want   bool
	}{
		{`"a"`, true}, {`W/"a"`, true}, {`"b", "a"`, true}, {`*`, true},
		{`"b"`, false}, {``, false}, {`,`, false}, {`a`, false},
	}
	for _, c := range cases {
		if got := etagMatch(c.header, `"a"`); got != c.want {
			t.Errorf("etagMatch(%q) = %v", c.header, got)
		}
	}
}

func TestPodcastRouteListsEntryWithoutEvent(t *testing.T) {
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	useClock(t, syncStart)
	res := servePodcastFeed(feedRequest(nil))
	if res.Status != http.StatusOK || !strings.Contains(res.Body, "Plain Ep") || strings.Contains(res.Body, "Gated Paid Ep") {
		t.Fatalf("status %d, body %d bytes", res.Status, len(res.Body))
	}
	if m.items["e4"] == nil {
		t.Fatal("the gated entry was not stored for the private feeds")
	}
	h.calls = nil
	res = servePodcastFeed(feedRequest(map[string]string{"if-none-match": res.Headers["ETag"]}))
	if res.Status != http.StatusNotModified {
		t.Fatalf("status %d", res.Status)
	}
	for _, c := range h.callsOf(sdk.FnDBExec) {
		if c.sql == sqlPodcastItemUpsert {
			t.Fatal("a 304 wrote an item")
		}
	}
}

func TestPodcastRouteNoAddressIs503(t *testing.T) {
	h, _ := builtFeed(t)
	withoutAddress(h)
	res := servePodcastFeed(feedRequest(nil))
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "<rss") {
		t.Fatalf("status %d body %q", res.Status, res.Body)
	}
}

func TestPodcastRouteMemoisesTheAddress(t *testing.T) {
	h, _ := builtFeed(t)
	servePodcastFeed(feedRequest(nil))
	h.calls = nil
	servePodcastFeed(feedRequest(nil))
	for _, c := range h.callsOf(sdk.FnEntitiesGet) {
		if c.raw["path"] == "/signin" {
			t.Fatal("the second request asked for the site address again")
		}
	}
}

func TestPodcastRouteCachesTheBodyPerETag(t *testing.T) {
	h, m := builtFeed(t)
	first := servePodcastFeed(feedRequest(nil))
	if first.Status != http.StatusOK {
		t.Fatalf("status %d", first.Status)
	}
	parts := func() int {
		n := 0
		for _, c := range h.dbCalls() {
			if c.sql == sqlPodcastFeedPart {
				n++
			}
		}
		return n
	}
	h.calls = nil
	second := servePodcastFeed(feedRequest(nil))
	if second.Status != http.StatusOK || second.Body != first.Body || parts() != 0 {
		t.Fatalf("status %d, %d part reads", second.Status, parts())
	}
	m.items["e3"].XML = "<item><title>Changed Ep</title></item>"
	if err := rebuildFeed(); err != nil {
		t.Fatal(err)
	}
	h.calls = nil
	third := servePodcastFeed(feedRequest(nil))
	if parts() == 0 || third.Headers["ETag"] == first.Headers["ETag"] || third.Body == first.Body {
		t.Fatalf("a changed feed was served from memory (%d part reads)", parts())
	}
}
