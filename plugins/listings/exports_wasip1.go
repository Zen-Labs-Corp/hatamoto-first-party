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

//go:wasmexport on_import_completed
func onImportCompletedExport() int32 { return guest.Run(sdk.ImportCompleted.Export()) }

//go:wasmexport on_run_step
func onRunStepExport() int32 { return guest.Run(sdk.RunStepExport) }

//go:wasmexport http_handle
func httpHandle() int32 { return guest.Run(guest.HTTPExport) }

//go:wasmexport on_cron_maintain
func onCronMaintainExport() int32 { return guest.Run(guest.CronExport("maintain")) }

//go:wasmexport on_cron_alerts
func onCronAlertsExport() int32 { return guest.Run(guest.CronExport("alerts")) }

//go:wasmexport on_cron_catchup
func onCronCatchupExport() int32 { return guest.Run(guest.CronExport("catchup")) }

//go:wasmexport on_cron_contributors
func onCronContributorsExport() int32 { return guest.Run(guest.CronExport("contributors")) }

//go:wasmexport on_cron_pending
func onCronPendingExport() int32 { return guest.Run(guest.CronExport("pending")) }

//go:wasmexport on_cron_placements
func onCronPlacementsExport() int32 { return guest.Run(guest.CronExport("placements")) }

//go:wasmexport on_cron_reviews
func onCronReviewsExport() int32 { return guest.Run(guest.CronExport("reviews")) }

//go:wasmexport on_form_submitted
func onFormSubmittedExport() int32 { return guest.Run(sdk.FormSubmitted.Export()) }

//go:wasmexport filter_render_page
func filterRenderPageExport() int32 { return guest.Run(sdk.RenderPage.Export()) }

//go:wasmexport on_cron_geocode
func onCronGeocodeExport() int32 { return guest.Run(guest.CronExport("geocode")) }

//go:wasmexport filter_render_head
func filterRenderHeadExport() int32 { return guest.Run(sdk.RenderHead.Export()) }

//go:wasmexport func_geo
func funcGeoExport() int32 { return guest.Run(guest.FuncExport("geo")) }

//go:wasmexport func_claimed
func funcClaimedExport() int32 { return guest.Run(guest.FuncExport("claimed")) }

//go:wasmexport func_rating
func funcRatingExport() int32 { return guest.Run(guest.FuncExport("rating")) }

//go:wasmexport func_reviews
func funcReviewsExport() int32 { return guest.Run(guest.FuncExport("reviews")) }

//go:wasmexport func_placed
func funcPlacedExport() int32 { return guest.Run(guest.FuncExport("placed")) }

//go:wasmexport func_latest
func funcLatestExport() int32 { return guest.Run(guest.FuncExport("latest")) }

//go:wasmexport filter_builder_data
func filterBuilderDataExport() int32 { return guest.Run(sdk.BuilderData.Export()) }

//go:wasmexport filter_jsonld_enrich
func filterJSONLDEnrichExport() int32 { return guest.Run(sdk.JSONLDEnrich.Export()) }

//go:wasmexport func_payment
func funcPaymentExport() int32 { return guest.Run(guest.FuncExport("payment")) }

//go:wasmexport func_credit_statement
func funcCreditStatementExport() int32 {
	return guest.Run(guest.FuncExport("credit_statement"))
}

//go:wasmexport on_cron_responses
func onCronResponses() int32 { return guest.Run(guest.CronExport("responses")) }

// form.submission.purged and form.submit.before need Hatamoto 1.5.12; an older
// host never calls these exports and ignores them.

//go:wasmexport on_form_submission_purged
func onFormSubmissionPurgedExport() int32 { return guest.Run(formSubmissionPurged.Export()) }

//go:wasmexport filter_form_submit_before
func filterFormSubmitBeforeExport() int32 { return guest.Run(formSubmitBefore.Export()) }
