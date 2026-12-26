package main

import (
	"encoding/json"
	"errors"
	"time"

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

// errNoRows is dbJSON's error for a query that returned nothing, e.g. an
// INSERT ... SELECT whose parent row does not exist.
var errNoRows = errors.New("query returned no rows")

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
		return errNoRows
	}
	cell := res.Rows[0][0]
	// jsonb may arrive as a JSON value or as a JSON string holding JSON.
	var s string
	if json.Unmarshal(cell, &s) == nil && len(s) > 0 && (s[0] == '[' || s[0] == '{') {
		cell = json.RawMessage(s)
	}
	return json.Unmarshal(cell, out)
}

// timeArg formats a time for a $n::timestamptz argument.
func timeArg(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// hostCode names a host error for a log line: its code, never its message
// (which may quote data).
func hostCode(err error) string {
	var he *sdk.HostError
	if errors.As(err, &he) {
		return he.Code
	}
	return "error"
}

// logWarn writes one warning. Callers pass a step name and a host error code,
// never an address, token or cookie value.
func logWarn(msg string) {
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": msg}, nil)
}
