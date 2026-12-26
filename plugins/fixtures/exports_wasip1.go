//go:build wasip1

package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// //go:wasmexport must sit in package main, one line per handled hook.

//go:wasmexport http_handle
func httpHandle() int32 { return guest.Run(guest.HTTPExport) }

//go:wasmexport on_cron_maintain
func cronMaintainExport() int32 { return guest.Run(guest.CronExport("maintain")) }

//go:wasmexport on_entity_updated
func entityUpdatedExport() int32 { return guest.Run(sdk.EntityUpdated.Export()) }

//go:wasmexport on_entity_deleted
func entityDeletedExport() int32 { return guest.Run(sdk.EntityDeleted.Export()) }

//go:wasmexport filter_render_page
func filterRenderPageExport() int32 { return guest.Run(sdk.RenderPage.Export()) }

//go:wasmexport filter_jsonld_enrich
func filterJSONLDEnrichExport() int32 { return guest.Run(sdk.JSONLDEnrich.Export()) }

//go:wasmexport func_next_match
func funcNextMatchExport() int32 { return guest.Run(guest.FuncExport("next_match")) }

//go:wasmexport func_last_result
func funcLastResultExport() int32 { return guest.Run(guest.FuncExport("last_result")) }

//go:wasmexport func_upcoming
func funcUpcomingExport() int32 { return guest.Run(guest.FuncExport("upcoming")) }

//go:wasmexport func_form
func funcFormExport() int32 { return guest.Run(guest.FuncExport("form")) }

//go:wasmexport func_match
func funcMatchExport() int32 { return guest.Run(guest.FuncExport("match")) }

//go:wasmexport on_cron_mail
func cronMailExport() int32 { return guest.Run(guest.CronExport("mail")) }

// main is never called: a c-shared wasm module is a reactor.
func main() {}
