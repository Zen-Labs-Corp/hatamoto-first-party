package main

import (
	"encoding/json"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

const (
	suggestPersonDay = 10 // suggestions one contributor may send per day
	suggestEntryDay  = 10 // suggestions one entry may take per day

	maxSuggestText  = 200
	maxSuggestLong  = 2000
	maxSuggestURL   = 300
	maxSuggestLines = 20
)

var suggestPhoneRe = regexp.MustCompile(`^[0-9 +()-]{6,30}$`)

// upsertSuggestionSQL stores a suggestion; a second one for an entry replaces
// the open or sent one (the partial unique index of migration 103).
const upsertSuggestionSQL = `WITH r AS (
INSERT INTO lst_suggestions (entity_id, contributor_id, fields) VALUES ($1::text, $2::bigint, $3::jsonb)
ON CONFLICT (entity_id) WHERE status IN ('open', 'sent') DO UPDATE SET fields = EXCLUDED.fields, contributor_id = EXCLUDED.contributor_id,
 status = 'open', created_at = now(), sent_at = NULL, decided_at = NULL, decided_by = ''
RETURNING id)
SELECT jsonb_build_object('id', id) FROM r`

// suggestEdit is POST /c/suggest: a manager of an entry sends new values. The
// values are stored only; the owner stages them (the run) and publishes them.
func suggestEdit(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
	s := loadSettings()
	if form.Get("e") != b.E {
		return msgBack(key, b, "gone")
	}
	e := resolveEntryID(s, b.E)
	if e == nil || e.SchemaSlug != suggestSchema {
		return msgBack(key, b, "gone")
	}
	var manager bool
	err := dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_claims WHERE entity_id = $1::text AND contributor_id = $2::bigint AND status = 'approved'))`, &manager, e.ID, c.ID)
	switch {
	case err != nil:
		return unavailableReply()
	case !manager:
		return msgBack(key, b, "not_manager")
	}
	fields := filterSuggest(s, readSuggestForm(s, form, e.Attributes))
	if len(fields) == 0 {
		return msgBack(key, b, "no_change")
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return unavailableReply()
	}
	if len(raw) > maxSuggestBytes {
		return msgBack(key, b, "too_long")
	}
	for _, l := range []struct {
		what, id string
		max      int
	}{
		{"suggest-person", strconv.FormatInt(c.ID, 10), suggestPersonDay},
		{"suggest-entry", e.ID, suggestEntryDay},
	} {
		under, err := limitHit("glob", keyedHash(key, l.what, l.id), l.max)
		switch {
		case err != nil:
			return unavailableReply()
		case !under:
			return msgBack(key, b, "limit")
		}
	}
	var row struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(upsertSuggestionSQL, &row, e.ID, c.ID, string(raw)); err != nil {
		return unavailableReply()
	}
	if s.OwnerEmail != "" {
		if err := sendMail(ownerSuggestMail(s.OwnerEmail, e.Name)); err != nil {
			logMailStep("suggestion owner notice", err)
		}
	}
	if handOff(handItem{Kind: "edit", ID: row.ID, EntityID: e.ID}) {
		if err := dbExec(`UPDATE lst_suggestions SET status = 'sent', sent_at = now() WHERE id = $1::bigint AND status = 'open'`, row.ID); err != nil {
			logID("listings suggestion mark sent failed", e.ID)
		}
	}
	return msgBack(key, b, "edit_sent")
}

// readSuggestForm reads the values the form changes, for the keys the site
// offers. cur is the entry's attributes. A value equal to the current one, a
// value that fails its check, and a field whose current value has a shape the
// form does not edit are dropped. Pure: no host call.
func readSuggestForm(s settings, form url.Values, cur map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range suggestKeys(s) {
		v, ok := readSuggestField(k, form, cur[k])
		if ok {
			out[k] = v
		}
	}
	return out
}

// readSuggestField returns the new value of one key and whether it changed.
func readSuggestField(k string, form url.Values, cur any) (any, bool) {
	kind := suggestKinds[k]
	switch kind {
	case skHours:
		return readSuggestHours(form, cur)
	case skRefs:
		return readSuggestRefs(k, form, cur)
	case skLines:
		return readSuggestLines(k, form, cur)
	}
	if _, ok := form[k]; !ok {
		return nil, false
	}
	curText, isText := cur.(string)
	if cur != nil && !isText {
		return nil, false // a rich or structured value the form does not edit
	}
	v := strings.TrimSpace(form.Get(k))
	switch kind {
	case skText:
		v = capRunes(plainText(v, false), maxSuggestText)
	case skLongText:
		v = capRunes(plainText(v, true), maxSuggestLong)
	case skEmail:
		if v != "" && !validEmail(v) {
			return nil, false
		}
	case skURL:
		if v != "" && (len(v) > maxSuggestURL || !(strings.HasPrefix(v, "https://") || strings.HasPrefix(v, "http://")) || strings.ContainsAny(v, " \t\r\n<>\"")) {
			return nil, false
		}
	case skPhone:
		if v != "" && !suggestPhoneRe.MatchString(v) {
			return nil, false
		}
	}
	if v == strings.TrimSpace(curText) {
		return nil, false
	}
	return v, true
}

// readSuggestLines reads one item per input value or per line.
func readSuggestLines(k string, form url.Values, cur any) (any, bool) {
	if _, ok := form[k]; !ok {
		return nil, false
	}
	old, ok := stringList(cur)
	if !ok {
		return nil, false
	}
	items := []string{}
	var raw []string // one value per input; a value may also hold several lines
	for _, v := range form[k] {
		raw = append(raw, strings.Split(strings.ReplaceAll(v, "\r", ""), "\n")...)
	}
	for _, line := range raw {
		if line = capRunes(plainText(line, false), maxSuggestText); line != "" && len(items) < maxSuggestLines {
			items = append(items, line)
		}
	}
	if slices.Equal(items, old) {
		return nil, false
	}
	return items, true
}

// readSuggestRefs reads up to three entry ids; the caller checks them with
// entities.get where it needs to.
func readSuggestRefs(k string, form url.Values, cur any) (any, bool) {
	vals, posted := form[k]
	if !posted {
		return nil, false
	}
	old, ok := stringList(cur)
	if !ok {
		return nil, false
	}
	ids := []string{}
	for _, v := range vals {
		v = strings.TrimSpace(v)
		if v == "" || !entityIDRe.MatchString(v) || slices.Contains(ids, v) {
			continue
		}
		if len(ids) < maxSuggestCategories {
			ids = append(ids, v)
		}
	}
	if slices.Equal(ids, old) {
		return nil, false
	}
	return ids, true
}

// readSuggestHours reads the 7-day grid: hours_<n>_opens, _closes and _closed
// for Monday (0) to Sunday (6).
func readSuggestHours(form url.Values, cur any) (any, bool) {
	posted := false
	for i := range dayNames {
		p := "hours_" + strconv.Itoa(i)
		if _, ok := form[p+"_opens"]; ok {
			posted = true
		}
		if _, ok := form[p+"_closed"]; ok {
			posted = true
		}
	}
	if !posted {
		return nil, false
	}
	if list, ok := cur.([]any); cur != nil && !ok || ok && !hoursListEditable(list) {
		return nil, false
	}
	rows := []any{}
	for i, day := range dayNames {
		p := "hours_" + strconv.Itoa(i)
		if form.Get(p+"_closed") != "" {
			rows = append(rows, map[string]any{"day": day, "closed": true})
			continue
		}
		opens, closes := strings.TrimSpace(form.Get(p+"_opens")), strings.TrimSpace(form.Get(p+"_closes"))
		if opens == "" && closes == "" {
			continue
		}
		if !opensRe.MatchString(opens) || !closesRe.MatchString(closes) {
			return nil, false
		}
		rows = append(rows, map[string]any{"day": day, "opens": opens, "closes": closes})
	}
	if cur == nil && len(rows) == 0 || reflect.DeepEqual(rows, cur) {
		return nil, false
	}
	return rows, true
}

// hoursListEditable reports whether every row of the current hours is a
// {day, opens, closes, closed} object with one day, the shape the grid writes.
func hoursListEditable(list []any) bool {
	for _, it := range list {
		m, ok := it.(map[string]any)
		if !ok {
			return false
		}
		if _, day := m["day"].(string); !day {
			return false
		}
		for key := range m {
			if key != "day" && key != "opens" && key != "closes" && key != "closed" {
				return false
			}
		}
	}
	return true
}

// stringList reads an absent value or a list of strings.
func stringList(v any) ([]string, bool) {
	if v == nil {
		return []string{}, true
	}
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, it := range list {
		s, ok := it.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}
