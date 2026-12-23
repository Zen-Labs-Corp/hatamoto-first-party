package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// The upkeep job is a stub. Later parts add the mail queue and the retention
// jobs; nothing queues mail yet, so it makes no host call.
func init() { guest.OnCron(cronUpkeep, func(sdk.CronEvent) error { return nil }) }
