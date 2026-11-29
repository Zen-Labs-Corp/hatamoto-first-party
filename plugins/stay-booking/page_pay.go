package main

import "hatamoto.dev/sdk"

// pagePay is the details URL with step=pay; a later todo fills it in.
func pagePay(p sdk.PageContext, s flowSettings, st stepState, b *bookingView) sdk.PageContext {
	return notice(p, s, "error")
}
