package main

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// Import presets. A preset reads a known column layout; generic reads the
// columns the owner mapped. Labels in the UI are "Platform S" and "Platform G".
const (
	presetS       = "platform-s"
	presetG       = "platform-g"
	presetGeneric = "generic"
)

// Limits that match the import_rows column checks (migration 004).
const (
	maxImportEmail = 254
	maxImportName  = 200
	maxImportNote  = 2000
	maxImportTier  = 200
)

// importRecord is one file row after mapping. Only these fields are staged:
// the raw line and any unmapped column are dropped.
type importRecord struct {
	Line           int
	Email          string // normalised when Valid, else the trimmed raw value
	Valid          bool
	Name, Note     string
	Kind           string // free, paid or comp
	Suppress       string // "", unsubscribe or bounce
	TierHint       string
	StripeCustomer string
	CompUntil      *time.Time
	Labels         []labelEntry
	Reason         string // why the row needs a look, shown in the dry-run CSV
}

// mapping names, for the generic preset, the header that holds each field.
type mapping map[string]string

var importFields = []string{"email", "name", "note", "status", "stripe_customer_id", "comp_until", "labels", "tier"}

var errNoEmailColumn = errors.New("map the email column")

// normHeader makes a header comparable: no BOM, no space, lower case.
func normHeader(s string) string {
	return strings.ToLower(strings.TrimSpace(strings.TrimPrefix(s, "\ufeff")))
}

// detectPreset names the preset whose columns the header has.
func detectPreset(header []string) string {
	has := map[string]bool{}
	for _, h := range header {
		has[normHeader(h)] = true
	}
	all := func(names ...string) bool {
		for _, n := range names {
			if !has[n] {
				return false
			}
		}
		return true
	}
	switch {
	case all("email", "subscribed_to_emails", "complimentary_plan", "stripe_customer_id"):
		return presetG
	case all("email", "active_subscription", "email_disabled"):
		return presetS
	}
	return presetGeneric
}

// mapRows turns file rows into records. firstLine is the file line of rows[0]
// (the header is line 1, so the first data row is 2). m is read only for the
// generic preset.
func mapRows(preset string, m mapping, header []string, rows [][]string, firstLine int) ([]importRecord, error) {
	var cols map[string]int // field -> column index
	switch preset {
	case presetS:
		cols = presetColumns(header, map[string]string{"email": "email", "status": "active_subscription", "tier": "plan",
			"comp_until": "expiry", "suppress": "email_disabled"})
	case presetG:
		cols = presetColumns(header, map[string]string{"email": "email", "name": "name", "note": "note", "suppress": "subscribed_to_emails",
			"comp": "complimentary_plan", "stripe_customer_id": "stripe_customer_id", "deleted": "deleted_at", "labels": "labels", "tier": "tiers"})
	case presetGeneric:
		var err error
		if cols, err = genericColumns(header, m); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("unknown preset")
	}
	if _, ok := cols["email"]; !ok {
		return nil, errNoEmailColumn
	}
	out := make([]importRecord, 0, len(rows))
	for i, row := range rows {
		cell := func(field string) string {
			if c, ok := cols[field]; ok && c < len(row) {
				return strings.TrimSpace(row[c])
			}
			return ""
		}
		rec := importRecord{Line: firstLine + i, Kind: "free"}
		rec.Email, rec.Valid = normEmail(cell("email"))
		if !rec.Valid {
			rec.Email = truncRunes(cell("email"), maxImportEmail)
			rec.Reason = "invalid address"
		}
		rec.Name = truncRunes(oneLine(cell("name")), maxImportName)
		rec.Note = truncRunes(cell("note"), maxImportNote)
		rec.StripeCustomer = truncRunes(cell("stripe_customer_id"), 255)
		rec.TierHint = truncRunes(oneLine(cell("tier")), maxImportTier)
		rec.Labels, rec.Reason = mapLabels(cell("labels"), rec.Reason)
		switch preset {
		case presetS:
			mapPlatformS(&rec, cell)
		case presetG:
			mapPlatformG(&rec, cell)
		default:
			mapGeneric(&rec, cell)
		}
		out = append(out, rec)
	}
	return out, nil
}

