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

//go:wasmexport filter_render_page
func filterRenderPageExport() int32 { return guest.Run(sdk.RenderPage.Export()) }

//go:wasmexport func_price_line
func funcPriceLineExport() int32 { return guest.Run(guest.FuncExport("price_line")) }

//go:wasmexport func_bookable
func funcBookableExport() int32 { return guest.Run(guest.FuncExport("bookable")) }

//go:wasmexport func_staff_line
func funcStaffLineExport() int32 { return guest.Run(guest.FuncExport("staff_line")) }

//go:wasmexport func_menu
func funcMenuExport() int32 { return guest.Run(guest.FuncExport("menu")) }

//go:wasmexport func_team
func funcTeamExport() int32 { return guest.Run(guest.FuncExport("team")) }

//go:wasmexport filter_jsonld_enrich
func filterJSONLDEnrichExport() int32 { return guest.Run(sdk.JSONLDEnrich.Export()) }

//go:wasmexport filter_render_site_graph
func filterRenderSiteGraphExport() int32 { return guest.Run(sdk.RenderSiteGraph.Export()) }
