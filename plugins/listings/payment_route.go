package main

import (
	"html"
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	routePayment    = "/payment"
	maxPaymentQuery = 32 // bytes of one accepted query value
)

// servePayment is GET /payment, the answer of the payment_estimate form when
// scripts are off. The route is public. It stores nothing, logs nothing and
// echoes only the clamped figures, never the raw query text.
func servePayment(r sdk.HTTPRequest) (resp sdk.HTTPResponse) {
	defer func() {
		if recover() != nil {
			resp = plain(http.StatusBadRequest, "bad request")
		}
	}()
	q := func(k string) string {
		if v := r.Query[k]; len(v) > 0 && len(v[0]) <= maxPaymentQuery {
			return strings.TrimSpace(v[0])
		}
		return ""
	}
	s, ok := readSettings()
	if !ok {
		return plain(http.StatusServiceUnavailable, "The estimate is not available right now.")
	}
	currency, back := s.Currency, ""
	var fallback int64
	if e, ok := payRow(q("entry"), s); ok {
		if e.onRequest() {
			return plain(http.StatusBadRequest, "No price is published for this entry.")
		}
		if e.Currency != "" {
			currency = e.Currency
		}
		if p := sitePath(e.Path); p != "" {
			back = p + "#lst-pay"
		}
		fallback, _ = e.payable()
	}
	in := payInput{Price: fallback, DepositPct: s.PayDepositPct, RatePct: s.PayRatePct, Years: s.PayYears}
	if v := q("price"); intText.MatchString(v) {
		in.Price, _ = strconv.ParseInt(v, 10, 64)
	}
	if v := q("deposit"); intText.MatchString(v) {
		n, _ := strconv.ParseInt(v, 10, 64)
		in.DepositPct = int(min(n, 100))
	}
	if v := q("rate"); decimalText.MatchString(v) {
		in.RatePct, _ = strconv.ParseFloat(v, 64)
	}
	if v := q("term"); intText.MatchString(v) {
		n, _ := strconv.ParseInt(v, 10, 64)
		in.Years = int(min(n, 100))
	}
	in, ok = clampInput(in)
	if !ok {
		return plain(http.StatusBadRequest, "Enter a price.")
	}
	return sdk.HTTPResponse{
		Status:  http.StatusOK,
		Headers: map[string]string{"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store"},
		Body:    paymentPage(in, currency, back),
	}
}

// paymentPage renders the estimate. Every value is escaped; the host sandbox
// allows inline style but no script and no form.
func paymentPage(in payInput, currency, back string) string {
	money := func(units int64) string { return html.EscapeString(formatPrice(units*100, currency)) }
	deposit := in.Price * int64(in.DepositPct) / 100
	rate := strconv.FormatFloat(in.RatePct, 'f', -1, 64)
	var b strings.Builder
	b.WriteString(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="robots" content="noindex">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Payment estimate</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:32rem;margin:3rem auto;padding:0 1rem}h1{font-size:1.5rem}.big{font-size:1.75rem;margin:1rem 0}.small{color:#555;font-size:.9rem}</style>
</head>
<body>
<h1>Payment estimate</h1>
`)
	b.WriteString(`<p class="big">About <strong>` + money(monthlyPayment(in)) + `</strong> a month</p>` + "\n")
	b.WriteString(`<p>Price ` + money(in.Price) + `, deposit ` + strconv.Itoa(in.DepositPct) + ` % (` + money(deposit) +
		`), rate ` + rate + ` %, ` + strconv.Itoa(in.Years) + ` years.</p>` + "\n")
	b.WriteString(`<p class="small">Estimate only, not advice. Repayment loan, the rate fixed for the whole term.</p>` + "\n")
	if back != "" {
		b.WriteString(`<p><a href="` + html.EscapeString(back) + `">Change the figures</a></p>` + "\n")
	}
	b.WriteString("</body>\n</html>\n")
	return b.String()
}
