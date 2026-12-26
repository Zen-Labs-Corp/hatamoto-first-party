// Command fixtures is a Hatamoto plugin: seasons, competitions, divisions,
// sides and fixtures; each fixture is a published `match` entry the plugin
// writes in rate-limited batches. Logic is plain Go; the //go:wasmexport lines
// live in exports_wasip1.go.
package main

import "hatamoto.dev/sdk/guest"

func init() {
	guest.OnHTTP(serve)
}
