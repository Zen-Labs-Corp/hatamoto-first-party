package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderHead, noindexPrivatePages) }

// noindexPrivatePages keeps the thank-you and manage pages out of search
// results: the first is reached by a link that holds the Stripe session id, the
// second shows a donor's gifts. It never fails a render.
func noindexPrivatePages(c sdk.HeadContext) (sdk.HeadContext, error) {
	if c.Path == pathThanks || c.Path == pathManage {
		c.Tags = append(c.Tags, sdk.HeadTag{Kind: "meta", Attrs: map[string]string{"name": "robots", "content": "noindex, nofollow"}})
	}
	return c, nil
}
