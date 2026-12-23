package main

import (
	"bytes"
	"encoding/csv"
	"strconv"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
	"hatamoto.dev/sdk"
)

// reportFor answers the report of the requested range in the site time zone, or the
// reply that refuses.
func reportFor(r sdk.HTTPRequest) (report, *sdk.HTTPResponse) {
	fail := func(resp sdk.HTTPResponse) (report, *sdk.HTTPResponse) { return report{}, &resp }
	f, err := readFlow()
	if err != nil {
		logStep("report settings", err)
		return fail(unavailable())
	}
	tz, fallback := siteZone()
	today, fb, err := siteToday(tz, now())
	if err != nil {
		logStep("report today", err)
		return fail(unavailable())
	}
	if fb {
		tz, fallback = "UTC", true
	}
	rg, why := parseRange(map[string]string{"from": firstQuery(r, "from"), "to": firstQuery(r, "to")}, today)
	if why != "" {
		return fail(failReply(400, why))
	}
	rep, err := buildReport(rg, tz, fallback, f.Currency, now())
	if err != nil {
		logStep("report", err)
		return fail(unavailable())
	}
	return rep, nil
}

// serveReports answers GET /admin/reports?from&to (owner): the figures of the range
// in the site time zone. A report names its zone, and says so when it fell back to UTC.
func serveReports(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	rep, refusal := reportFor(r)
	if refusal != nil {
		return *refusal
	}
	return jsonReply(200, struct {
		OK bool `json:"ok"`
		report
	}{true, rep})
}

var reportsCSVHeader = []string{"date", "orders", "sales", "discounts", "refunds", "net"}

// reportsCSV is one row per day of the range and a total row. Amounts are decimals
// of the shop currency.
func reportsCSV(rep report) (string, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(reportsCSVHeader); err != nil {
		return "", err
	}
	money := func(c int64) string { return cartmath.Decimal(c, rep.Currency) }
	for _, d := range rep.Days {
		if err := w.Write([]string{csvCell(d.Key), strconv.FormatInt(d.Orders, 10), money(d.Sales), money(d.Discounts), money(d.Refunds), money(d.Sales - d.Refunds)}); err != nil {
			return "", err
		}
	}
	if err := w.Write([]string{"total", strconv.FormatInt(rep.Orders, 10), money(rep.Sales), money(rep.Discounts), money(rep.Refunds.Amount), money(rep.Net)}); err != nil {
		return "", err
	}
	w.Flush()
	return buf.String(), w.Error()
}

// serveReportsCSV answers GET /admin/reports.csv (owner) as a file the download bridge can save.
func serveReportsCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	rep, refusal := reportFor(r)
	if refusal != nil {
		return *refusal
	}
	body, err := reportsCSV(rep)
	if err != nil {
		logStep("report csv", err)
		return unavailable()
	}
	return csvAnswer("reports-"+rep.From+"-"+rep.To+".csv", body, "Too much for one file: narrow the range.")
}
