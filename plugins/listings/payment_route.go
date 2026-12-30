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
	if q("disclosure") == "full" {
		return serveCredit(q, s)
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

// serveCredit answers the full-mode form. The price comes from the entry (a
// query price is ignored when an entry is given) or from price; the deposit is
// in whole units and the term in months; rate and fees come only from the
// settings. It stores and logs nothing.
func serveCredit(q func(string) string, s settings) sdk.HTTPResponse {
	if !s.CreditAPRSet || s.creditStatement() == "" {
		return plain(http.StatusNotFound, "No finance example is available.")
	}
	currency, back := s.Currency, ""
	var price int64
	if id := q("entry"); id != "" {
		e, ok := payRow(id, s)
		if !ok || e.Status == "" {
			return plain(http.StatusNotFound, "No finance example is available.")
		}
		if p := attrText(e.Period); e.PriceMinor == nil || *e.PriceMinor < 1 || e.onRequest() || (p != "" && p != "none") {
			return plain(http.StatusBadRequest, "No price is published for this entry.")
		}
		price = *e.PriceMinor
		if e.Currency != "" {
			currency = e.Currency
		}
		if p := sitePath(e.Path); p != "" {
			back = p + "#lst-pay"
		}
	} else {
		v := q("price")
		units, err := strconv.ParseInt(v, 10, 64)
		if !intText.MatchString(v) || err != nil || units < 1 || units > maxCreditPriceMinor/100 {
			return plain(http.StatusBadRequest, "Enter a price.")
		}
		price = units * 100
	}
	choice, ok := creditDefaults(price, s)
	if !ok {
		return plain(http.StatusNotFound, "No finance example is available.")
	}
	deposit, months := choice.DepositMinor, choice.Months
	if v := q("deposit"); intText.MatchString(v) {
		n, _ := strconv.ParseInt(v, 10, 64)
		deposit = min(n, maxCreditPriceMinor/100) * 100
	}
	if v := q("term"); intText.MatchString(v) {
		n, _ := strconv.ParseInt(v, 10, 64)
		months = int(min(n, 1000))
	}
	ch, ok := clampCredit(price, deposit, months, s, currency)
	if !ok {
		return plain(http.StatusNotFound, "No finance example is available.")
	}
	ex, ok := creditMaths(price, ch.DepositMinor, ch.Months, creditTermsOf(s))
	if !ok {
		return plain(http.StatusNotFound, "No finance example is available.")
	}
	return sdk.HTTPResponse{
		Status:  http.StatusOK,
		Headers: map[string]string{"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store"},
		Body:    creditPage(ex, ch, currency, s.creditStatement(), back),
	}
}

// creditPage renders the example: the headline line and the items (nine, plus the last and final payments when they apply) all
// in one style, then the statement. Every value is escaped; the host sandbox
// allows inline style but no script and no form.
func creditPage(ex creditExample, ch creditChoice, currency, statement, back string) string {
	money := func(minor int64) string { return html.EscapeString(formatMinor(minor, currency)) }
	item := func(label, value string) string {
		return `<p class="item"><span>` + html.EscapeString(label) + `</span> ` + value + "</p>\n"
	}
	count := strconv.Itoa(ex.RegularCount)
	var b strings.Builder
	b.WriteString(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="robots" content="noindex">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Representative example</title>
<style>body{font:16px/1.5 system-ui,sans-serif;max-width:32rem;margin:3rem auto;padding:0 1rem}h1{font-size:1.5rem}.item{margin:.25rem 0}.item span{color:#555}</style>
</head>
<body>
<h1>Representative example</h1>
`)
	for _, n := range ch.Notes {
		b.WriteString(`<p class="item">` + html.EscapeString(n) + "</p>\n")
	}
	line := count + " monthly payments of " + money(ex.Regular)
	if ex.Last != 0 {
		line += ", then " + money(ex.Last)
	}
	b.WriteString(`<p class="item">` + line + "</p>\n")
	b.WriteString(item("Cash price", money(ex.PriceMinor)))
	b.WriteString(item("Deposit", money(ex.DepositMinor)))
	b.WriteString(item("Total amount of credit", money(ex.CreditMinor)))
	b.WriteString(item("Duration", strconv.Itoa(ex.Months)+" months"))
	b.WriteString(item(count+" monthly payments of", money(ex.Regular)))
	if ex.Last != 0 {
		b.WriteString(item("Last monthly payment", money(ex.Last)))
	}
	if ex.FinalMinor != 0 {
		b.WriteString(item("Optional final payment", money(ex.FinalMinor)))
	}
	b.WriteString(item("Other charges", money(ex.FeesMinor)))
	b.WriteString(item("Total amount payable", money(ex.TotalPayable)))
	b.WriteString(item("Fixed rate of interest", html.EscapeString(percentText(ex.RateBP))+" a year"))
	b.WriteString(item("Representative APR", html.EscapeString(percentText(ex.APRbp))))
	if statement != "" {
		b.WriteString(`<p class="item">` + html.EscapeString(statement) + "</p>\n")
	}
	if back != "" {
		b.WriteString(`<p><a href="` + html.EscapeString(back) + `">Change the figures</a></p>` + "\n")
	}
	b.WriteString("</body>\n</html>\n")
	return b.String()
}
