package main

import (
	"encoding/json"

	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFunc("credit_statement", creditStatementFunc) }

// creditStatementFunc is plugin_listings_credit_statement: the owner's
// statement and "FRN <n>", "" when the statement is unset. Plain text, never
// an error (a func that fails three times is paused).
func creditStatementFunc(args []json.RawMessage) (out string, err error) {
	defer func() {
		if recover() != nil {
			out, err = "", nil
		}
	}()
	s, ok := readSettings()
	if !ok || s.CreditStatement == "" {
		return "", nil
	}
	out = s.CreditStatement
	if s.CreditFRN != "" {
		out += " FRN " + s.CreditFRN
	}
	return out, nil
}
