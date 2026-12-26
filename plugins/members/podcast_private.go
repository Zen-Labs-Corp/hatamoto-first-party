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

// bodyETag is the quoted validator of a document, from its bytes.
func bodyETag(body string) string {
	return hashETag([]byte(body))
}

func hashETag(b []byte) string {
	sum := sha256.Sum256(b)
	return `"` + hex.EncodeToString(sum[:])[:16] + `"`
}

// privateFmt changes whenever the private document's layout does, so no app
// keeps an old validator across the change.
const privateFmt = 1

// privateETag is the validator of a paid member's private feed, worked out
// from what the document rests on (the show's channel fields, the address, the
// episodes the levels and tiers reach: count, newest build, size) without
// reading any episode XML. It lets an If-None-Match that still matches be
// answered before the feed is assembled.
func privateETag(show podcastShow, origin, feedURL string, tiers []string) (string, error) {
	if tiers == nil {
		tiers = []string{}
	}
	levelsJSON, _ := json.Marshal(privateLevels)
	tiersJSON, _ := json.Marshal(tiers)
	var stamp json.RawMessage
	if err := dbJSON(sqlPodcastPrivateStamp, &stamp, string(levelsJSON), string(tiersJSON)); err != nil {
		return "", err
	}
	// The walk's bookkeeping does not change the document.
	show.FeedGen, show.BuildSeq, show.ReconcileCursor, show.ReconcileStartedAt = 0, 0, "", nil
	showJSON, _ := json.Marshal(show)
	in, _ := json.Marshal([]any{privateFmt, podcastFmt, origin, feedURL, json.RawMessage(showJSON), tiers, stamp})
	return hashETag(in), nil
}

// assemblePrivate builds the private feed of a paid or complimentary member:
// every public, members and paid episode plus those of their tiers, under the
// same size cap as the public feed. Course enrolments never add to tiers.
func assemblePrivate(show podcastShow, origin, feedURL string, tiers []string) (string, error) {
	var b strings.Builder
	privateHead(&b, show, origin, feedURL)
	if tiers == nil {
		tiers = []string{}
	}
	levelsJSON, _ := json.Marshal(privateLevels)
	tiersJSON, _ := json.Marshal(tiers)
	kept, _, err := fitItems(escLen(b.String()+feedTail)-2, sqlPodcastPrivateSizes, sqlPodcastPrivatePage, string(levelsJSON), string(tiersJSON))
	if err != nil {
		return "", err
	}
	if show.ShowType == "serial" {
		slices.Reverse(kept)
	}
	for _, x := range kept {
		b.WriteString(x)
	}
	b.WriteString(feedTail)
	return b.String(), nil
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
	return body, bodyETag(body)
}
