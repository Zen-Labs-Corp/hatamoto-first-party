package main

import (
	"encoding/json"
	"net/url"
	"strconv"
)

const pmSearchURL = "https://api.postmarkapp.com/messages/outbound"

// lookupResult is what Postmark knows about one send code.
type lookupResult struct {
	Found     bool
	MessageID string
	// Err is "" when the answer was conclusive (found or missing), else a short
	// code: a host code, "http_<status>", "rate_limited", "unreadable",
	// "truncated" or "no_metadata".
	Err string
}

// looker is a provider that can tell whether it accepted a message.
type looker interface {
	lookup(code, email string, b *budget) lookupResult
}

// stream is the message stream the issue mail goes through.
func (p postmark) stream() string {
	if p.s.PostmarkStream == "" {
		return "broadcast"
	}
	return p.s.PostmarkStream
}

// lookup searches the outbound messages of the stream for the one that carries
// hm_send == code. The stream is always passed: the default stream would miss
// broadcast mail. A message counts only when its own Metadata says so, so a
// search that ignores the filter can never match another message.
func (p postmark) lookup(code, email string, b *budget) lookupResult {
	q := url.Values{
		"count": {"50"}, "offset": {"0"}, "recipient": {email},
		"messagestream": {p.stream()}, "metadata_hm_send": {code},
	}
	resp := fetchFn(fetchReq{
		Method: "GET", URL: pmSearchURL + "?" + q.Encode(),
		Headers: map[string]string{"Accept": "application/json", "X-Postmark-Server-Token": p.s.PostmarkToken},
	}, b)
	switch {
	case resp.Code != "":
		return lookupResult{Err: resp.Code}
	case resp.Status == 429:
		return lookupResult{Err: "rate_limited"}
	case resp.Status != 200:
		return lookupResult{Err: "http_" + strconv.Itoa(resp.Status)}
	}
	var out struct {
		TotalCount int
		Messages   []struct {
			MessageID string
			Metadata  map[string]string
		}
	}
	if json.Unmarshal([]byte(resp.Body), &out) != nil {
		return lookupResult{Err: "unreadable"}
	}
	withMeta := false
	for _, m := range out.Messages {
		if m.Metadata["hm_send"] == code {
			return lookupResult{Found: true, MessageID: m.MessageID}
		}
		withMeta = withMeta || len(m.Metadata) > 0
	}
	if out.TotalCount > len(out.Messages) {
		// More messages than this page holds: the one we want may be on another.
		return lookupResult{Err: "truncated"}
	}
	if len(out.Messages) > 0 && !withMeta {
		// The answer does not show metadata: it cannot prove the message missing.
		return lookupResult{Err: "no_metadata"}
	}
	return lookupResult{}
}
