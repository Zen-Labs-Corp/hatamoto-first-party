package main

import "hatamoto.dev/sdk"

// pageRates is the rate and extras step of one room; the next todo fills it in.
func pageRates(p sdk.PageContext, s flowSettings, st stepState) sdk.PageContext {
	return notice(p, s, "error")
}
