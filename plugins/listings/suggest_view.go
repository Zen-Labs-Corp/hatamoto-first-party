package main

import (
	"fmt"
	"strconv"

	"hatamoto.dev/sdk"
)

// suggestLabels are the form labels of the suggestible fields.
var suggestLabels = map[string]string{
	"summary": "Summary", "body": "Description", "phone": "Phone", "public_email": "Public email",
	"website": "Website", "social": "Social links (one per line)", "hours": "Opening hours",
	"hours_note": "Opening hours note", "features": "Features (one per line)", "price_range": "Price range",
	"categories": "Categories",
}

// editView shows the current values of the entry's suggestible fields as a
// form (D3), only for an approved manager. It only reads. false means the block
// stays as it was.
func editView(lst map[string]any, s settings, me *contributor, entityID string, words map[string]string) bool {
	e := resolveEntryID(s, entityID)
	if e == nil || e.SchemaSlug != suggestSchema || len(suggestKeys(s)) == 0 {
		return false
	}
	var manager bool
	err := dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_claims WHERE entity_id = $1::text AND contributor_id = $2::bigint AND status = 'approved'))`, &manager, e.ID, me.ID)
	if err != nil || !manager {
		return false
	}
	fields := make([]map[string]any, 0, len(suggestAllow))
	for _, k := range suggestKeys(s) {
		if f := editField(k, e.Attributes[k]); f != nil {
			fields = append(fields, f)
		}
	}
	box := map[string]any{
		"title":  fmt.Sprintf(words["edit_title"], plainText(e.Name, false)),
		"fields": fields,
		"send":   words["edit_send"],
		"note":   words["edit_note"],
	}
	if !suggestEditsOn() {
		box["off"] = words["edits_off"]
	}
	lst["edit"] = box
	return true
}

// editField is the form model of one key, or nil when the current value has a
// shape the form does not edit.
func editField(k string, cur any) map[string]any {
	f := map[string]any{"name": k, "label": suggestLabels[k]}
	switch suggestKinds[k] {
	case skHours:
		list, ok := normalHours(cur)
		if !ok {
			return nil
		}
		f["kind"] = "hours"
		f["hours"] = editHoursRows(list)
	case skRefs:
		ids, ok := stringList(cur)
		if !ok {
			return nil
		}
		if len(ids) == 0 || !refsEditable(ids) {
			return nil // nothing to pick from, or more than the form keeps
		}
		f["kind"] = "refs"
		f["refs"] = refSelects(ids)
	case skLines:
		items, ok := stringList(cur)
		if !ok || !linesEditable(items) {
			return nil
		}
		f["kind"] = "lines"
		f["lines"] = append(items, "", "")
	default:
		text, ok := currentText(k, cur)
		if !ok {
			return nil
		}
		f["kind"] = "input"
		f["value"] = text
		f["max"] = maxSuggestText
		switch suggestKinds[k] {
		case skLongText:
			f["max"] = maxSuggestLong
		case skURL, skEmail, skPhone:
			f["max"] = maxSuggestURL
		}
		f["type"] = map[suggestKind]string{skEmail: "email", skURL: "url", skPhone: "tel"}[suggestKinds[k]]
		if f["type"] == "" {
			f["type"] = "text"
		}
	}
	return f
}

// editHoursRows is the 7-day grid with the current values.
func editHoursRows(list []any) []map[string]any {
	rows := make([]map[string]any, len(dayKeys))
	for i, key := range dayKeys {
		p := "hours_" + strconv.Itoa(i)
		row := map[string]any{"day": dayNames[i], "opens_name": p + "_opens", "closes_name": p + "_closes", "closed_name": p + "_closed"}
		for _, it := range list {
			m, _ := it.(map[string]any)
			if d, _ := m["day"].(string); d != key {
				continue
			}
			if c, _ := m["closed"].(bool); c {
				row["closed"] = true
			}
			row["opens"], _ = m["opens"].(string)
			row["closes"], _ = m["closes"].(string)
		}
		rows[i] = row
	}
	return rows
}

// refSelects is one select per current id (at most three), each with the
// current entry selected and an empty choice that drops it.
func refSelects(ids []string) []map[string]any {
	if len(ids) > maxSuggestCategories {
		ids = ids[:maxSuggestCategories]
	}
	out := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		name := id
		var e entryRef
		if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err == nil && e.Name != "" {
			name = plainText(e.Name, false)
		}
		out = append(out, map[string]any{"id": id, "name": name})
	}
	return out
}
