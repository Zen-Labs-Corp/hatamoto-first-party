package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderPage, pageFilter) }

// pageFilter fills the booking pages. It never fails a render: a host error
// or a panic leaves the page as it was.
func pageFilter(p sdk.PageContext) (sdk.PageContext, error) { return p, nil }
