// Command client-gallery is a Hatamoto plugin. Private galleries on your own domain: sets from private media folders, a door with password or email, picks with a limit, downloads and closing dates.
//
// It holds the data (migrations/001_init.sql), the admin routes, the public
// view (the door and find routes, the render.page filter for /g/<code> and
// /galleries, the robots meta of render.head) and the expiry cron job. Logic
// stays in plain Go in this package and the //go:wasmexport lines in
// exports_wasip1.go, so everything but the exports builds and tests on the
// host.
package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnFilter(sdk.RenderHead, robotsHead)
	guest.OnFilter(sdk.RenderPage, pageFilter)
	guest.OnCron("expiry", purgeExpired)
	guest.OnCron("retention", func(sdk.CronEvent) error { return nil })
}
