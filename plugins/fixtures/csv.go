package main

import (
	"encoding/csv"
	"errors"
	"io"
	"strings"
)

const maxCSVRows = 2000

// parseCSV reads a comma or semicolon separated file. The separator is the
// commoner of the two on the header line (spreadsheet exports in many locales
// use a semicolon). lines[i] is the file line row i starts on, header = line 1
// when the file has no leading blank lines. A UTF-8 BOM is dropped. Rows may
// hold any number of cells; blank lines are skipped.
func parseCSV(text string) (header []string, rows [][]string, lines []int, err error) {
	text = strings.TrimPrefix(text, "\ufeff")
	firstLine, _, _ := strings.Cut(text, "\n")
	r := csv.NewReader(strings.NewReader(text))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	if strings.Count(firstLine, ";") > strings.Count(firstLine, ",") {
		r.Comma = ';'
	}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, nil, errors.New("The file is not a valid CSV.")
		}
		line, _ := r.FieldPos(0)
		if header == nil {
			header = rec
			continue
		}
		if len(rows) >= maxCSVRows {
			return nil, nil, nil, errors.New("At most 2000 rows.")
		}
		rows = append(rows, rec)
		lines = append(lines, line)
	}
	if header == nil {
		return nil, nil, nil, errors.New("The file is empty.")
	}
	return header, rows, lines, nil
}

// normHeader makes a header comparable: lower case, no BOM or edge space,
// spaces and hyphens turned into underscores.
func normHeader(s string) string {
	s = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(s, "\ufeff")))
	return strings.NewReplacer(" ", "_", "-", "_").Replace(s)
}
