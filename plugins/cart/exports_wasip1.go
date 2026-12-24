//go:build wasip1

package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// main is never called: a c-shared wasm module is a reactor.
func main() {}

//go:wasmexport filter_render_page
func filterRenderPageExport() int32 { return guest.Run(sdk.RenderPage.Export()) }

//go:wasmexport filter_jsonld_enrich
func filterJSONLDEnrichExport() int32 { return guest.Run(sdk.JSONLDEnrich.Export()) }

//go:wasmexport filter_builder_data
func filterBuilderDataExport() int32 { return guest.Run(sdk.BuilderData.Export()) }

//go:wasmexport func_availability
func funcAvailabilityExport() int32 { return guest.Run(guest.FuncExport("availability")) }

//go:wasmexport on_run_step
func onRunStepExport() int32 { return guest.Run(sdk.RunStepExport) }

//go:wasmexport http_handle
func httpHandle() int32 { return guest.Run(guest.HTTPExport) }

//go:wasmexport on_cron_maintain
func onCronMaintainExport() int32 { return guest.Run(guest.CronExport("maintain")) }

//go:wasmexport on_cron_refresh
func onCronRefreshExport() int32 { return guest.Run(guest.CronExport("refresh")) }

//go:wasmexport on_cron_mail
func onCronMailExport() int32 { return guest.Run(guest.CronExport("mail")) }

//go:wasmexport on_cron_daily
func onCronDailyExport() int32 { return guest.Run(guest.CronExport("daily")) }

//go:wasmexport on_entity_published
func onEntityPublishedExport() int32 { return guest.Run(sdk.EntityPublished.Export()) }

//go:wasmexport on_entity_updated
func onEntityUpdatedExport() int32 { return guest.Run(sdk.EntityUpdated.Export()) }

//go:wasmexport on_entity_deleted
func onEntityDeletedExport() int32 { return guest.Run(sdk.EntityDeleted.Export()) }

//go:wasmexport on_import_completed
func onImportCompletedExport() int32 { return guest.Run(sdk.ImportCompleted.Export()) }
