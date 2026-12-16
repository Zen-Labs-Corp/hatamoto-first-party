package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strconv"

	"hatamoto.dev/sdk"
)

const maxPlacementCSVRows = 5000

var placementsCSVHead = []string{"id", "entry", "entity_id", "plan", "scope_id", "slot", "status", "comp", "starts_at", "ends_at",
	"amount", "currency", "payment_intent", "refund_id", "created_at"}

// csvPlacement is one placement row of the accounting export. It holds no
// address and no contributor id.
type csvPlacement struct {
	ID            int64  `json:"id"`
	Entry         string `json:"entry"`
	EntityID      string `json:"entity_id"`
	Plan          string `json:"plan"`
	ScopeID       string `json:"scope_id"`
	Slot          int    `json:"slot"`
	Status        string `json:"status"`
	Comp          bool   `json:"comp"`
	StartsAt      string `json:"starts_at"`
	EndsAt        string `json:"ends_at"`
	AmountMinor   int64  `json:"amount_minor"`
	Currency      string `json:"currency"`
	PaymentIntent string `json:"payment_intent"`
	RefundID      string `json:"refund_id"`
	CreatedAt     string `json:"created_at"`
}

// placementsCSVSQL: $1 only rows with a smaller id (0 = from the newest).
const placementsCSVSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', y.id, 'entry', y.entry, 'entity_id', y.entity_id,
  'plan', y.plan_title, 'scope_id', y.scope_id, 'slot', y.slot, 'status', y.status, 'comp', y.comp,
  'starts_at', y.starts_at, 'ends_at', y.ends_at, 'amount_minor', y.amount_minor,
  'currency', y.currency, 'payment_intent', y.payment_intent, 'refund_id', y.refund_id, 'created_at', y.created_at) ORDER BY y.id DESC), '[]'::jsonb)
FROM (SELECT x.*, p.title AS plan_title, coalesce(e.name, x.entity_id) AS entry FROM lst_placements x
      JOIN lst_plans p ON p.id = x.plan_id LEFT JOIN lst_entries e ON e.entity_id = x.entity_id
      WHERE ($1::bigint = 0 OR x.id < $1::bigint) ORDER BY x.id DESC LIMIT 500) y`

// placementsCSV renders the BOM, the header and the rows. It reports false
// when the file would pass maxBytes.
func placementsCSV(rows []csvPlacement, maxBytes int) (string, bool, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(placementsCSVHead); err != nil {
		return "", false, err
	}
	for _, r := range rows {
		amount := r.AmountMinor
		rec := []string{
			strconv.FormatInt(r.ID, 10), csvCell(r.Entry), csvCell(r.EntityID), csvCell(r.Plan), csvCell(r.ScopeID),
			strconv.Itoa(r.Slot), csvCell(r.Status), strconv.FormatBool(r.Comp), utcText(r.StartsAt), utcText(r.EndsAt),
			minorText(&amount), csvCell(r.Currency), csvCell(r.PaymentIntent), csvCell(r.RefundID), utcText(r.CreatedAt),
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

// servePlacementsCSV is GET /admin/placements.csv, owner only (checked by the
// dispatcher). A list that does not fit is refused with 413: a partial file
// would look complete.
func servePlacementsCSV(sdk.HTTPRequest) sdk.HTTPResponse {
	var rows []csvPlacement
	for len(rows) <= maxPlacementCSVRows {
		var after int64
		if len(rows) > 0 {
			after = rows[len(rows)-1].ID
		}
		var batch []csvPlacement
		if err := dbJSON(placementsCSVSQL, &batch, after); err != nil {
			return unavailable()
		}
		rows = append(rows, batch...)
		if len(batch) < csvBatch {
			break
		}
	}
	if len(rows) > maxPlacementCSVRows {
		return placementsCSVTooLarge()
	}
	body, fits, err := placementsCSV(rows, maxCSVBytes)
	switch {
	case err != nil:
		return unavailable()
	case !fits:
		return placementsCSVTooLarge()
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="placements-` + now().UTC().Format("2006-01-02") + `.csv"`,
		"Cache-Control":       "no-store",
	}}
}

func placementsCSVTooLarge() sdk.HTTPResponse {
	return failReply(http.StatusRequestEntityTooLarge, "too many placements for one file")
}
