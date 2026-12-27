package main

import (
	"errors"
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

type feedHead struct {
	ETag  string `json:"etag"`
	Parts int    `json:"parts"`
}

var errFeedMoved = errors.New("feed generation replaced while reading")

// etagMatch reports whether an If-None-Match header lists etag (weak
// comparison, as for GET) or is "*".
func etagMatch(header, etag string) bool {
	for _, t := range strings.Split(header, ",") {
		t = strings.TrimPrefix(strings.TrimSpace(t), "W/")
		if t == "*" || (t != "" && t == etag) {
			return true
		}
	}
	return false
}

// servePodcastFeed answers GET /podcast.xml from the stored generation: it
// first brings the items up to date with the newest entries (at most once per
// 10 s window, never changing the answer on error), then 304 when the
// reader's ETag is current, else the parts joined. The query string is never
// read and no cookie is set.
func servePodcastFeed(r sdk.HTTPRequest) sdk.HTTPResponse {
	podcastHeadSync(podcastHeadSpan)
	if _, ok := feedOrigin(); !ok {
		return unavailable() // never a feed with relative links
	}
	for range 2 { // once more when a rebuild replaced the generation mid-read
		head, err := currentFeedHead()
		if err != nil {
			logWarn("podcast: feed " + hostCode(err))
			return unavailable()
		}
		if head == nil {
			if err := rebuildFeed(); err != nil {
				logWarn("podcast: build " + hostCode(err))
				return unavailable()
			}
			if head, err = currentFeedHead(); err != nil || head == nil {
				return unavailable()
			}
		}
		headers := map[string]string{"ETag": head.ETag, "Cache-Control": "public, max-age=300"}
		if etagMatch(r.Headers["if-none-match"], head.ETag) {
			return sdk.HTTPResponse{Status: http.StatusNotModified, Headers: headers}
		}
		body := publicBody.body
		if publicBody.etag != head.ETag {
			var err error
			body, err = readFeedParts(*head)
			if errors.Is(err, errFeedMoved) {
				continue
			}
			if err != nil {
				logWarn("podcast: feed " + hostCode(err))
				return unavailable()
			}
			publicBody.etag, publicBody.body = head.ETag, body
		}
		headers["Content-Type"] = "application/rss+xml; charset=utf-8"
		return sdk.HTTPResponse{Status: http.StatusOK, Headers: headers, Body: body}
	}
	return unavailable()
}

// currentFeedHead is the ETag and part count of the current generation, nil
// when none is built yet.
func currentFeedHead() (*feedHead, error) {
	var heads []feedHead
	if err := dbJSON(sqlPodcastFeedHead, &heads); err != nil {
		return nil, err
	}
	if len(heads) != 1 || heads[0].Parts < 1 {
		return nil, nil
	}
	return &heads[0], nil
}

// readFeedParts reads the parts one per query. A part that is missing or
// carries another ETag means a rebuild flipped the generation: errFeedMoved.
func readFeedParts(h feedHead) (string, error) {
	var b strings.Builder
	b.Grow((h.Parts - 1) * feedPartMax)
	for i := range h.Parts {
		var part []struct {
			Body string `json:"body"`
			ETag string `json:"etag"`
		}
		if err := dbJSON(sqlPodcastFeedPart, &part, i); err != nil {
			return "", err
		}
		if len(part) != 1 || part[0].ETag != h.ETag {
			return "", errFeedMoved
		}
		b.WriteString(part[0].Body)
	}
	return b.String(), nil
}
