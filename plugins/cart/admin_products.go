package main

import "hatamoto.dev/sdk"

// The Products screen: options, the variant grid and the stock history.

func serveProducts(sdk.HTTPRequest) sdk.HTTPResponse     { return unavailable() }
func serveProduct(sdk.HTTPRequest) sdk.HTTPResponse      { return unavailable() }
func serveProductPost(sdk.HTTPRequest) sdk.HTTPResponse  { return unavailable() }
func serveVariantsPost(sdk.HTTPRequest) sdk.HTTPResponse { return unavailable() }
