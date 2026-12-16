package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"sort"
	"time"

	"hatamoto.dev/sdk"
)

// giftAidCoversSQL is true when declaration x covers gift g: x's own gift o is
// paid (or refunded later) and g is o, an instalment of o's subscription
// before x ended, or (enduring) a gift of the same donor, by id or email
// snapshot, from 4 years before the declaration until it ended.
const giftAidCoversSQL = `EXISTS (SELECT 1 FROM gifts o WHERE o.id = x.gift_id AND o.status IN ('paid', 'refunded')
 AND (o.id = g.id
  OR (o.subscription_id IS NOT NULL AND o.subscription_id = g.subscription_id AND (x.ended_at IS NULL OR g.paid_at < x.ended_at))
  OR (x.scope = 'enduring'
   AND (x.donor_id = g.donor_id OR x.email_lc = (SELECT dn.email_lc FROM donors dn WHERE dn.id = g.donor_id))
   AND g.paid_at >= x.declared_at - interval '4 years' AND (x.ended_at IS NULL OR g.paid_at < x.ended_at))))`

// giftAidClaimable keeps the gifts a claim can include: paid, not refunded, in pounds.
const giftAidClaimable = `g.status = 'paid' AND g.refunded_minor = 0 AND g.currency = 'GBP' AND g.paid_at IS NOT NULL`

// giftAidCSVSQL returns up to 500 covered gifts with an id above $1, paid in
// [$2, $3) (NULL = open), with the identity of the declaration covering each: the gift's own first,
// then one on its subscription, then the newest.
const giftAidCSVSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', y.id, 'paid_at', y.paid_at, 'amount_minor', y.amount_minor,
  'first_name', y.first_name, 'last_name', y.last_name, 'house', y.house, 'postcode', y.postcode) ORDER BY y.id), '[]'::jsonb)
FROM (SELECT g.id, g.paid_at, g.amount_minor, x.first_name, x.last_name, x.house, x.postcode FROM gifts g
 CROSS JOIN LATERAL (SELECT x.* FROM giftaid_declarations x WHERE ` + giftAidCoversSQL + ` ORDER BY (x.gift_id = g.id) DESC, EXISTS (SELECT 1 FROM gifts s WHERE s.id = x.gift_id AND s.subscription_id = g.subscription_id) DESC, x.declared_at DESC, x.id DESC LIMIT 1) x
 WHERE ` + giftAidClaimable + ` AND g.id > $1::bigint
  AND ($2::timestamptz IS NULL OR g.paid_at >= $2::timestamptz) AND ($3::timestamptz IS NULL OR g.paid_at < $3::timestamptz)
 ORDER BY g.id LIMIT 500) y`

// giftAidClaimSQL sums the covered gifts paid since $1.
const giftAidClaimSQL = `SELECT jsonb_build_object('total', COALESCE(sum(g.amount_minor), 0)) FROM gifts g
 WHERE ` + giftAidClaimable + ` AND g.paid_at >= $1::timestamptz
 AND EXISTS (SELECT 1 FROM giftaid_declarations x WHERE ` + giftAidCoversSQL + `)`

// The HMRC schedule columns; Title, Aggregated donations and Sponsored event stay empty.
var giftAidCSVHead = []string{"Title", "First name", "Last name", "House name or number", "Postcode",
	"Aggregated donations", "Sponsored event", "Donation date (DD/MM/YY)", "Amount"}

type giftAidRow struct {
	ID          int64     `json:"id"`
	PaidAt      time.Time `json:"paid_at"`
	AmountMinor int64     `json:"amount_minor"`
	FirstName   string    `json:"first_name"`
	LastName    string    `json:"last_name"`
	House       string    `json:"house"`
	Postcode    string    `json:"postcode"`
}

// giftAidCSV renders the BOM, the header and the rows by date, cutting the
// text cells to the lengths of HMRC's schedule. It reports false when the file
// would pass maxBytes.
func giftAidCSV(rows []giftAidRow, maxBytes int) (string, bool, error) {
	sorted := append([]giftAidRow(nil), rows...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if !sorted[i].PaidAt.Equal(sorted[j].PaidAt) {
			return sorted[i].PaidAt.Before(sorted[j].PaidAt)
		}
		return sorted[i].ID < sorted[j].ID
	})
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(giftAidCSVHead); err != nil {
		return "", false, err
	}
	for _, g := range sorted {
		rec := []string{
			"", capCell(g.FirstName, 35), capCell(g.LastName, 35), capCell(g.House, 40),
			capCell(g.Postcode, 8), "", "", g.PaidAt.UTC().Format("02/01/06"), decimalAmount(g.AmountMinor, "GBP"),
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

// serveGiftAidCSV is GET /admin/giftaid.csv?from=&to= (owner only): the gifts
// paid in the range (to is inclusive) that a declaration covers. It answers
// with the switch off too, because earlier gifts still need claiming.
func serveGiftAidCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	from, okFrom := parseDay(queryValue(r, "from"))
	to, okTo := parseDay(queryValue(r, "to"))
	if !okFrom || !okTo {
		return failReply(http.StatusBadRequest, "dates are YYYY-MM-DD")
	}
	if d, ok := to.(time.Time); ok {
		to = d.AddDate(0, 0, 1).Format(time.RFC3339)
	}
	if d, ok := from.(time.Time); ok {
		from = d.Format(time.RFC3339)
	}
	var rows []giftAidRow
	for len(rows) <= maxCSVRows {
		var after int64
		if len(rows) > 0 {
			after = rows[len(rows)-1].ID
		}
		var batch []giftAidRow
		if err := dbJSON(giftAidCSVSQL, &batch, after, from, to); err != nil {
			logWarn("giftaid csv failed: " + hostCode(err))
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
	body, fits, err := giftAidCSV(rows, maxCSVBytes)
	switch {
	case err != nil:
		return unavailable()
	case !fits:
		return csvTooLarge()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="giftaid.csv"`,
		"Cache-Control":       "no-store",
	}}
}

// capCell escapes s for a spreadsheet, then cuts to n runes, so the quote
// csvCell may add never pushes the cell past the HMRC limit.
func capCell(s string, n int) string { return capRunes(csvCell(s), n) }
