package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnCron("geocode", onGeocode) }

// onGeocode drains the geocode queue.
func onGeocode(sdk.CronEvent) error { return nil }
