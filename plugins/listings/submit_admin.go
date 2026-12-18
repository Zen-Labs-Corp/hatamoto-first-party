package main

import (
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

const maxSubmitRefs = 4 // entities.get calls per row for category and area names

// bizAdminSQL answers one page of the submissions of one tab. Args: $1 tab
// (open: open and sent; done: published and declined), $2 offset. The address
// is masked in Go.
const bizAdminSQL = `WITH k AS (SELECT s.*, c.email FROM lst_submissions s JOIN lst_contributors c ON c.id = s.contributor_id
  WHERE ($1::text = 'open' AND s.status IN ('open', 'sent')) OR ($1::text = 'done' AND s.status IN ('published', 'declined')))
SELECT jsonb_build_object(
 'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', x.id, 'email', x.email, 'fields', x.fields, 'duplicate_of', x.duplicate_of,
    'status', x.status, 'created_at', x.created_at, 'sent_at', x.sent_at, 'decided_at', x.decided_at) ORDER BY x.created_at DESC, x.id DESC)
  FROM (SELECT * FROM k ORDER BY created_at DESC, id DESC LIMIT 20 OFFSET $2::int) x), '[]'::jsonb),
 'counts', jsonb_build_object('open', (SELECT count(*) FROM lst_submissions WHERE status IN ('open', 'sent')),
    'done', (SELECT count(*) FROM lst_submissions WHERE status IN ('published', 'declined'))))`

const stageBizSQL = `UPDATE lst_submissions SET status = 'sent', sent_at = now() WHERE id = $1::bigint AND status IN ('open', 'sent')`

// declineBizSQL ends an open or sent submission and returns the address and the
// name for the notice, in one statement.
const declineBizSQL = `WITH u AS (UPDATE lst_submissions SET status = 'declined', decided_at = now(), decided_by = $2::text
  WHERE id = $1::bigint AND status IN ('open', 'sent') RETURNING contributor_id, fields)
SELECT jsonb_build_object('email', c.email, 'name', COALESCE(u.fields->>'name', '')) FROM u JOIN lst_contributors c ON c.id = u.contributor_id`

// serveBizAdmin is GET /admin/submissions, owner only: one page of the
// proposed new entries with duplicate hints and the run input of each.
func serveBizAdmin(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	tab, msg := adminTab(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	page, msg := pageArg(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var out struct {
		Rows []struct {
			ID     int64  `json:"id"`
			Email  string `json:"email"`
			Fields struct {
				Name  string         `json:"name"`
				Attrs map[string]any `json:"attrs"`
			} `json:"fields"`
			DuplicateOf string  `json:"duplicate_of"`
			Status      string  `json:"status"`
			CreatedAt   string  `json:"created_at"`
			SentAt      *string `json:"sent_at"`
			DecidedAt   *string `json:"decided_at"`
		} `json:"rows"`
		Counts map[string]int `json:"counts"`
	}
	if err := dbJSON(bizAdminSQL, &out, tab, (page-1)*suggestPage); err != nil {
		return unavailable()
	}
	s := loadSettings()
	rows := make([]map[string]any, 0, len(out.Rows))
	for _, k := range out.Rows {
		row := map[string]any{
			"id": k.ID, "name": plainText(k.Fields.Name, false), "email": maskAddr(k.Email), "status": k.Status,
			"created_at": k.CreatedAt, "sent_at": k.SentAt, "decided_at": k.DecidedAt,
			"attrs": bizAttrRows(s, k.Fields.Attrs), "duplicate": bizDuplicate(k.DuplicateOf),
		}
		if k.Status == "open" || k.Status == "sent" {
			if payload, ok := encodePayload(stagePayload{K: "new", ID: k.ID, N: k.Fields.Name, F: k.Fields.Attrs}); ok {
				row["payload"] = payload
			} else {
				row["too_big"] = true
			}
		}
		rows = append(rows, row)
	}
	return jsonReply(http.StatusOK, map[string]any{"rows": rows, "counts": out.Counts, "page": page, "more": len(out.Rows) == suggestPage})
}

// bizDuplicate is the hint for a duplicate_of value: the entry with its name,
// or the earlier submission. nil when there is none.
func bizDuplicate(dupOf string) map[string]any {
	switch id, isSub := strings.CutPrefix(dupOf, "submission:"); {
	case dupOf == "":
		return nil
	case isSub:
		return map[string]any{"submission": id}
	}
	var e entryRef
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": dupOf}, &e); err != nil {
		e = entryRef{}
	}
	return map[string]any{"entity": dupOf, "name": plainText(e.Name, false), "edit": true}
}

// richMarkup matches the paragraph markup richText leaves in a text attribute.
var richMarkup = regexp.MustCompile(`</?p>|<br>`)

// bizAttrRows shows the attributes as label and text rows in key order. The
// category and area ids show the entry names (at most four lookups); a failed
// lookup shows the id.
func bizAttrRows(s settings, attrs map[string]any) []map[string]string {
	labels := map[string]string{
		s.attr("category_attr"): "Category", s.attr("area_attr"): "Area", s.attr("address_line_attr"): "Address",
		s.attr("postcode_attr"): "Postcode", attrPhone: "Phone", attrWebsite: "Website", s.attr("hours_attr"): "Opening hours",
	}
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	refs := 0
	rows := make([]map[string]string, 0, len(keys))
	for _, k := range keys {
		text := displayValue(attrs[k])
		if rich, ok := attrs[k].(string); ok && richMarkup.MatchString(rich) {
			text = capRunes(plainRich(rich), maxFieldText)
		}
		if k == s.attr("category_attr") || k == s.attr("area_attr") {
			var names []string
			ids, _ := attrs[k].([]any)
			if one, ok := attrs[k].(string); ok {
				ids = []any{one}
			}
			for _, it := range ids {
				id, _ := it.(string)
				name := id
				if refs < maxSubmitRefs {
					refs++
					var e entryRef
					if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err == nil && e.Name != "" {
						name = plainText(e.Name, false)
					}
				}
				names = append(names, name)
			}
			text = strings.Join(names, ", ")
		}
		label, ok := labels[k]
		if !ok {
			label = humanise(k)
		}
		rows = append(rows, map[string]string{"label": label, "value": text})
	}
	return rows
}

// serveBizAction is POST /admin/submissions/{id}/{action}, owner only: stage
// (mark it sent once the owner started the run) or decline (with a note).
func serveBizAction(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	action := r.PathValues["action"]
	if !alertIDRe.MatchString(r.PathValues["id"]) || !slices.Contains([]string{"stage", "decline"}, action) {
		return plain(http.StatusNotFound, "not found")
	}
	id, _ := strconv.ParseInt(r.PathValues["id"], 10, 64)
	changed := failReply(http.StatusConflict, "This entry changed; reload.")
	if action == "stage" {
		switch n, err := dbExecN(stageBizSQL, id); {
		case err != nil:
			return unavailable()
		case n == 0:
			return changed
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": "sent"})
	}
	note, msg := declineNote(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var who struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	switch err := dbJSON(declineBizSQL, &who, id, deciderOf(r.User)); {
	case err == errNoRows:
		return changed
	case err != nil:
		return unavailable()
	}
	if err := sendMail(bizDeclinedMail(who.Email, who.Name, note)); err != nil {
		logMailStep("submission declined", err)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": "declined"})
}
