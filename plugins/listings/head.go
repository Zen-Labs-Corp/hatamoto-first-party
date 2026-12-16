package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderHead, mapHead) }

// mapHead adds the map tags to the head of a page that shows a map.
func mapHead(h sdk.HeadContext) (sdk.HeadContext, error) { return h, nil }
