//go:build wasip1

package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// //go:wasmexport must sit in package main, one line per handled hook.

// main is never called: a c-shared wasm module is a reactor.
func main() {}

//go:wasmexport on_entity_created
func onEntityCreatedExport() int32 { return guest.Run(sdk.EntityCreated.Export()) }

//go:wasmexport on_entity_published
func onEntityPublishedExport() int32 { return guest.Run(sdk.EntityPublished.Export()) }

//go:wasmexport on_entity_updated
func onEntityUpdatedExport() int32 { return guest.Run(sdk.EntityUpdated.Export()) }

//go:wasmexport on_entity_deleted
func onEntityDeletedExport() int32 { return guest.Run(sdk.EntityDeleted.Export()) }

//go:wasmexport http_handle
func httpHandle() int32 { return guest.Run(guest.HTTPExport) }

//go:wasmexport on_cron_maintain
func onCronMaintainExport() int32 { return guest.Run(guest.CronExport("maintain")) }

//go:wasmexport on_cron_mail
func onCronMailExport() int32 { return guest.Run(guest.CronExport("mail")) }

//go:wasmexport on_cron_ical
func onCronICalExport() int32 { return guest.Run(guest.CronExport("ical")) }

//go:wasmexport filter_render_page
func filterRenderPageExport() int32 { return guest.Run(sdk.RenderPage.Export()) }

//go:wasmexport func_search_date
func funcSearchDateExport() int32 { return guest.Run(guest.FuncExport("search_date")) }

//go:wasmexport func_from_price
func funcFromPriceExport() int32 { return guest.Run(guest.FuncExport("from_price")) }

//go:wasmexport filter_jsonld_enrich
func filterJSONLDEnrichExport() int32 { return guest.Run(sdk.JSONLDEnrich.Export()) }
