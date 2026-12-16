package main

import (
	"encoding/json"
	"errors"
	"strings"

	"hatamoto.dev/sdk"
)

// Every statement is one call: the host's SQL guard takes a single statement.

// dbExec runs one statement that changes rows.
func dbExec(sql string, args ...any) error {
	return callHost(sdk.FnDBExec, map[string]any{"sql": sql, "args": args}, nil)
}

// dbExecN runs one statement that changes rows and returns how many it changed.
func dbExecN(sql string, args ...any) (int64, error) {
	var res struct {
		RowsAffected int64 `json:"rows_affected"`
	}
	err := callHost(sdk.FnDBExec, map[string]any{"sql": sql, "args": args}, &res)
	return res.RowsAffected, err
}

// dbJSON runs a query that returns a single jsonb (or json) cell and decodes
// it into out. Selecting one document keeps column typing out of the guest.
func dbJSON(sql string, out any, args ...any) error {
	var res struct {
		Rows [][]json.RawMessage `json:"rows"`
	}
	if err := callHost(sdk.FnDBQuery, map[string]any{"sql": sql, "args": args}, &res); err != nil {
		return err
	}
	if len(res.Rows) == 0 || len(res.Rows[0]) == 0 {
		return errors.New("query returned no rows")
	}
	cell := res.Rows[0][0]
	// jsonb may arrive as a JSON value or as a JSON string holding JSON.
	var s string
	if json.Unmarshal(cell, &s) == nil && len(s) > 0 && (s[0] == '[' || s[0] == '{') {
		cell = json.RawMessage(s)
	}
	return json.Unmarshal(cell, out)
}

// logStep writes one warn line: the step and the host error code only, never
// the error text, which may quote data.
func logStep(step string, err error) {
	code := "error"
	var he *sdk.HostError
	if errors.As(err, &he) {
		code = he.Code
	}
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "table-booking " + step + " failed: " + code}, nil)
}

// isLostRace reports whether err is a lost hold race: the host maps every
// Postgres error to invalid_argument "database: <message>" (no SQLSTATE), so
// the named constraints are matched in the text.
func isLostRace(err error) bool {
	var he *sdk.HostError
	if !errors.As(err, &he) || he.Code != sdk.ErrInvalidArgument {
		return false
	}
	// A deadlock between two holds that lock the same rows in another order is
	// a lost race too: one of them is aborted, the retry takes the next table.
	for _, c := range []string{"tb_holds_taken_chk", "tb_bookings_taken_chk", "tb_slot_counts_nonneg_chk", "tb_gift_cards_balance_chk", "tb_gift_ledger_booking_once", "deadlock detected"} {
		if strings.Contains(he.Message, c) {
			return true
		}
	}
	return false
}
