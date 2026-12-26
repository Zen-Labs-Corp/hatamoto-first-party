package main

import "hatamoto.dev/sdk"

// servePodcastFeed answers GET /podcast.xml. The feed itself lands with the
// store; until then the route reports the feed as unavailable.
func servePodcastFeed(sdk.HTTPRequest) sdk.HTTPResponse { return unavailable() }
