package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// maxBodyBytes is the largest JSON body an admin route reads.
const maxBodyBytes = 16 << 10

// maxPathID bounds a numeric path value to what a JSON number holds exactly.
const maxPathID = 1 << 53

// adminRoute is one /admin route. owner mirrors the manifest: a route
// without a roles key is owner-only.
type adminRoute struct {
	method, pattern string
	owner           bool
	handle          func(sdk.HTTPRequest) sdk.HTTPResponse
}

// adminRoutes mirrors the /admin routes of plugin.json (admin_test checks it).
var adminRoutes = []adminRoute{
	{"GET", "/admin/orders", false, serveOrders},
	{"GET", "/admin/orders/{id}", false, serveOrder},
	{"POST", "/admin/orders/{id}/ship", false, serveShip},
	{"POST", "/admin/orders/{id}/ready", false, serveReady},
	{"POST", "/admin/orders/{id}/collected", false, serveCollected},
	{"POST", "/admin/orders/{id}/refund", true, serveRefund},
	{"POST", "/admin/orders/{id}/cancel", true, serveCancel},
	{"GET", "/admin/orders/{id}/slip", false, serveSlip},
	{"GET", "/admin/orders.csv", true, serveOrdersCSV},
	{"GET", "/admin/stock", false, serveStock},
	{"POST", "/admin/stock", false, serveStockPost},
	{"GET", routeAdminStockCSV, true, serveStockCSV},
	{"GET", "/admin/zones", true, serveZones},
	{"POST", "/admin/zones", true, serveZonesPost},
	{"GET", "/admin/pickups", true, servePickups},
	{"POST", "/admin/pickups", true, servePickupsPost},
	{"GET", "/admin/status", false, serveStatus},
	{"GET", "/admin/tax", true, serveTax},
	{"POST", "/admin/tax", true, serveTaxPost},
	{"GET", "/admin/products", false, serveProducts},
	{"GET", "/admin/products/{id}", false, serveProduct},
	{"POST", "/admin/products/{id}", true, serveProductPost},
	{"POST", "/admin/products/{id}/variants", true, serveVariantsPost},
	{"GET", "/admin/collections", false, serveCollections},
	{"POST", "/admin/collections", true, serveCollectionsPost},
	{"GET", routeAdminDiscounts, true, serveDiscounts},
	{"POST", routeAdminDiscounts, true, serveDiscountsPost},
	{"GET", "/admin/gift-cards", true, serveGiftCards},
	{"POST", "/admin/gift-cards", true, serveGiftCardsPost},
	{"POST", "/admin/orders/{id}/note", false, serveNote},
	{"POST", "/admin/orders/{id}/tags", false, serveTags},
	{"POST", "/admin/orders/ship", false, serveBulkShip},
	{"GET", "/admin/customers", false, serveCustomers},
	{"POST", "/admin/customers/export", true, serveCustomerExport},
	{"POST", "/admin/customers/erase", true, serveCustomerErase},
	{"GET", "/admin/emails", true, serveEmails},
	{"POST", "/admin/emails", true, serveEmailsPost},
	{"GET", "/admin/emails/{name}/preview", true, serveEmailPreview},
	{"POST", "/admin/emails/{name}/test", true, serveEmailTest},
	{"POST", routeAdminDLReset, true, serveDownloadsReset},
	{"GET", routeAdminMedia, true, serveMediaPicker},
	{"GET", routeAdminReports, true, serveReports},
	{"GET", routeAdminReportsCSV, true, serveReportsCSV},
	{"POST", routeAdminImport, true, serveImportPost},
	{"GET", routeAdminImport, true, serveImportGet},
}

// requestPattern is the manifest route that matched, or the path when the
// host left it empty (tests).
func requestPattern(r sdk.HTTPRequest) string {
	if r.Pattern != "" {
		return r.Pattern
	}
	return r.Path
}

// isAdmin reports whether the request is for an /admin route.
func isAdmin(r sdk.HTTPRequest) bool {
	return strings.HasPrefix(requestPattern(r), "/admin/")
}

// serveAdmin answers an /admin route with JSON. The manifest limits each
// route to its roles; this table checks them again (no user, or a role other
// than owner on an owner-only route, is 403) before any handler or host call.
// A panic is a JSON 500, never a redirect.
func serveAdmin(r sdk.HTTPRequest) (resp sdk.HTTPResponse) {
	defer func() {
		if rec := recover(); rec != nil {
			resp = failReply(500, "Something went wrong.")
		}
	}()
	method := r.Method
	if method == http.MethodHead {
		method = http.MethodGet
	}
	pattern := requestPattern(r)
	for _, rt := range adminRoutes {
		if rt.method != method || rt.pattern != pattern {
			continue
		}
		if r.User == nil || (rt.owner && !ownerOnly(r.User)) {
			return forbidden()
		}
		return rt.handle(r)
	}
	return failReply(404, "not found")
}

// ownerOnly reports whether u is the owner. The role is an open set: only
// "owner" passes.
func ownerOnly(u *sdk.HTTPUser) bool { return u != nil && u.Role == "owner" }

// decodeBody reads a JSON body of at most 16 KiB into v and refuses unknown
// keys and trailing data. It returns an error message, empty when the body is fine.
func decodeBody(r sdk.HTTPRequest, v any) string {
	return decodeBodyMax(r, v, maxBodyBytes)
}

// decodeBodyMax is decodeBody with a body cap of max bytes.
func decodeBodyMax(r sdk.HTTPRequest, v any, max int) string {
	if r.BodyB64 != "" || len(r.Body) > max {
		return "bad request"
	}
	dec := json.NewDecoder(strings.NewReader(r.Body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return "bad request"
	}
	if _, err := dec.Token(); err != io.EOF {
		return "bad request"
	}
	return ""
}

// failReply is the JSON answer of a refusal or failure.
func failReply(code int, msg string) sdk.HTTPResponse {
	return jsonReply(code, failBody(msg))
}

// failBody is the body of a refusal, for a reply that carries more keys.
func failBody(msg string) map[string]any {
	return map[string]any{"ok": false, "error": msg}
}

func forbidden() sdk.HTTPResponse   { return failReply(403, "forbidden") }
func unavailable() sdk.HTTPResponse { return failReply(503, "The shop could not answer; try again.") }

// pathID reads the {id} path value: a whole number from 1 to 2^53.
func pathID(r sdk.HTTPRequest) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValues["id"], 10, 64)
	return id, err == nil && id >= 1 && id <= maxPathID
}

// serveStatus tells the screen who is signed in and whether the shop can take
// payments. It never holds a key or a secret.
func serveStatus(r sdk.HTTPRequest) sdk.HTTPResponse {
	f, err := readFlow()
	if err != nil {
		return unavailable()
	}
	tz, fallback := siteZone()
	return jsonReply(200, map[string]any{
		"ok": true, "role": r.User.Role, "user_id": r.User.ID, "currency": f.Currency, "order_prefix": f.OrderPrefix,
		"test_mode": f.testMode(), "stripe_ready": f.ready(), "owner_email_set": f.OwnerEmail != "",
		"low_stock_threshold": f.LowStock, "low_stock_hour": f.LowStockHour, "time_zone": tz, "tz_fallback": fallback,
	})
}
