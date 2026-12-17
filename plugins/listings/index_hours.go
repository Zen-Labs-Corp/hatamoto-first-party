package main

import (
	"regexp"
	"strings"
)

const maxHoursRows = 14

// dayKeys are the short day names the hours attribute is written with, Monday first.
var dayKeys = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

// dayKey maps an exact short key ("mon") or an exact full name ("Monday") to the short key.
// Strict on purpose: "Mon" or "mo" are not taken (the grid would not hand them back unchanged).
func dayKey(s string) (string, bool) {
	for i := range dayKeys {
		if s == dayKeys[i] || s == dayNames[i] {
			return dayKeys[i], true
		}
	}
	return "", false
}

var (
	dayNames = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}
	opensRe  = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	closesRe = regexp.MustCompile(`^(([01]\d|2[0-3]):[0-5]\d|24:00)$`)
)

// hoursRows turns the hours attribute (an array of {day|days, opens, closes,
// closed}) into the rows kept for structured data. Anything that does not fit
// is dropped; a value that is not an array gives nil. Pure: no host call.
func hoursRows(v any) []hoursRow {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	if len(list) > maxHoursRows {
		list = list[:maxHoursRows]
	}
	var out []hoursRow
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok || m["closed"] == true {
			continue
		}
		opens, _ := m["opens"].(string)
		closes, _ := m["closes"].(string)
		days := rowDays(m)
		if len(days) == 0 || !opensRe.MatchString(opens) || !closesRe.MatchString(closes) {
			continue
		}
		out = append(out, hoursRow{Days: days, Opens: opens, Closes: closes})
	}
	return out
}

// rowDays reads `day` (string) or `days` (array of strings) and returns the
// canonical, deduplicated day names in week order.
func rowDays(m map[string]any) []string {
	var raw []string
	if s, ok := m["day"].(string); ok {
		raw = append(raw, s)
	}
	if l, ok := m["days"].([]any); ok {
		for _, x := range l {
			if s, ok := x.(string); ok {
				raw = append(raw, s)
			}
		}
	}
	var seen [7]bool
	for _, s := range raw {
		if i := dayIndex(s); i >= 0 {
			seen[i] = true
		}
	}
	var out []string
	for i, on := range seen {
		if on {
			out = append(out, dayNames[i])
		}
	}
	return out
}

// dayIndex accepts a full day name or a prefix of it of two letters or more
// ("mo", "mon", "Tues"), in any case.
func dayIndex(s string) int {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) < 2 {
		return -1
	}
	for i, n := range dayNames {
		if strings.HasPrefix(strings.ToLower(n), s) {
			return i
		}
	}
	return -1
}
