package main

import (
	"bytes"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// printLine is one row of the print view.
type printLine struct {
	Description, Qty, Unit, Price, Total string
	Note                                 string
}

// printView is everything the print template shows.
type printView struct {
	Ref, Business, Customer           string
	Draft                             bool
	Version                           int
	ValidUntil, SentOn                string
	Lines, Extras                     []printLine
	Subtotal, Tax, Total, Deposit     string
	TaxLabel                          string
	IncludesTax, ShowTax, ShowDeposit bool
	Terms, Notice                     string
	// The acceptance record, set on an accepted customer copy.
	Accepted                          bool
	AcceptedBy, AcceptedAt, EarlyText string
}

// formatQty writes hundredths as a quantity: 1400 is "14", 150 is "1.5".
func formatQty(h int64) string {
	s := strconv.FormatInt(h/100, 10)
	if f := h % 100; f != 0 {
		s += "." + strings.TrimRight(strconv.FormatInt(100+f, 10)[1:], "0")
	}
	return s
}

// longDate writes YYYY-MM-DD as "7 January 2027"; anything else is returned as is.
func longDate(s string) string {
	if len(s) > 10 {
		s = s[:10]
	}
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return s
	}
	return t.Format("2 January 2006")
}

// shortDate writes YYYY-MM-DD in the given layout ("2 Jan"); anything else is
// returned as is.
func shortDate(s, layout string) string {
	if len(s) > 10 {
		s = s[:10]
	}
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return s
	}
	return t.Format(layout)
}

// buildPrintView lays out one version. A draft is priced from the settings, a
// sent version from the figures frozen in it.
func buildPrintView(q *quoteRow, v *quoteVersion, s settings) (printView, error) {
	return buildPrintViewAs(q, v, s, formatMoney, "Tax")
}

// buildPrintViewAs is buildPrintView with the money writer and the name of the
// tax row chosen by the caller: the customer copy reads like the quote page.
func buildPrintViewAs(q *quoteRow, v *quoteVersion, s settings, money func(int64, string) string, taxName string) (printView, error) {
	draft := v.SentAt == ""
	cur, taxBP, inclusive := v.Currency, v.TaxRateBP, v.PricesIncludeTax
	var t totals
	var err error
	if draft {
		cur, taxBP, inclusive = s.Currency, s.TaxRateBP, s.PricesIncludeTax
		t, err = draftTotals(v, s)
		if err != nil {
			return printView{}, err
		}
	} else {
		t = totals{SubtotalMinor: v.SubtotalMinor, TaxMinor: v.TaxMinor, TotalMinor: v.TotalMinor, DepositMinor: v.DepositMinor}
	}
	pv := printView{
		Ref: q.Ref, Customer: q.CustomerName, Draft: draft, Version: v.Version,
		ValidUntil: longDate(v.ValidUntil), Terms: v.Terms, Notice: v.Notice,
		Subtotal: money(t.SubtotalMinor, cur), Tax: money(t.TaxMinor, cur), Total: money(t.TotalMinor, cur),
		Deposit: money(t.DepositMinor, cur), IncludesTax: inclusive, ShowTax: taxBP > 0, ShowDeposit: t.DepositMinor > 0,
		TaxLabel: taxName + " " + formatBP(taxBP),
	}
	if draft {
		pv.Terms, pv.Notice = s.QuoteTerms, s.CancellationNotice
	} else {
		pv.SentOn = longDate(v.SentAt)
	}
	for _, l := range v.Lines {
		lt, err := lineTotal(moneyLine{QtyH: l.QtyH, UnitPriceMinor: l.UnitPriceMinor})
		if err != nil {
			return printView{}, err
		}
		row := printLine{Description: l.Description, Qty: formatQty(l.QtyH), Unit: l.Unit, Price: money(l.UnitPriceMinor, cur), Total: money(lt, cur)}
		switch {
		case l.Optional && !l.Ticked:
			pv.Extras = append(pv.Extras, row)
		case l.Optional:
			row.Note = "optional, included"
			pv.Lines = append(pv.Lines, row)
		default:
			pv.Lines = append(pv.Lines, row)
		}
	}
	return pv, nil
}

// formatBP writes basis points as a percentage: 2000 is "20%", 725 is "7.25%".
func formatBP(bp int) string {
	s := strconv.Itoa(bp / 100)
	if f := bp % 100; f != 0 {
		s += "." + strings.TrimRight(strconv.Itoa(100 + f)[1:], "0")
	}
	return s + "%"
}

