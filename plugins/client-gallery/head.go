package main

import (
	"strings"

	"hatamoto.dev/sdk"
)

// robotsHead adds a noindex robots meta on the find page and every gallery
// path. It makes no host call and never fails the render.
func robotsHead(h sdk.HeadContext) (sdk.HeadContext, error) {
	if h.Path == "/galleries" || strings.HasPrefix(h.Path, "/g/") {
		h.Tags = append(h.Tags, sdk.HeadTag{Kind: "meta", Attrs: map[string]string{"name": "robots", "content": "noindex, nofollow"}})
	}
	return h, nil
}
