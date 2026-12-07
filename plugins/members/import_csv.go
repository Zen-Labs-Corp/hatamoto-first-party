package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strconv"

	"hatamoto.dev/sdk"
)

// dryRunCSVHead is the header of GET /admin/import/dry-run.csv.
var dryRunCSVHead = []string{"line", "email", "outcome", "tier", "stripe_status", "check"}

const (
	dryRunPartRows = 10000 // rows of one part, so a part stays under csvMaxBytes
	dryRunMaxPart  = 20    // 100,000 rows at most per run
	dryRunPage     = 500   // rows per db call (the host caps a result at 1000 rows and 1 MiB)
)

const (
	sqlRunStateOnly = `SELECT coalesce(jsonb_agg(jsonb_build_object('state', state)), '[]'::jsonb) FROM import_runs WHERE id = $1::text`

	// The row just before a part: the cursor the part starts after.
	sqlDryRunSkip = `SELECT coalesce(jsonb_agg(jsonb_build_object('c', chunk, 'l', line)), '[]'::jsonb) FROM (SELECT chunk, line FROM import_rows ` +
		`WHERE run_id = $1::text ORDER BY chunk, line OFFSET $2::int LIMIT 1) x`

	sqlDryRunPage = `SELECT coalesce(jsonb_agg(jsonb_build_object('c', chunk, 'l', line, 'e', email, 'o', outcome, 't', coalesce(tier_slug, ''), ` +
		`'s', coalesce(plan_status, ''), 'k', check_reason) ORDER BY chunk, line), '[]'::jsonb) FROM (SELECT * FROM import_rows ` +
		`WHERE run_id = $1::text AND (chunk, line) > ($2::int, $3::int) ORDER BY chunk, line LIMIT $4::int) x`

	sqlRuns = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', id, 'file', file_name, 'preset', preset, 'state', state, 'rows', rows_staged, ` +
		`'counts', counts, 'created_at', created_at) ORDER BY created_at DESC), '[]'::jsonb) FROM (SELECT * FROM import_runs ORDER BY created_at DESC LIMIT 20) x`
)

// outcomeLabels are the words of the dry-run CSV, one per outcome.
var outcomeLabels = map[string]string{
	"free":                "free",
	"paid_found":          "paid (found)",
	"paid_missing":        "paid (not found: imported as free)",
	"paid_unchecked":      "paid (not checked: imported as free)",
	"comp":                "comp",
	"unsubscribed":        "unsubscribed or bounced",
	"duplicate":           "duplicate (merged)",
	"existing":            "already a member (merged)",
	"existing_paid_found": "already a member (paid plan added)",
	"invalid":             "invalid address",
}

type dryRunLine struct {
	Chunk   int    `json:"c"`
	Line    int    `json:"l"`
	Email   string `json:"e"`
	Outcome string `json:"o"`
	Tier    string `json:"t"`
	Status  string `json:"s"`
	Check   string `json:"k"`
}

func (l dryRunLine) record() []string {
	label, ok := outcomeLabels[l.Outcome]
	if !ok {
		label = l.Outcome
	}
	return []string{strconv.Itoa(l.Line), csvCell(l.Email), csvCell(label), csvCell(l.Tier), csvCell(l.Status), csvCell(l.Check)}
}

// serveDryRunCSV answers GET /admin/import/dry-run.csv?run=&part=: every staged
// row of a checked run with what the import will do with it, in file order,
// 10,000 rows per part. A part over csvMaxBytes is refused, never cut.
func serveDryRunCSV(r sdk.HTTPRequest) sdk.HTTPResponse {
	run := first(r.Query["run"])
	if !runIDRe.MatchString(run) {
		return badRequest("bad run")
	}
	part := 1
	if p := first(r.Query["part"]); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > dryRunMaxPart {
			return badRequest("bad part")
		}
		part = n
	}
	var runs []struct {
		State string `json:"state"`
	}
	if err := dbJSON(sqlRunStateOnly, &runs, run); err != nil {
		logWarn("dry run csv: " + hostCode(err))
		return unavailable()
	}
	if len(runs) != 1 {
		return failReply(http.StatusNotFound, "not found")
	}
	if runs[0].State != "checked" {
		return failReply(http.StatusConflict, "run not checked")
	}

	// Start after the row before the part.
	cursorChunk, cursorLine := -1, -1
	if part > 1 {
		var at []struct {
			Chunk int `json:"c"`
			Line  int `json:"l"`
		}
		if err := dbJSON(sqlDryRunSkip, &at, run, (part-1)*dryRunPartRows-1); err != nil {
			logWarn("dry run csv: " + hostCode(err))
			return unavailable()
		}
		if len(at) == 0 {
			return failReply(http.StatusNotFound, "no such part")
		}
		cursorChunk, cursorLine = at[0].Chunk, at[0].Line
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(dryRunCSVHead)
	for written := 0; written < dryRunPartRows; {
		var rows []dryRunLine
		if err := dbJSON(sqlDryRunPage, &rows, run, cursorChunk, cursorLine, min(dryRunPage, dryRunPartRows-written)); err != nil {
			logWarn("dry run csv: " + hostCode(err))
			return unavailable()
		}
		for _, l := range rows {
			_ = w.Write(l.record())
			cursorChunk, cursorLine = l.Chunk, l.Line
		}
		written += len(rows)
		w.Flush()
		if buf.Len() > csvMaxBytes {
			return failReply(http.StatusRequestEntityTooLarge, "part too large")
		}
		if len(rows) < dryRunPage {
			break
		}
	}
	return sdk.HTTPResponse{Status: http.StatusOK, Body: buf.String(), Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="dry-run-` + run[:8] + `-` + strconv.Itoa(part) + `.csv"`,
		"Cache-Control":       "no-store",
	}}
}

// serveRuns answers GET /admin/import/runs: the last 20 runs, no address in
// them, and the import settings the page shows.
func serveRuns(sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := loadSettings()
	if err != nil {
		logWarn("import runs settings: " + hostCode(err))
		return unavailable()
	}
	var runs []map[string]any
	if err := dbJSON(sqlRuns, &runs); err != nil {
		logWarn("import runs: " + hostCode(err))
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "runs": runs, "stripe_ready": s.stripeReady(),
		"reconcile_mode": s.reconcileMode(), "default_tier": s.defaultTier()})
}
