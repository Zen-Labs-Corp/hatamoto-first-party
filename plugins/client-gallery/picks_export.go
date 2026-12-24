package main

import (
	"bytes"
	"encoding/csv"
	"strings"
)

// pickRow is one picked file as the owner sees it.
type pickRow struct {
	Name string `json:"name"`
	Set  string `json:"set"`
	Note string `json:"note"`
}

// baseName drops the last extension: "B.v2.CR3" is "B.v2", "C" stays "C" and
// ".x" stays ".x".
func baseName(name string) string {
	if i := strings.LastIndex(name, "."); i > 0 {
		return name[:i]
	}
	return name
}

// filterText joins the base names with " OR ", in list order, each once. It is
// the text filter of catalogue tools that match a file name.
func filterText(rows []pickRow) string {
	seen := map[string]bool{}
	var names []string
	for _, r := range rows {
		n := baseName(r.Name)
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	return strings.Join(names, " OR ")
}

// namesText is one full file name per line.
func namesText(rows []pickRow) string {
	names := make([]string, len(rows))
	for i, r := range rows {
		names[i] = r.Name
	}
	return strings.Join(names, "\n")
}

// csvCell guards a cell against spreadsheet formulas: a cell that starts with
// = + - @ TAB or CR gets a leading apostrophe.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// picksCSV is the list as CSV: a header row "file,set,note" and one row per pick.
func picksCSV(rows []pickRow) string {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"file", "set", "note"})
	for _, r := range rows {
		_ = w.Write([]string{csvCell(r.Name), csvCell(r.Set), csvCell(r.Note)})
	}
	w.Flush()
	return b.String()
}
