// Command client-gallery is a Hatamoto plugin. Private galleries on your own domain: sets from private media folders, a door with password or email, picks with a limit, downloads and closing dates.
//
// This part holds the data (migrations/001_init.sql), the admin routes, the
// robots meta of render.head and the stubs the later parts fill: the
// render.page filter and the two cron jobs do nothing yet. Logic stays in plain Go in this package and
// the //go:wasmexport lines in exports_wasip1.go, so everything but the
// exports builds and tests on the host.
package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnFilter(sdk.RenderHead, robotsHead)
	guest.OnFilter(sdk.RenderPage, passPage) // stub: the view part fills it
	guest.OnCron("expiry", func(sdk.CronEvent) error { return nil })
	guest.OnCron("retention", func(sdk.CronEvent) error { return nil })
}

// passPage returns the page unchanged and makes no host call.
func passPage(c sdk.PageContext) (sdk.PageContext, error) { return c, nil }