var printTemplate = template.Must(template.New("print").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Quote {{.Ref}}</title>
<style>
@page { size: A4 portrait; margin: 14mm }
* { box-sizing: border-box }
body { font: 10pt/1.4 system-ui, -apple-system, "Segoe UI", sans-serif; color: #111; margin: 0 auto; padding: 4mm; max-width: 190mm }
@media print { body { padding: 0; max-width: none } }
h1 { font-size: 18pt; margin: 0 0 2mm }
h2 { font-size: 11pt; margin: 6mm 0 2mm }
.meta { color: #444; margin: 0 0 6mm }
.draft { display: inline-block; border: 1px solid #b00; color: #b00; padding: 0 2mm; margin-left: 3mm; font-size: 10pt; vertical-align: middle }
table { width: 100%; border-collapse: collapse }
th, td { text-align: left; padding: 1.5mm 2mm; border-bottom: 1px solid #ccc; vertical-align: top }
th { border-bottom: 2px solid #111 }
.n { text-align: right; white-space: nowrap }
tr { break-inside: avoid }
.note { color: #555; font-size: 9pt }
.totals { width: 70mm; margin: 4mm 0 0 auto }
.totals td { border: 0; padding: 1mm 2mm }
.totals .grand td { border-top: 2px solid #111; font-weight: 700 }
.text { white-space: pre-wrap }
</style></head><body>
<h1>Quote {{.Ref}}{{if .Draft}}<span class="draft">Draft</span>{{end}}</h1>
<p class="meta">{{if .Business}}{{.Business}}<br>{{end}}{{if .Customer}}For {{.Customer}}<br>{{end}}{{if .SentOn}}Version {{.Version}}, sent {{.SentOn}}<br>{{end}}{{if .ValidUntil}}Valid until {{.ValidUntil}}{{end}}</p>
<table>
<thead><tr><th>Description</th><th class="n">Qty</th><th class="n">Price</th><th class="n">Total</th></tr></thead>
<tbody>
{{range .Lines}}<tr><td>{{.Description}}{{if .Note}} <span class="note">({{.Note}})</span>{{end}}</td><td class="n">{{.Qty}}{{if .Unit}} {{.Unit}}{{end}}</td><td class="n">{{.Price}}</td><td class="n">{{.Total}}</td></tr>
{{end}}</tbody></table>
<table class="totals"><tbody>
<tr><td>Subtotal</td><td class="n">{{.Subtotal}}</td></tr>
{{if .ShowTax}}<tr><td>{{.TaxLabel}}{{if .IncludesTax}} (included){{end}}</td><td class="n">{{.Tax}}</td></tr>
{{end}}<tr class="grand"><td>Total</td><td class="n">{{.Total}}</td></tr>
{{if .ShowDeposit}}<tr><td>Deposit due</td><td class="n">{{.Deposit}}</td></tr>
{{end}}</tbody></table>
{{if .Extras}}<h2>Optional extras (not included)</h2>
<table><tbody>
{{range .Extras}}<tr><td>{{.Description}}</td><td class="n">{{.Qty}}{{if .Unit}} {{.Unit}}{{end}}</td><td class="n">{{.Price}}</td><td class="n">{{.Total}}</td></tr>
{{end}}</tbody></table>
{{end}}{{if .Terms}}<h2>Terms</h2>
<div class="text">{{.Terms}}</div>
{{end}}{{if .Notice}}<h2>Cancellation</h2>
<div class="text">{{.Notice}}</div>
{{end}}{{if .Accepted}}<h2>Acceptance</h2>
<p>Accepted by {{.AcceptedBy}} on {{.AcceptedAt}}.</p>
{{if .EarlyText}}<p>Early start requested: {{.EarlyText}}</p>
{{end}}{{end}}</body></html>
`))

// renderPrint is the standalone A4 document of one quote version.
func renderPrint(v printView) (string, error) {
	var b bytes.Buffer
	if err := printTemplate.Execute(&b, v); err != nil {
		return "", err
	}
	return b.String(), nil
}

// servePrint is GET /admin/quotes/{id}/print[?version=n]: the latest sent
// version, or the draft marked as such when nothing is sent.
func servePrint(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	want := 0
	if raw := queryValue(r, "version"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return notFound()
		}
		want = n
	}
	s, err := loadSettings()
	if err != nil {
		return unavailable()
	}
	q, err := loadQuote(id)
	if err != nil {
		return unavailable()
	}
	if q == nil {
		return notFound()
	}
	v := q.Latest
	switch {
	case want > 0 && (v == nil || v.Version != want):
		if v, err = loadSentVersion(id, want); err != nil {
			return unavailable()
		}
	case want == 0 && v == nil:
		v = q.Draft
	}
	if v == nil {
		return notFound()
	}
	pv, err := buildPrintView(q, v, s)
	if err != nil {
		return failReply(http.StatusConflict, msgTooLarge)
	}
	pv.Business = siteTitle()
	body, err := renderPrint(pv)
	if err != nil {
		return unavailable()
	}
	return sdk.HTTPResponse{
		Status:  http.StatusOK,
		Headers: map[string]string{"Content-Type": "text/html; charset=utf-8", "Cache-Control": "no-store"},
		Body:    body,
	}
}