// presetColumns finds each field's column by header name; a missing column
// is left out, so its cells read as empty.
func presetColumns(header []string, want map[string]string) map[string]int {
	index := map[string]int{}
	for i, h := range header {
		if _, dup := index[normHeader(h)]; !dup {
			index[normHeader(h)] = i
		}
	}
	cols := map[string]int{}
	for field, name := range want {
		if c, ok := index[name]; ok {
			cols[field] = c
		}
	}
	return cols
}

// genericColumns resolves the owner's mapping against the header. The email
// column is required; every other field is optional.
func genericColumns(header []string, m mapping) (map[string]int, error) {
	cols := map[string]int{}
	for field, name := range m {
		known := false
		for _, f := range importFields {
			known = known || f == field
		}
		if !known {
			return nil, errors.New("unknown field " + field)
		}
		if name == "" {
			continue
		}
		found := false
		for i, h := range header {
			if h == name {
				cols[field], found = i, true
				break
			}
		}
		if !found {
			return nil, errors.New("column not in the file: " + field)
		}
	}
	if _, ok := cols["email"]; !ok {
		return nil, errNoEmailColumn
	}
	return cols, nil
}

func mapPlatformS(rec *importRecord, cell func(string) string) {
	switch strings.ToLower(cell("tier")) {
	case "comp", "gift":
		rec.Kind = "comp"
		rec.CompUntil, rec.Reason = parseEnd(cell("comp_until"), rec.Reason)
	default:
		if isTrue(cell("status")) {
			rec.Kind = "paid"
		}
	}
	rec.TierHint = "" // the plan names are not tiers of this site
	if isTrue(cell("suppress")) {
		rec.Suppress = "unsubscribe"
	}
}

func mapPlatformG(rec *importRecord, cell func(string) string) {
	switch {
	case isTrue(cell("comp")):
		rec.Kind = "comp"
	case rec.StripeCustomer != "":
		rec.Kind = "paid"
	}
	if first, _, _ := strings.Cut(rec.TierHint, ","); rec.Kind == "comp" {
		rec.TierHint = strings.TrimSpace(first)
	} else {
		rec.TierHint = ""
	}
	if v := cell("suppress"); v != "" && !isTrue(v) {
		rec.Suppress = "unsubscribe"
	}
	if cell("deleted") != "" {
		rec.Valid = false
		rec.Reason = "deleted member"
	}
}

func mapGeneric(rec *importRecord, cell func(string) string) {
	switch strings.ToLower(cell("status")) {
	case "":
		if rec.StripeCustomer != "" {
			rec.Kind = "paid"
		}
	case "free", "active", "subscribed":
	case "paid":
		rec.Kind = "paid"
	case "comp", "complimentary", "gift":
		rec.Kind = "comp"
	case "unsubscribed":
		rec.Suppress = "unsubscribe"
	case "bounced":
		rec.Suppress = "bounce"
	default:
		rec.Valid = false
		rec.Reason = "unknown status"
	}
	if rec.Kind == "comp" {
		rec.CompUntil, rec.Reason = parseEnd(cell("comp_until"), rec.Reason)
	}
}

func isTrue(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "yes", "y", "1":
		return true
	}
	return false
}

var endLayouts = []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"}

// parseEnd reads a comp end date; an unreadable one leaves it empty and says so.
func parseEnd(s, reason string) (*time.Time, string) {
	if s == "" {
		return nil, reason
	}
	for _, l := range endLayouts {
		if t, err := time.Parse(l, s); err == nil {
			t = t.UTC()
			return &t, reason
		}
	}
	return nil, joinReason(reason, "end date not read")
}

// mapLabels splits a comma list and keeps every label parseLabels accepts. A
// bad label is skipped and the row is flagged; more than maxLabels are cut.
func mapLabels(raw, reason string) ([]labelEntry, string) {
	labels := []labelEntry{}
	if raw == "" {
		return labels, reason
	}
	seen := map[string]bool{}
	for _, name := range strings.Split(raw, ",") {
		if strings.TrimSpace(name) == "" {
			continue
		}
		one, ok := parseLabels([]string{name})
		if !ok || len(one) != 1 {
			reason = joinReason(reason, "label skipped")
			continue
		}
		if seen[one[0].Slug] {
			continue
		}
		if len(labels) == maxLabels {
			reason = joinReason(reason, "label skipped")
			break
		}
		seen[one[0].Slug] = true
		labels = append(labels, one[0])
	}
	return labels, reason
}

func joinReason(reason, add string) string {
	if reason == "" || reason == add {
		return add
	}
	return reason + "; " + add
}

func truncRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
