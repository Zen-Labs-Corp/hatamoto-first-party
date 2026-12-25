package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strconv"

	"hatamoto.dev/sdk"
)

var deliveryCSVHead = []string{"name", "method", "state", "reason", "address_name", "line1", "line2", "city", "region", "postcode", "country", "paid_through"}

// serveDeliveriesCSV answers GET /admin/members.csv?view=deliveries&run=<id>:
// the packing list of one run, from the items' address snapshots. It has no
// email and no amount.
func serveDeliveriesCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, err := strconv.ParseInt(first(r.Query["run"]), 10, 64)
	if err != nil || id < 1 {
		return badRequest("bad run")
	}
	run, err := runByID(id)
	if err != nil {
		return deliveryFail("csv run", err)
	}
	// The list is capped, and a packing list that silently drops boxes is worse
	// than none: past the cap the export is refused.
	counts, err := runCountsOf(id)
	if err != nil {
		return deliveryFail("csv counts", err)
	}
	if counts.Total > runItemsLimit {
		return failReply(http.StatusRequestEntityTooLarge, "This run has "+strconv.Itoa(counts.Total)+" items; the packing list holds at most "+
			strconv.Itoa(runItemsLimit)+". Split the run (a run per tier and date) or work it from the tab.")
	}
	items, err := runItems(id)
	if err != nil {
		return deliveryFail("csv items", err)
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(deliveryCSVHead)
	for _, it := range items {
		paid := ""
		if it.PaidThrough != nil {
			paid = it.PaidThrough.UTC().Format(runDateLayout)
		}
		_ = w.Write([]string{csvCell(it.Name), it.Method, it.State, it.Reason, csvCell(it.NameTo), csvCell(it.Line1), csvCell(it.Line2),
			csvCell(it.City), csvCell(it.Region), csvCell(it.Postcode), csvCell(it.Country), paid})
	}
	w.Flush()
	if buf.Len() > csvMaxBytes {
		return failReply(http.StatusRequestEntityTooLarge, "export too large")
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: buf.String(), Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="packing-` + run.Date + `.csv"`,
		"Cache-Control":       "no-store",
	}}
}
