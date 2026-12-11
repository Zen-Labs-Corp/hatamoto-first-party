package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

var vouchersCSVHead = []string{"code", "status", "currency", "amount", "balance", "service", "buyer_name", "buyer_email",
	"to_name", "to_email", "send_on", "expires_on", "created_at"}

// csvVoucher is one row of the export: never the secret, never the message.
type csvVoucher struct {
	ID         int64  `json:"id"`
	Code       string `json:"code"`
	Status     string `json:"status"`
	Currency   string `json:"currency"`
	Amount     int64  `json:"amount"`
	Balance    int64  `json:"balance"`
	Service    string `json:"service"`
	BuyerName  string `json:"buyer_name"`
	BuyerEmail string `json:"buyer_email"`
	ToName     string `json:"to_name"`
	ToEmail    string `json:"to_email"`
	SendOn     string `json:"send_on"`
	ExpiresOn  string `json:"expires_on"`
	CreatedAt  string `json:"created_at"`
}

// vouchersCSV renders the BOM, the header and the rows. It reports false when
// the file would pass maxBytes. Text cells go through csvCell; money is written
// with the voucher's currency exponent.
func vouchersCSV(rows []csvVoucher, maxBytes int) (string, bool, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(vouchersCSVHead); err != nil {
		return "", false, err
	}
	for _, r := range rows {
		created := r.CreatedAt
		if t, err := time.Parse(time.RFC3339, r.CreatedAt); err == nil {
			created = t.UTC().Format(time.RFC3339)
		}
		rec := []string{
			csvCell(r.Code), csvCell(r.Status), csvCell(r.Currency),
			decimalAmount(r.Amount, r.Currency), decimalAmount(r.Balance, r.Currency),
			csvCell(r.Service), csvCell(r.BuyerName), csvCell(r.BuyerEmail), csvCell(r.ToName), csvCell(r.ToEmail),
			r.SendOn, r.ExpiresOn, created,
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

// vouchersCSVSQL answers the next batch of vouchers after id $1.
const vouchersCSVSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'code', x.code, 'status', x.status, 'currency', x.currency,
  'amount', x.amount_cents, 'balance', x.balance_cents, 'service', x.service_name, 'buyer_name', x.buyer_name,
  'buyer_email', x.buyer_email, 'to_name', x.to_name, 'to_email', x.to_email, 'send_on', x.send_on, 'expires_on', x.expires_on,
  'created_at', x.created_at) ORDER BY x.id), '[]'::jsonb)
FROM (SELECT * FROM sbk_vouchers WHERE id > $1::bigint ORDER BY id LIMIT 500) x`

// serveVouchersCSV is GET /admin/exports/vouchers.csv (owner), shown by the
// page as a copyable address. A list that does not fit is refused with 413.
func serveVouchersCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	var rows []csvVoucher
	for len(rows) <= maxCSVRows {
		var after int64
		if len(rows) > 0 {
			after = rows[len(rows)-1].ID
		}
		var batch []csvVoucher
		if err := dbJSON(vouchersCSVSQL, &batch, after); err != nil {
			return unavailable()
		}
		rows = append(rows, batch...)
		if len(batch) < csvBatch {
			break
		}
	}
	if len(rows) > maxCSVRows {
		return csvTooLarge()
	}
	body, fits, err := vouchersCSV(rows, maxCSVBytes)
	switch {
	case err != nil:
		return unavailable()
	case !fits:
		return csvTooLarge()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="vouchers-` + now().In(loadSettings().Loc).Format(dateLayout) + `.csv"`,
		"Cache-Control":       "no-store",
	}}
}
