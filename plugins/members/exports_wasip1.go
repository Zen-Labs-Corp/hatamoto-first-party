//go:build wasip1

package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// //go:wasmexport must sit in package main, one line per handled hook. The
// todos that add a handler add its export here.

//go:wasmexport http_handle
func httpHandle() int32 { return guest.Run(guest.HTTPExport) }

//go:wasmexport filter_access_check
func filterAccessCheck() int32 { return guest.Run(sdk.AccessCheck.Export()) }

//go:wasmexport filter_access_visitor
func filterAccessVisitor() int32 { return guest.Run(sdk.AccessVisitor.Export()) }

//go:wasmexport filter_access_gate
func filterAccessGate() int32 { return guest.Run(sdk.AccessGate.Export()) }

//go:wasmexport filter_builder_data
func filterBuilderData() int32 { return guest.Run(sdk.BuilderData.Export()) }

//go:wasmexport filter_render_page
func filterRenderPage() int32 { return guest.Run(sdk.RenderPage.Export()) }

//go:wasmexport filter_request_redirect
func filterRequestRedirect() int32 { return guest.Run(sdk.RequestRedirect.Export()) }

//go:wasmexport filter_jsonld_enrich
func filterJSONLDEnrich() int32 { return guest.Run(sdk.JSONLDEnrich.Export()) }

//go:wasmexport filter_sitemap_urls
func filterSitemapURLs() int32 { return guest.Run(sdk.SitemapURLsF.Export()) }

//go:wasmexport on_cron_prune
func onCronPrune() int32 { return guest.Run(guest.CronExport("prune")) }

//go:wasmexport on_cron_podcast
func onCronPodcast() int32 { return guest.Run(guest.CronExport("podcast")) }

//go:wasmexport on_entity_published
func onEntityPublished() int32 { return guest.Run(sdk.EntityPublished.Export()) }

//go:wasmexport on_entity_updated
func onEntityUpdated() int32 { return guest.Run(sdk.EntityUpdated.Export()) }

//go:wasmexport on_entity_deleted
func onEntityDeleted() int32 { return guest.Run(sdk.EntityDeleted.Export()) }

//go:wasmexport on_import_completed
func onImportCompleted() int32 { return guest.Run(sdk.ImportCompleted.Export()) }

//go:wasmexport on_cron_send
func onCronSend() int32 { return guest.Run(guest.CronExport("send")) }

//go:wasmexport on_cron_mailretry
func onCronMailretry() int32 { return guest.Run(guest.CronExport("mailretry")) }

//go:wasmexport on_cron_renewals
func onCronRenewals() int32 { return guest.Run(guest.CronExport("renewals")) }

//go:wasmexport on_cron_snapshot
func onCronSnapshot() int32 { return guest.Run(guest.CronExport("snapshot")) }

// main is never called: a c-shared wasm module is a reactor.
func main() {}
