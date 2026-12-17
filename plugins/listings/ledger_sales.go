package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strconv"

	"hatamoto.dev/sdk"
)

const maxLedgerCSVRows = 5000

var ledgerCSVHead = []string{"id", "created_at", "paid_at", "plan", "status", "list_amount", "paid_amount", "currency",
	"credits_granted", "credits_used", "payment_intent"}

// ledgerSaleCols are the columns of one sale: a purchase row of lst_credits,
// with the credits its grant (and its add-on) gave, spent and had removed. No
// contributor, session or email is selected.
const ledgerSaleCols = `p.id, p.created_at, p.paid_at, p.plan_title, p.status, p.amount_minor, p.paid_minor, p.currency, p.delta AS credits,
  coalesce((SELECT -sum(s.delta) FROM lst_credits s WHERE s.reason IN ('entry', 'renew', 'feature')
    AND (s.grant_id = p.id OR s.grant_id IN (SELECT a.id FROM lst_credits a WHERE a.grant_id = p.id AND a.reason = 'addon'))), 0) AS used,
  coalesce((SELECT -sum(s.delta) FROM lst_credits s WHERE s.reason = 'removed'
    AND (s.grant_id = p.id OR s.grant_id IN (SELECT a.id FROM lst_credits a WHERE a.grant_id = p.id AND a.reason = 'addon'))), 0) AS removed`

// ledgerSalesSQL is one page of sales, newest first: $1 offset. The payment
// intent is not part of the list.
const ledgerSalesSQL = `SELECT jsonb_build_object(
 'rows', coalesce((SELECT jsonb_agg(jsonb_build_object('id', y.id, 'created_at', y.created_at, 'paid_at', y.paid_at, 'plan', y.plan_title,
    'status', y.status, 'amount_minor', y.amount_minor, 'paid_minor', y.paid_minor, 'currency', y.currency,
    'credits', y.credits, 'used', y.used, 'removed', y.removed) ORDER BY y.created_at DESC, y.id DESC)
  FROM (SELECT ` + ledgerSaleCols + ` FROM lst_credits p WHERE p.reason = 'purchase'
        ORDER BY p.created_at DESC, p.id DESC LIMIT 50 OFFSET $1::int) y), '[]'::jsonb),
 'total', (SELECT count(*) FROM lst_credits WHERE reason = 'purchase'))`

// serveLedgerSales is GET /admin/placements?kind=credits&page=, owner only
// (checked by the dispatcher): one page of sales. A sale holds no contributor
// id, no email and no payment intent (the CSV carries the intent for the
// owner's books).
func serveLedgerSales(r sdk.HTTPRequest) sdk.HTTPResponse {
	page, msg := pageArg(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var out struct {
		Rows  []map[string]any `json:"rows"`
		Total int              `json:"total"`
	}
	if err := dbJSON(ledgerSalesSQL, &out, (page-1)*perPage); err != nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"rows": out.Rows, "total": out.Total, "page": page, "per_page": perPage})
}

// csvLedgerSale is one sale of the accounting export.
type csvLedgerSale struct {
	ID            int64  `json:"id"`
	CreatedAt     string `json:"created_at"`
	PaidAt        string `json:"paid_at"`
	Plan          string `json:"plan"`
	Status        string `json:"status"`
	AmountMinor   int64  `json:"amount_minor"`
	PaidMinor     *int64 `json:"paid_minor"`
	Currency      string `json:"currency"`
	Credits       int    `json:"credits"`
	Used          int    `json:"used"`
	PaymentIntent string `json:"payment_intent"`
}

// ledgerCSVSQL: $1 only sales with a smaller id (0 = from the newest).
const ledgerCSVSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', y.id, 'created_at', y.created_at, 'paid_at', y.paid_at,
  'plan', y.plan_title, 'status', y.status, 'amount_minor', y.amount_minor, 'paid_minor', y.paid_minor, 'currency', y.currency,
  'credits', y.credits, 'used', y.used, 'payment_intent', y.payment_intent) ORDER BY y.id DESC), '[]'::jsonb)
FROM (SELECT ` + ledgerSaleCols + `, p.payment_intent FROM lst_credits p
      WHERE p.reason = 'purchase' AND ($1::bigint = 0 OR p.id < $1::bigint) ORDER BY p.id DESC LIMIT 500) y`

// ledgerCSV renders the BOM, the header and the rows. It reports false when
// the file would pass maxBytes.
func ledgerCSV(rows []csvLedgerSale, maxBytes int) (string, bool, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(ledgerCSVHead); err != nil {
		return "", false, err
	}
	for _, r := range rows {
		amount := r.AmountMinor
		rec := []string{
			strconv.FormatInt(r.ID, 10), utcText(r.CreatedAt), utcText(r.PaidAt), csvCell(r.Plan), csvCell(r.Status),
			minorText(&amount), minorText(r.PaidMinor), csvCell(r.Currency),
			strconv.Itoa(r.Credits), strconv.Itoa(r.Used), csvCell(r.PaymentIntent),
		}
		if err := w.Write(rec); err != nil {
			return "", false, err
		}
		w.Flush()
		if buf.Len() > maxBytes {
			return "", false, w.Error()
		}
	}
	w.Flush()
	return buf.String(), true, w.Error()
}

// serveLedgerCSV is GET /admin/placements.csv?kind=credits, owner only. A list
// that does not fit is refused with 413: a partial file would look complete.
func serveLedgerCSV(sdk.HTTPRequest) sdk.HTTPResponse {
	var rows []csvLedgerSale
	for len(rows) <= maxLedgerCSVRows {
		var after int64
		if len(rows) > 0 {
			after = rows[len(rows)-1].ID
		}
		var batch []csvLedgerSale
		if err := dbJSON(ledgerCSVSQL, &batch, after); err != nil {
			return unavailable()
		}
		rows = append(rows, batch...)
		if len(batch) < csvBatch {
			break
		}
	}
	if len(rows) > maxLedgerCSVRows {
		return ledgerCSVTooLarge()
	}
	body, fits, err := ledgerCSV(rows, maxCSVBytes)
	switch {
	case err != nil:
		return unavailable()
	case !fits:
		return ledgerCSVTooLarge()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="credit-sales-` + now().UTC().Format("2006-01-02") + `.csv"`,
		"Cache-Control":       "no-store",
	}}
}

func ledgerCSVTooLarge() sdk.HTTPResponse {
	return failReply(http.StatusRequestEntityTooLarge, "too many sales for one file")
}
