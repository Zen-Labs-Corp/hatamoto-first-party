package main

import (
	"bytes"
	"encoding/csv"
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	// maxCSVBytes keeps the file well under the 1 MiB answer cap of a plugin
	// call, leaving room for the JSON escaping of the body.
	maxCSVBytes = 700 << 10
	maxCSVRows  = 10000
	csvBatch    = 500
	csvBOM      = "\xEF\xBB\xBF"
)

// csvCell neutralises a text cell a spreadsheet would run as a formula: one
// that starts with = + - @ or a tab, carriage return or line feed gets a
// leading quote (a phone number's leading + is exported as '+34...). Money and
// counts are written as they are.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r\n", rune(s[0])) {
		return "'" + s
	}
	return s
}

// renderCSV writes the BOM, the header and the rows. It reports false when the
// file would pass maxBytes. Text cells must already have gone through csvCell.
func renderCSV(head []string, rows [][]string, maxBytes int) (string, bool, error) {
	var buf bytes.Buffer
	buf.WriteString(csvBOM)
	w := csv.NewWriter(&buf)
	if err := w.Write(head); err != nil {
		return "", false, err
	}
	for _, rec := range rows {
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

// csvFetch reads rows in keyset batches: sql takes the fixed args and, as the
// last one, the id to read after. tooMany is true past maxCSVRows.
func csvFetch[T any](sql string, idOf func(T) int64, args ...any) (rows []T, tooMany bool, err error) {
	for len(rows) <= maxCSVRows {
		var after int64
		if len(rows) > 0 {
			after = idOf(rows[len(rows)-1])
		}
		var batch []T
		if err := dbJSON(sql, &batch, append(args[:len(args):len(args)], after)...); err != nil {
			return nil, false, err
		}
		rows = append(rows, batch...)
		if len(batch) < csvBatch {
			break
		}
	}
	return rows, len(rows) > maxCSVRows, nil
}

// csvTooLarge is the answer for a list that does not fit: core passes no
// custom header, so a cut file would look complete.
func csvTooLarge() sdk.HTTPResponse {
	return failReply(http.StatusRequestEntityTooLarge, "too many rows for one file: narrow the dates")
}

// csvReply is a finished file.
func csvReply(name, body string) sdk.HTTPResponse {
	return sdk.HTTPResponse{Status: http.StatusOK, Body: body, Headers: map[string]string{
		"Content-Type":        "text/csv; charset=utf-8",
		"Content-Disposition": `attachment; filename="` + name + `"`,
		"Cache-Control":       "no-store",
	}}
}
