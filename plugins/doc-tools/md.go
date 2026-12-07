package main

import (
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	mdTTL      = 86400
	mdMaxCache = 64 << 10
	// mdKeyPrefix carries the converter version: bump it when htmltext.go
	// output changes. One key per doc keeps the kv footprint bounded.
	mdKeyPrefix = "md1:"
)

func notFound() sdk.HTTPResponse {
	res := plain(http.StatusNotFound, "not found")
	res.Headers["Cache-Control"] = "no-store"
	return res
}

// handleMD answers the Markdown copy of one published doc. The converted text
// is cached in kv under the entity id with its update time, so an edit misses and overwrites.
func handleMD(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, ok := cleanPath(first(r.Query["path"]))
	if !ok || strings.ContainsAny(p, "?#") {
		return notFound()
	}
	e, found, err := getByPath(p)
	if err != nil {
		logf("warn", "markdown lookup failed: %v", err)
		return notFound()
	}
	if !found || !visible(e, loadConfig().slug) {
		return notFound()
	}
	key := mdKeyPrefix + e.ID
	var cached struct {
		U  string `json:"u"`
		MD string `json:"md"`
	}
	var md string
	if ok, err := kvGet(key, &cached); err == nil && ok && cached.U == e.UpdatedAt {
		md = cached.MD
	} else {
		md = toMarkdown(e.Name, e.attr("description"), e.attr("content"))
		if len(md) < mdMaxCache {
			cached.U, cached.MD = e.UpdatedAt, md
			if err := kvSetTTL(key, cached, mdTTL); err != nil {
				logf("warn", "markdown not cached: %v", err)
			}
		}
	}
	return sdk.HTTPResponse{
		Status: http.StatusOK,
		Headers: map[string]string{
			"Content-Type":  "text/markdown; charset=utf-8",
			"Cache-Control": "public, max-age=60",
		},
		Body: md,
	}
}
