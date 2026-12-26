package main

import (
	"encoding/json"

	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFunc("credit_statement", creditStatementFunc) }

// lastStatement is the statement of the last good settings read of this instance.
var lastStatement string

// creditStatementFunc is plugin_listings_credit_statement: the owner's
// statement and "FRN <n>", "" when the statement is unset. After a failed
// settings read (tried twice) it gives the last good text, "" when there is
// none. Plain text, never an error (a func that fails three times is paused).
func creditStatementFunc(args []json.RawMessage) (out string, err error) {
	defer func() {
		if recover() != nil {
			out, err = "", nil
		}
	}()
	s, ok := readSettingsRetry()
	if !ok {
		return lastStatement, nil
	}
	lastStatement = s.creditStatement()
	return lastStatement, nil
}

// creditStatement is the owner's statement with "FRN <n>" after it, "" when
// the statement is unset.
func (s settings) creditStatement() string {
	if s.CreditStatement == "" {
		return ""
	}
	if s.CreditFRN != "" {
		return s.CreditStatement + " FRN " + s.CreditFRN
	}
	return s.CreditStatement
}
