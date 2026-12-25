//go:build wasip1

package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// //go:wasmexport must sit in package main, one line per handled hook.

//go:wasmexport func_session_when
func funcSessionWhen() int32 { return guest.Run(guest.FuncExport("session_when")) }

//go:wasmexport func_session_speakers
func funcSessionSpeakers() int32 { return guest.Run(guest.FuncExport("session_speakers")) }

//go:wasmexport func_speaker_sessions
func funcSpeakerSessions() int32 { return guest.Run(guest.FuncExport("speaker_sessions")) }

//go:wasmexport func_session_info
func funcSessionInfo() int32 { return guest.Run(guest.FuncExport("session_info")) }

//go:wasmexport func_session_ics
func funcSessionICS() int32 { return guest.Run(guest.FuncExport("session_ics")) }

//go:wasmexport func_speaker_session_url
func funcSpeakerSessionURL() int32 { return guest.Run(guest.FuncExport("speaker_session_url")) }

//go:wasmexport func_cfp_open
func funcCFPOpen() int32 { return guest.Run(guest.FuncExport("cfp_open")) }

//go:wasmexport filter_render_page
func filterRenderPage() int32 { return guest.Run(sdk.RenderPage.Export()) }

//go:wasmexport filter_builder_data
func filterBuilderData() int32 { return guest.Run(sdk.BuilderData.Export()) }

//go:wasmexport filter_jsonld_enrich
func filterJSONLDEnrich() int32 { return guest.Run(sdk.JSONLDEnrich.Export()) }

//go:wasmexport on_entity_updated
func onEntityUpdatedExport() int32 { return guest.Run(sdk.EntityUpdated.Export()) }

//go:wasmexport on_entity_published
func onEntityPublishedExport() int32 { return guest.Run(sdk.EntityPublished.Export()) }

//go:wasmexport on_entity_deleted
func onEntityDeletedExport() int32 { return guest.Run(sdk.EntityDeleted.Export()) }

//go:wasmexport on_import_completed
func onImportCompletedExport() int32 { return guest.Run(sdk.ImportCompleted.Export()) }

//go:wasmexport on_cron_index
func onCronIndexExport() int32 { return guest.Run(guest.CronExport("index")) }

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
