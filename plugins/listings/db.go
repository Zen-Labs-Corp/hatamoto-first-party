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

// errNoRows is the dbJSON error for a query that returned no row.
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

// hostCode reports whether err is a host error with the given code.
func hostCode(err error, code string) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && he.Code == code
}

func isNotFound(err error) bool { return hostCode(err, sdk.ErrNotFound) }

func isInvalid(err error) bool { return hostCode(err, sdk.ErrInvalidArgument) }

// kvGet reads one kv key into v. found is false when the key is unset.
func kvGet(key string, v any) (found bool, err error) {
	var res struct {
		Found bool            `json:"found"`
		Value json.RawMessage `json:"value"`
	}
	if err := callHost(sdk.FnKVGet, map[string]any{"key": key}, &res); err != nil {
		return false, err
	}
	if !res.Found {
		return false, nil
	}
	return true, json.Unmarshal(res.Value, v)
}

// kvSet stores v under key.
func kvSet(key string, v any) error {
	return callHost(sdk.FnKVSet, map[string]any{"key": key, "value": v}, nil)
}

// kvSetTTL stores v under key for ttl seconds.
func kvSetTTL(key string, v any, ttl int) error {
	return callHost(sdk.FnKVSet, map[string]any{"key": key, "value": v, "ttl_seconds": ttl}, nil)
}

// now is the clock; tests swap it.
var now = time.Now
