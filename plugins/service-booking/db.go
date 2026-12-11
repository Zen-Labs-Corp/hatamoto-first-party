package main

import (
	"encoding/json"
	"errors"
	"strings"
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

// isFormTokenUsed reports whether err is a second hold with one form token.
func isFormTokenUsed(err error) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && he.Code == sdk.ErrInvalidArgument && strings.Contains(he.Message, "sbk_holds_form_token_key")
}

// isLostRace reports whether err is a lost booking race: the host maps every
// Postgres error to invalid_argument "database: <message>" (no SQLSTATE).
func isLostRace(err error) bool {
	var he *sdk.HostError
	if !errors.As(err, &he) || he.Code != sdk.ErrInvalidArgument {
		return false
	}
	for _, c := range []string{"sbk_cells_owner_cell", "sbk_bookings_all_cells", "sbk_blocks_all_cells",
		"sbk_time_off_all_cells", "sbk_holds_all_cells", "sbk_holds_token_hash_key", "sbk_bookings_ref_key"} {
		if strings.Contains(he.Message, c) {
			return true
		}
	}
	return false
}

// now is the clock; tests swap it.
var now = time.Now
