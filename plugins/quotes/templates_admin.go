package main

import (
	"encoding/json"
	"net/http"

	"hatamoto.dev/sdk"
)

const (
	maxTemplates      = 200
	maxTemplateBody   = 64 << 10
	packageSchema     = "package"
	maxPackagePages   = 2
	maxPackageMinUnit = 100000
)

const (
	// templateObjectSQL is one template of alias t as a jsonb object, lines included.
	templateObjectSQL = `jsonb_build_object('id', t.id, 'name', t.name, 'package_entry_id', t.package_entry_id,
  'min_total_minor', t.min_total_minor, 'min_by_day_group', t.min_by_day_group, 'notes', t.notes,
  'lines', COALESCE((SELECT jsonb_agg(jsonb_build_object('position', l.position, 'kind', l.kind, 'label', l.label,
      'unit_price_minor', l.unit_price_minor, 'min_units', l.min_units, 'optional', l.optional) ORDER BY l.position)
    FROM template_lines l WHERE l.template_id = t.id), '[]'::jsonb))`

	listTemplatesSQL = `SELECT COALESCE(jsonb_agg(` + templateObjectSQL + ` ORDER BY t.name, t.id), '[]'::jsonb) FROM templates t`

	// saveTemplateSQL creates ($1 = 0, at most maxTemplates) or replaces ($1 > 0)
	// a template and its lines in one statement. It changes as many rows as
	// there are lines: none when the id is unknown or the cap is reached. The
	// lines are inserted after del finished (they read its count), so the
	// unique position cannot clash with the old rows.
	saveTemplateSQL = `WITH ins AS (
  INSERT INTO templates (name, package_entry_id, min_total_minor, min_by_day_group, notes)
  SELECT $2::text, NULLIF($3::text, ''), $4::bigint, $5::text::jsonb, $6::text
  WHERE $1::bigint = 0 AND (SELECT count(*) FROM templates) < 200 RETURNING id),
upd AS (
  UPDATE templates SET name = $2::text, package_entry_id = NULLIF($3::text, ''), min_total_minor = $4::bigint,
    min_by_day_group = $5::text::jsonb, notes = $6::text, updated_at = now()
  WHERE id = $1::bigint AND $1::bigint > 0 RETURNING id),
t AS (SELECT id FROM ins UNION ALL SELECT id FROM upd),
del AS (DELETE FROM template_lines WHERE template_id IN (SELECT id FROM upd) RETURNING id)
INSERT INTO template_lines (template_id, position, kind, label, unit_price_minor, min_units, optional)
SELECT t.id, l.position, l.kind, l.label, l.unit_price_minor, l.min_units, l.optional
FROM t CROSS JOIN (SELECT count(*) AS n FROM del) d
CROSS JOIN jsonb_to_recordset($7::text::jsonb) AS l(position int, kind text, label text, unit_price_minor bigint,
  min_units int, optional boolean)`

	deleteTemplateSQL = `DELETE FROM templates WHERE id = $1::bigint`
)

// packageOffer is a published package entry, offered as the start of a template.
type packageOffer struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	PricePerUnitMinor int64  `json:"price_per_unit_minor"`
	MinUnits          int    `json:"min_units"`
}

// serveTemplates is GET /admin/templates: the templates with their lines, the
// packages to start from and what the editor needs to lay out the minimums.
func serveTemplates(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	s, err := loadSettings()
	if err != nil {
		return unavailable()
	}
	var list []quoteTemplate
	if err := dbJSON(listTemplatesSQL, &list); err != nil {
		return unavailable()
	}
	if list == nil {
		list = []quoteTemplate{}
	}
	groups := s.Dates.DayGroups
	if groups == nil {
		groups = []dayGroup{}
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "templates": list, "packages": listPackages(),
		"currency": s.Currency, "units_label": s.Dates.UnitsLabel, "day_groups": groups, "dates_on": datesOn(s),
	})
}

// serveTemplateSave is POST /admin/templates: id 0 creates, any other id
// replaces the name, notes, minimums and lines whole.
func serveTemplateSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	var t quoteTemplate
	if msg := decodeBodyMax(r, &t, maxTemplateBody); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	s, err := loadSettings()
	if err != nil {
		return unavailable()
	}
	if msg := validateTemplate(&t, s.Dates.DayGroups); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if t.ID < 0 {
		return failReply(http.StatusBadRequest, "bad request")
	}
	groups, _ := json.Marshal(t.MinByDayGroup)
	lines, _ := json.Marshal(t.Lines)
	entry := ""
	if t.PackageEntryID != nil {
		entry = *t.PackageEntryID
	}
	n, err := dbExecN(saveTemplateSQL, t.ID, t.Name, entry, t.MinTotalMinor, string(groups), t.Notes, string(lines))
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		if t.ID == 0 {
			return failReply(http.StatusConflict, "There are too many templates. Delete one first.")
		}
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// serveTemplateDelete is POST /admin/templates/{id}/delete. Quotes built from
// the template keep their lines.
func serveTemplateDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	n, err := dbExecN(deleteTemplateSQL, id)
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		return notFound()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// listPackages reads the published package entries (price_per_unit in minor
// units, min_units). It is best effort: any host error gives an empty list.
func listPackages() []packageOffer {
	out := []packageOffer{}
	cursor := ""
	for page := 0; page < maxPackagePages; page++ {
		args := map[string]any{"schema_slug": packageSchema, "status": "published", "limit": areaPageSize}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items []struct {
				ID         string                     `json:"id"`
				Name       string                     `json:"name"`
				Status     string                     `json:"status"`
				Attributes map[string]json.RawMessage `json:"attributes"`
			} `json:"items"`
			NextCursor string `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			return []packageOffer{}
		}
		for _, it := range res.Items {
			if it.Status != "published" || it.ID == "" || it.Name == "" {
				continue
			}
			p := packageOffer{ID: capRunes(it.ID, maxTemplateEntry), Name: capRunes(it.Name, maxDescRunes)}
			var price float64
			if json.Unmarshal(it.Attributes["price_per_unit"], &price) == nil && price >= 0 && price <= maxTemplatePrice && price == float64(int64(price)) {
				p.PricePerUnitMinor = int64(price)
			}
			var minUnits float64
			if json.Unmarshal(it.Attributes["min_units"], &minUnits) == nil && minUnits >= 0 && minUnits <= maxPackageMinUnit && minUnits == float64(int(minUnits)) {
				p.MinUnits = int(minUnits)
			}
			out = append(out, p)
		}
		cursor = res.NextCursor
		if cursor == "" {
			break
		}
	}
	return out
}
