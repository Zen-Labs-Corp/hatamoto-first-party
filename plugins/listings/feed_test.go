package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// feedHost answers the feed statement with n rows and entities.get with url.
func feedHost(t *testing.T, n int, url string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		var rows []string
		for i := 1; i <= n; i++ {
			rows = append(rows, fmt.Sprintf(`{"name":"Role %d & <b>co</b>","path":"/jobs/r%d","listed_at":"2026-12-%02dT10:00:00+00:00","address":"1 High St","town":"Leeds","precision":"exact"}`, i, i, 1+i%28))
		}
		return `{"rows":[` + strings.Join(rows, ",") + `]}`, nil
	}
	h.entities = func(fn string, args map[string]any) (string, error) {
		if fn == sdk.FnEntitiesGet && args["path"] == "/jobs" {
			return `{"url":"` + url + `"}`, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "x"}
	}
	return h
}

func feedToken(t *testing.T, mutate func(*alertFilters)) string {
	t.Helper()
	s := defaultSettings()
	spec := parseSpec(map[string]any{"filters": []any{
		map[string]any{"key": "f1", "attr": "workplace", "options": []any{"remote", "hybrid"}},
	}}, s)
	q := readQuery(map[string]string{"f1": "remote"}, spec, nil)
	snap := snapshot("/jobs", spec, q, nil, s)
	snap.IAT = 0
	if mutate != nil {
		mutate(&snap)
	}
	raw, _ := json.Marshal(snap)
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	return signFeed(key, raw)
}

func feedGet(token string) sdk.HTTPResponse {
	q := map[string][]string{}
	if token != "" {
		q["s"] = []string{token}
	}
	res, _ := serve(sdk.HTTPRequest{Method: http.MethodGet, Pattern: routeFeed, Query: q})
	return res
}

func TestFeedAnswersValidRSS(t *testing.T) {
	h := feedHost(t, 3, "https://example.org/jobs")
	res := feedGet(feedToken(t, nil))
	if res.Status != 200 {
		t.Fatalf("status %d: %s", res.Status, res.Body)
	}
	if res.Headers["Content-Type"] != "application/rss+xml; charset=utf-8" || res.Headers["Cache-Control"] != "public, max-age=300" {
		t.Errorf("headers = %v", res.Headers)
	}
	var doc struct {
		Version string `xml:"version,attr"`
		Channel struct {
			Title string    `xml:"title"`
			Link  string    `xml:"link"`
			Items []rssItem `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal([]byte(res.Body), &doc); err != nil {
		t.Fatalf("not XML: %v\n%s", err, res.Body)
	}
	ch := doc.Channel
	if doc.Version != "2.0" || ch.Title != "Remote" || len(ch.Items) != 3 {
		t.Errorf("channel = %+v", ch)
	}
	for _, want := range []string{"<link>https://example.org/jobs</link>", `<atom:link href="https://example.org/p/listings/feed?s=`, `rel="self"`} {
		if !strings.Contains(res.Body, want) {
			t.Errorf("body lacks %q", want)
		}
	}
	it := ch.Items[0]
	if it.Title != "Role 1 & <b>co</b>" || it.Link != "https://example.org/jobs/r1" || it.GUID.PermaLink != "true" || it.GUID.Value != it.Link {
		t.Errorf("item = %+v", it)
	}
	if it.PubDate != "Wed, 02 Dec 2026 10:00:00 +0000" || it.Description != "1 High St, Leeds" {
		t.Errorf("item = %+v", it)
	}
	if strings.Contains(res.Body, "<b>co</b>") {
		t.Error("a name was not escaped")
	}
	// the search runs bound, newest first, capped at 50
	c := h.calls[0]
	if !strings.Contains(c.sql, "ORDER BY listed_at DESC, entity_id LIMIT $") || !containsArg(c.args, 50) || !containsArg(c.args, "remote") && !strings.Contains(fmt.Sprint(c.args), "remote") {
		t.Errorf("sql = %s args = %v", c.sql, c.args)
	}
	assertGuardWords(t, c.sql)
}

func containsArg(args []any, v any) bool {
	for _, a := range args {
		if a == v {
			return true
		}
	}
	return false
}

func TestFeedRefusesBadTokens(t *testing.T) {
	feedHost(t, 1, "https://example.org/jobs")
	good := feedToken(t, nil)
	key, _ := hmacSecret()
	alert := signFilters(key, []byte(`{"v":1,"path":"/jobs"}`))
	wrongV := feedToken(t, func(a *alertFilters) { a.V = 2 })
	noPath := feedToken(t, func(a *alertFilters) { a.Path = "" })
	for name, tok := range map[string]string{
		"missing":   "",
		"garbage":   "nope",
		"tampered":  good[:len(good)-2] + "00",
		"alert":     alert,
		"wrong v":   wrongV,
		"no path":   noPath,
		"oversized": signFeed(key, []byte(strings.Repeat("a", maxFilterBytes+1))),
	} {
		if res := feedGet(tok); res.Status != http.StatusNotFound {
			t.Errorf("%s: status %d", name, res.Status)
		}
	}
}

func TestFeedUnavailableWithoutOrigin(t *testing.T) {
	feedHost(t, 1, "ftp://nowhere")
	if res := feedGet(feedToken(t, nil)); res.Status != http.StatusServiceUnavailable {
		t.Errorf("bad origin: status %d", res.Status)
	}
	h := feedHost(t, 1, "https://example.org/other") // entities.get answers only /jobs
	h.entities = nil
	if res := feedGet(feedToken(t, nil)); res.Status != http.StatusServiceUnavailable {
		t.Errorf("host down: status %d", res.Status)
	}
}

func TestFeedIsPublicAndGetOnly(t *testing.T) {
	feedHost(t, 1, "https://example.org/jobs")
	res, _ := serve(sdk.HTTPRequest{Method: http.MethodPost, Pattern: routeFeed, User: &sdk.HTTPUser{Role: "owner"}})
	if res.Headers["Content-Type"] == "application/rss+xml; charset=utf-8" {
		t.Error("POST reached the feed")
	}
}

func TestFeedGonePageAnswers404(t *testing.T) {
	feedHost(t, 1, "https://example.org/jobs")
	tok := feedToken(t, func(a *alertFilters) { a.Path = "/gone" })
	if res := feedGet(tok); res.Status != http.StatusNotFound {
		t.Errorf("gone page: status %d", res.Status)
	}
}

func TestFeedSettingsFailureAnswers503(t *testing.T) {
	h := feedHost(t, 1, "https://example.org/jobs")
	h.settingsErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "x"}
	tok := feedToken(t, nil)
	if res := feedGet(tok); res.Status != http.StatusServiceUnavailable {
		t.Errorf("settings down: status %d", res.Status)
	}
}
