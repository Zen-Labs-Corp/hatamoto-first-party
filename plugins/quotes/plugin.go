// Command quotes is a Hatamoto plugin: quote requests from watched forms into an owner inbox.
package main

import (
	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnAction(sdk.FormSubmitted, onFormSubmitted)
	guest.OnHTTP(serve)
	guest.OnCron("maintain", onCronMaintain)
	guest.OnCron("purge", onCronPurge)
	guest.OnFilter(sdk.RenderPage, pageFilter)
	guest.OnFilter(sdk.JSONLDEnrich, jsonldFilter)
	guest.OnFilter(sdk.RenderSiteGraph, siteGraphFilter)
}
