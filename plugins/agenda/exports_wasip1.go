//go:build wasip1

package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// //go:wasmexport must sit in package main, one line per handled hook.

//go:wasmexport filter_render_page
func filterRenderPage() int32 { return guest.Run(sdk.RenderPage.Export()) }

//go:wasmexport filter_builder_data
func filterBuilderData() int32 { return guest.Run(sdk.BuilderData.Export()) }

//go:wasmexport on_cron_mail
func onCronMailExport() int32 { return guest.Run(guest.CronExport("mail")) }

//go:wasmexport on_cron_tidy
func onCronTidyExport() int32 { return guest.Run(guest.CronExport("tidy")) }

//go:wasmexport on_run_step
func onRunStepExport() int32 { return guest.Run(sdk.RunStepExport) }

//go:wasmexport http_handle
func httpHandle() int32 { return guest.Run(guest.HTTPExport) }

// main is never called: a c-shared wasm module is a reactor.
func main() {}
