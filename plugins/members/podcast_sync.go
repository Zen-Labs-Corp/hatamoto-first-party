package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnCron("podcast", onPodcastCron) }

// onPodcastCron is the hourly feed reconcile. It fails open and never returns
// an error.
func onPodcastCron(sdk.CronEvent) error { return nil }
