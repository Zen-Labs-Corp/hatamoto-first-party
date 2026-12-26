package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
)

// privateLevels are the levels a paid or complimentary plan always reads.
var privateLevels = []string{podcastPublic, "members", "paid"}

// privateHead writes the channel of a private feed: the show's, not listed by
// directories, at the member's own address, never redirecting an app away.
func privateHead(b *strings.Builder, show podcastShow, origin, feedURL string) {
	c := channelOf(show, origin)
	c.Block = true
	c.FeedURL = feedURL
	c.NewFeedURL = ""
	writeHead(b, c)
}

// privateETag is the quoted validator of a private document.
func privateETag(body string) string {
	sum := sha256.Sum256([]byte(body))
	return `"` + hex.EncodeToString(sum[:])[:16] + `"`
}

// assemblePrivate builds the private feed of a paid or complimentary member:
// every public, members and paid episode plus those of their tiers, under the
// same size cap as the public feed. Course enrolments never add to tiers.
func assemblePrivate(show podcastShow, origin, feedURL string, tiers []string) (body, etag string, err error) {
	var b strings.Builder
	privateHead(&b, show, origin, feedURL)
	if tiers == nil {
		tiers = []string{}
	}
	levelsJSON, _ := json.Marshal(privateLevels)
	tiersJSON, _ := json.Marshal(tiers)
	kept, _, err := fitItems(escLen(b.String()+feedTail)-2, sqlPodcastPrivateSizes, sqlPodcastPrivatePage, string(levelsJSON), string(tiersJSON))
	if err != nil {
		return "", "", err
	}
	if show.ShowType == "serial" {
		slices.Reverse(kept)
	}
	for _, x := range kept {
		b.WriteString(x)
	}
	b.WriteString(feedTail)
	body = b.String()
	return body, privateETag(body), nil
}

// lapsedFeed is what a link answers once the support behind it has ended: the
// head and one item pointing at the subscribe page, no enclosure.
func lapsedFeed(show podcastShow, origin, feedURL string) (body, etag string) {
	var b strings.Builder
	privateHead(&b, show, origin, feedURL)
	writeItem(&b, feedItem{
		GUID:  origin + pathSubscribe + "#support-ended",
		Title: "Your support has ended",
		Link:  siteURL(origin, pathSubscribe),
	})
	b.WriteString(feedTail)
	body = b.String()
	return body, privateETag(body)
}
