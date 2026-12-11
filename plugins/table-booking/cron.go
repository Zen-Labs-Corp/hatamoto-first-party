package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	// Both jobs are declared now so the manifest equals the contract; they do
	// nothing until later phases give them work.
	guest.OnCron("maintain", func(sdk.CronEvent) error { return nil })
	guest.OnCron("mail", func(sdk.CronEvent) error { return nil })
}
