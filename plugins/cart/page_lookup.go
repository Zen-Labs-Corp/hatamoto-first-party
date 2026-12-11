package main

import "hatamoto.dev/sdk"

// lookupPage is the order lookup form (CONTRACT.md § 26). It makes no host
// call, so the page says nothing about which addresses have orders.
func lookupPage(p sdk.PageContext) sdk.PageContext {
	c := map[string]any{"heading": "Find your orders"}
	if p.Query[qSent] == "1" {
		c["sent"] = true
		c["sent_text"] = "If we have orders for that address, we have sent links to them."
	}
	return placeBlock(p, secLookup, c)
}
