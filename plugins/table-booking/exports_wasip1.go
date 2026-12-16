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
func onCronMaintainExport() int32 { return guest.Run(guest.CronExport("maintain")) }

//go:wasmexport on_cron_mail
func onCronMailExport() int32 { return guest.Run(guest.CronExport("mail")) }

//go:wasmexport filter_jsonld_enrich
func filterJSONLDEnrichExport() int32 { return guest.Run(sdk.JSONLDEnrich.Export()) }

//go:wasmexport filter_builder_data
func filterBuilderDataExport() int32 { return guest.Run(sdk.BuilderData.Export()) }

//go:wasmexport filter_render_page
func filterRenderPageExport() int32 { return guest.Run(sdk.RenderPage.Export()) }

//go:wasmexport func_menu_board
func funcMenuBoardExport() int32 { return guest.Run(guest.FuncExport("menu_board")) }

//go:wasmexport func_menu
func funcMenuExport() int32 { return guest.Run(guest.FuncExport("menu")) }

//go:wasmexport func_menu_section
func funcMenuSectionExport() int32 { return guest.Run(guest.FuncExport("menu_section")) }

//go:wasmexport func_menu_item
func funcMenuItemExport() int32 { return guest.Run(guest.FuncExport("menu_item")) }

//go:wasmexport func_menu_allergen
func funcMenuAllergenExport() int32 { return guest.Run(guest.FuncExport("menu_allergen")) }

//go:wasmexport func_space_cards
func funcSpaceCardsExport() int32 { return guest.Run(guest.FuncExport("space_cards")) }

//go:wasmexport func_space
func funcSpaceExport() int32 { return guest.Run(guest.FuncExport("space")) }

//go:wasmexport func_experience_cards
func funcExperienceCardsExport() int32 { return guest.Run(guest.FuncExport("experience_cards")) }

//go:wasmexport func_experience
func funcExperienceExport() int32 { return guest.Run(guest.FuncExport("experience")) }

// main is never called: a c-shared wasm module is a reactor.
func main() {}
