package main

import (
	"net/url"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnCron("send", cronSend) }

// newsletterRoute handles the newsletter patterns; ok is false for any other
// pattern, which the scaffold dispatcher goes on with. Core mounts a GET route
// for HEAD too, so every GET pattern lists its HEAD.
func newsletterRoute(r sdk.HTTPRequest) (sdk.HTTPResponse, bool) {
	switch r.Method + " " + r.Pattern {
	case "GET /unsubscribe", "HEAD /unsubscribe", "POST /unsubscribe":
		return serveUnsubscribe(r), true
	case "POST /hooks/postmark/{secret}":
		return servePostmarkHook(r), true
	case "POST /hooks/mailgun":
		return serveMailgunHook(r), true
	case "POST /hooks/ses":
		return serveSESHook(r), true
	case "GET /o/{token}", "HEAD /o/{token}":
		return serveOpen(r.PathValues["token"]), true
	case "GET /c/{token}", "HEAD /c/{token}":
		return serveClick(r.PathValues["token"], url.Values(r.Query)), true
	case "GET /admin/emails", "HEAD /admin/emails", "POST /admin/emails/plan", "POST /admin/emails/test",
		"POST /admin/emails/{id}/cancel", "POST /admin/emails/{id}/stop", "GET /admin/segments", "HEAD /admin/segments", "POST /admin/segments":
		return serveNewsletterAdmin(r), true
	case "GET /admin/lists", "HEAD /admin/lists", "POST /admin/lists", "POST /admin/lists/{id}", "POST /admin/lists/{id}/delete":
		return serveLists(r), true
	}
	return sdk.HTTPResponse{}, false
}

// cronSend is the one-minute send cron. The welcome mail draws from the tick's
// site mail share first; the queue gets the rest. (The name differs from the
// onCronSend wasm export in exports_wasip1.go.) A call that starts late waited
// for an instance slot that readers hold, so it works less or not at all.
func cronSend(ev sdk.CronEvent) error {
	d := paceFor(lateness(ev.ScheduledAt))
	if d == 0 {
		logWarn("send: site busy, tick skipped")
		return nil
	}
	b := &budget{end: now().Add(d)}
	sendWelcomes(b)
	sendTick(b)
	return nil
}
