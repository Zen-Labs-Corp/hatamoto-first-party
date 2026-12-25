package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// noSuchRoute is the body of the fallthrough, distinct from a missing row.
const noSuchRoute = "no such route"

// serve dispatches on the manifest pattern core matched (CONTRACT.md section
// 6). The public customer routes come first. Core authorises each admin route
// by its roles; a guest here means a call outside core, so it is refused as
// well. It never returns a Go error.
func serve(r sdk.HTTPRequest) (sdk.HTTPResponse, error) {
	if res, ok := servePublic(r); ok {
		return res, nil
	}
	if r.User == nil {
		return forbidden(), nil
	}
	get := r.Method == http.MethodGet || r.Method == http.MethodHead
	post := r.Method == http.MethodPost
	switch {
	case get && r.Pattern == "/admin/inbox":
		return serveInbox(r), nil
	case get && r.Pattern == "/admin/requests/{id}":
		return serveRequest(r), nil
	case post && r.Pattern == "/admin/requests/{id}":
		return serveRequestUpdate(r), nil
	case post && r.Pattern == "/admin/requests/{id}/status":
		return serveRequestStatus(r), nil
	case post && r.Pattern == "/admin/requests/{id}/notes":
		return serveRequestNotes(r), nil
	case post && r.Pattern == "/admin/requests/{id}/quote":
		return serveQuoteCreate(r), nil
	case get && r.Pattern == "/admin/quotes/{id}":
		return serveQuote(r), nil
	case post && r.Pattern == "/admin/quotes/{id}":
		return serveQuoteSave(r), nil
	case post && r.Pattern == "/admin/quotes/{id}/send":
		return serveQuoteSend(r), nil
	case get && r.Pattern == "/admin/quotes/{id}/print":
		return servePrint(r), nil
	case post && r.Pattern == "/admin/quotes/{id}/template":
		return serveQuoteTemplate(r), nil
	case get && r.Pattern == "/admin/templates":
		return serveTemplates(r), nil
	case post && r.Pattern == "/admin/templates":
		return serveTemplateSave(r), nil
	case post && r.Pattern == "/admin/templates/{id}/delete":
		return serveTemplateDelete(r), nil
	case (get || post) && r.Pattern == "/admin/prices":
		return servePrices(r), nil
	case get && r.Pattern == "/admin/calendar":
		return serveCalendar(r), nil
	case post && r.Pattern == "/admin/dates/hold":
		return serveDateHold(r), nil
	case post && r.Pattern == "/admin/dates/close":
		return serveDateClose(r), nil
	case post && r.Pattern == "/admin/dates/{id}/extend":
		return serveDateExtend(r), nil
	case post && r.Pattern == "/admin/dates/{id}/release":
		return serveDateRelease(r), nil
	case post && r.Pattern == "/admin/dates/{id}/reopen":
		return serveDateReopen(r), nil
	case post && r.Pattern == "/admin/queue":
		return serveQueueAdd(r), nil
	case post && r.Pattern == "/admin/queue/{id}/remove":
		return serveQueueRemove(r), nil
	case post && r.Pattern == "/admin/payments/{id}/refund":
		return servePaymentRefund(r), nil
	case post && r.Pattern == "/admin/cal/rotate":
		return serveCalRotate(r), nil
	case get && r.Pattern == "/admin/customers":
		return serveCustomers(r), nil
	case get && r.Pattern == "/admin/exports/customers.csv":
		return serveCustomersCSV(r), nil
	}
	return plain(http.StatusNotFound, noSuchRoute), nil
}
