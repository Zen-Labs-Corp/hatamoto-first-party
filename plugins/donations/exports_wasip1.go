//go:build wasip1

package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// //go:wasmexport must sit in package main, one line per handled hook.

// main is never called: a c-shared wasm module is a reactor.
func main() {}

//go:wasmexport http_handle
func httpHandle() int32 { return guest.Run(guest.HTTPExport) }

//go:wasmexport on_cron_upkeep
func onCronUpkeepExport() int32 { return guest.Run(guest.CronExport("upkeep")) }

//go:wasmexport filter_render_page
func filterRenderPageExport() int32 { return guest.Run(sdk.RenderPage.Export()) }

//go:wasmexport func_raised
func funcRaisedExport() int32 { return guest.Run(guest.FuncExport("raised")) }

//go:wasmexport func_percent
func funcPercentExport() int32 { return guest.Run(guest.FuncExport("percent")) }

//go:wasmexport func_donors
func funcDonorsExport() int32 { return guest.Run(guest.FuncExport("donors")) }

//go:wasmexport func_days_left
func funcDaysLeftExport() int32 { return guest.Run(guest.FuncExport("days_left")) }

//go:wasmexport func_goal
func funcGoalExport() int32 { return guest.Run(guest.FuncExport("goal")) }

//go:wasmexport filter_render_site_graph
func filterRenderSiteGraphExport() int32 { return guest.Run(sdk.RenderSiteGraph.Export()) }

//go:wasmexport filter_render_head
func filterRenderHeadExport() int32 { return guest.Run(sdk.RenderHead.Export()) }
