//go:build wasip1

package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// //go:wasmexport must sit in package main, one line per handled hook.

//go:wasmexport on_entity_updated
func onEntityUpdatedExport() int32 { return guest.Run(sdk.EntityUpdated.Export()) }

//go:wasmexport on_entity_deleted
func onEntityDeletedExport() int32 { return guest.Run(sdk.EntityDeleted.Export()) }

//go:wasmexport http_handle
func httpHandle() int32 { return guest.Run(guest.HTTPExport) }

//go:wasmexport on_cron_maintain
func onCronMaintainExport() int32 { return guest.Run(guest.CronExport("maintain")) }

//go:wasmexport on_cron_tick
func onCronTickExport() int32 { return guest.Run(guest.CronExport("tick")) }

//go:wasmexport on_cron_mail
func onCronMailExport() int32 { return guest.Run(guest.CronExport("mail")) }

//go:wasmexport filter_render_page
func filterRenderPageExport() int32 { return guest.Run(sdk.RenderPage.Export()) }

//go:wasmexport filter_jsonld_enrich
func filterJSONLDEnrichExport() int32 { return guest.Run(sdk.JSONLDEnrich.Export()) }

//go:wasmexport func_next_sessions
func funcNextSessionsExport() int32 { return guest.Run(guest.FuncExport("next_sessions")) }

//go:wasmexport func_teaches
func funcTeachesExport() int32 { return guest.Run(guest.FuncExport("teaches")) }

//go:wasmexport func_from_price
func funcFromPriceExport() int32 { return guest.Run(guest.FuncExport("from_price")) }

//go:wasmexport func_day_pass_price
func funcDayPassPriceExport() int32 { return guest.Run(guest.FuncExport("day_pass_price")) }

//go:wasmexport func_room_from_price
func funcRoomFromPriceExport() int32 { return guest.Run(guest.FuncExport("room_from_price")) }

// main is never called: a c-shared wasm module is a reactor.
func main() {}
