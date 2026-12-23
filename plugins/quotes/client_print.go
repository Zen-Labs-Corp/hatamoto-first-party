package main

import (
	"net/http"
	"slices"

	"hatamoto.dev/sdk"
)

// quoteAccepted reports whether the customer has accepted the quote.
func quoteAccepted(cq *clientQuote) bool {
	return cq.RequestStatus == "accepted" || cq.RequestStatus == "done" || (cq.Acceptance != nil && cq.Acceptance.State == "accepted")
}

// printHref is the same-site address of the printable copy for a token.
func printHref(token string) string {
	return "/p/quotes/q/print?t=" + token
}

// serveClientPrint is GET /q/print?t=<token>: the print view of the accepted
// version, with the extras the customer ticked. The token is the only access
// control, as on the quote page; anything but an accepted quote is a 404.
func serveClientPrint(r sdk.HTTPRequest) sdk.HTTPResponse {
	token := queryValue(r, "t")
	if !validTokenShape(token) {
		return notFound()
	}
	cq, err := loadClient(token)
	if err != nil {
		return unavailable()
	}
	if cq == nil || !quoteAccepted(cq) {
		return notFound()
	}
	s, err := loadSettings()
	if err != nil {
		return unavailable()
	}
	ticks := effectiveTicks(cq.Latest, cq.Acceptance)
	t, err := clientTotals(cq.Latest, ticks)
	if err != nil {
		return failReply(http.StatusConflict, msgTooLarge)
	}
	v := *cq.Latest
	v.Lines = slices.Clone(v.Lines)
	for i, l := range v.Lines {
		v.Lines[i].Ticked = l.Optional && slices.Contains(ticks, l.Position)
	}
	pv, err := buildPrintViewAs(&quoteRow{Ref: cq.Ref, CustomerName: cq.CustomerName}, &v, s, clientMoney, taxName)
	if err != nil {
		return failReply(http.StatusConflict, msgTooLarge)
	}
	cur := v.Currency
	pv.Subtotal, pv.Tax, pv.Total = clientMoney(t.SubtotalMinor, cur), clientMoney(t.TaxMinor, cur), clientMoney(t.TotalMinor, cur)
	pv.Deposit, pv.ShowDeposit = clientMoney(t.DepositMinor, cur), t.DepositMinor > 0
	pv.Business = siteTitle()
	if a := cq.Acceptance; a != nil {
		pv.Accepted, pv.AcceptedBy, pv.AcceptedAt = true, a.TypedName, acceptedAtText(a.AcceptedAt, siteZone())
		if a.EarlyStart {
			pv.EarlyText = a.EarlyStartText
			if pv.EarlyText == "" {
				pv.EarlyText = "yes"
			}
		}
	}
	body, err := renderPrint(pv)
	if err != nil {
		return unavailable()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Headers: map[string]string{
		"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store", "X-Robots-Tag": "noindex"}, Body: body}
}
