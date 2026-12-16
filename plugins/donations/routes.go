package main

import (
	"encoding/json"
	"net/http"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnHTTP(serve) }

// serve answers the routes. It never returns a Go error and never puts host
// or database error text in a body.
func serve(r sdk.HTTPRequest) (sdk.HTTPResponse, error) {
	switch r.Method + " " + r.Pattern {
	case "POST /checkout":
		return serveCheckout(r), nil
	case "POST /stripe/webhook":
		return serveStripeWebhook(r), nil
	case "POST /manage/link":
		return serveManageLink(r), nil
	case "GET /manage/portal":
		return serveManagePortal(r), nil
	case "GET /admin/summary":
		return serveSummary(r), nil
	case "GET /admin/recurring":
		return serveRecurring(r), nil
	case "GET /admin/gifts":
		return serveGifts(r), nil
	case "POST /admin/gifts/offline":
		return serveOffline(r), nil
	case "GET /admin/gifts.csv":
		return serveGiftsCSV(r), nil
	case "GET /admin/giftaid.csv":
		return serveGiftAidCSV(r), nil
	}
	return plain(http.StatusNotFound, "not found"), nil
}

func plain(code int, body string) sdk.HTTPResponse {
	return sdk.HTTPResponse{
		Status:  code,
		Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"},
		Body:    body,
	}
}

func jsonReply(code int, v any) sdk.HTTPResponse {
	b, _ := json.Marshal(v)
	return sdk.HTTPResponse{
		Status:  code,
		Headers: map[string]string{"Content-Type": "application/json; charset=utf-8", "Cache-Control": "no-store"},
		Body:    string(b),
	}
}

// failReply is the body of every JSON error.
func failReply(code int, msg string) sdk.HTTPResponse {
	return jsonReply(code, map[string]any{"ok": false, "error": msg})
}

func forbidden() sdk.HTTPResponse   { return failReply(http.StatusForbidden, "not allowed") }
func unavailable() sdk.HTTPResponse { return failReply(http.StatusServiceUnavailable, "unavailable") }

// logWarn writes one log line. Callers pass a step name and a host error code,
// never a key, an address, an amount or provider text.
func logWarn(msg string) {
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "donations " + msg}, nil)
}
