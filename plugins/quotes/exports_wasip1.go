//go:build wasip1

package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// //go:wasmexport must sit in package main, one line per handled hook.

//go:wasmexport on_form_submitted
func onFormSubmittedExport() int32 { return guest.Run(sdk.FormSubmitted.Export()) }

//go:wasmexport http_handle
func httpHandle() int32 { return guest.Run(guest.HTTPExport) }

//go:wasmexport on_cron_maintain
func onCronMaintainExport() int32 { return guest.Run(guest.CronExport("maintain")) }

//go:wasmexport on_cron_purge
func onCronPurgeExport() int32 { return guest.Run(guest.CronExport("purge")) }

//go:wasmexport filter_render_page
func filterRenderPageExport() int32 { return guest.Run(sdk.RenderPage.Export()) }

//go:wasmexport filter_jsonld_enrich
func filterJSONLDEnrichExport() int32 { return guest.Run(sdk.JSONLDEnrich.Export()) }

//go:wasmexport filter_render_site_graph
func filterRenderSiteGraphExport() int32 { return guest.Run(sdk.RenderSiteGraph.Export()) }

// main is never called: a c-shared wasm module is a reactor.
func main() {}
