package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnCron(cronDaily, func(sdk.CronEvent) error { return nil })
}
