package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	suggestPage   = 20   // rows of one admin page
	maxDeclineLen = 1000 // runes of a decline note
)

// suggestionsAdminSQL answers one page of the suggestions of one tab. Args:
// $1 tab (open: open and sent; done: published and declined), $2 offset. The
// address is masked in Go.
const suggestionsAdminSQL = `WITH k AS (SELECT s.*, c.email FROM lst_suggestions s JOIN lst_contributors c ON c.id = s.contributor_id
  WHERE ($1::text = 'open' AND s.status IN ('open', 'sent')) OR ($1::text = 'done' AND s.status IN ('published', 'declined')))
SELECT jsonb_build_object(
 'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', x.id, 'entity_id', x.entity_id, 'email', x.email, 'fields', x.fields,
    'status', x.status, 'created_at', x.created_at, 'sent_at', x.sent_at, 'decided_at', x.decided_at) ORDER BY x.created_at DESC, x.id DESC)
  FROM (SELECT * FROM k ORDER BY created_at DESC, id DESC LIMIT 20 OFFSET $2::int) x), '[]'::jsonb),
 'counts', jsonb_build_object('open', (SELECT count(*) FROM lst_suggestions WHERE status IN ('open', 'sent')),
    'done', (SELECT count(*) FROM lst_suggestions WHERE status IN ('published', 'declined'))))`

// stageSuggestionSQL marks the suggestion the owner saw as sent. $2 is its
// created_at, which a replacement resets, so a newer version matches no row.
const stageSuggestionSQL = `UPDATE lst_suggestions SET status = 'sent', sent_at = now() WHERE id = $1::bigint AND created_at = $2::timestamptz AND status IN ('open', 'sent')`

// declineSuggestionSQL ends an open or sent suggestion and returns the address
// and the entry for the notice, in one statement.
const declineSuggestionSQL = `WITH u AS (UPDATE lst_suggestions SET status = 'declined', decided_at = now(), decided_by = $2::text
  WHERE id = $1::bigint AND status IN ('open', 'sent') RETURNING contributor_id, entity_id)
SELECT jsonb_build_object('email', c.email, 'entity_id', u.entity_id) FROM u JOIN lst_contributors c ON c.id = u.contributor_id`

// adminTab reads ?status= for the Edits and Submissions tabs: open (default) or done.
func adminTab(r sdk.HTTPRequest) (string, string) {
	switch tab := queryValue(r, "status"); tab {
	case "":
		return "open", ""
	case "open", "done":
		return tab, ""
	}
	return "", "status must be open or done"
}

// declineNote reads the required note of a decline. The message is empty when
// the note is fine.
func declineNote(r sdk.HTTPRequest) (string, string) {
	var body struct {
		Note string `json:"note"`
	}
	if decodeBody(r, &body) != "" {
		return "", "bad request"
	}
	note := strings.TrimSpace(plainText(body.Note, true))
	if n := utf8.RuneCountInString(note); n < 1 || n > maxDeclineLen {
		return "", "Write a note for the contributor."
	}
	return note, ""
}

// serveSuggestionsAdmin is GET /admin/suggestions, owner only: one page of the
// suggested edits with the current and the suggested values side by side, and
// the run input for the ones the owner can stage.
func serveSuggestionsAdmin(r sdk.HTTPRequest) sdk.HTTPResponse {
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
	return listSuggestions(tab, page)
}

func listSuggestions(tab string, page int) sdk.HTTPResponse {
	var out struct {
		Rows []struct {
			ID        int64          `json:"id"`
			EntityID  string         `json:"entity_id"`
			Email     string         `json:"email"`
			Fields    map[string]any `json:"fields"`
			Status    string         `json:"status"`
			CreatedAt string         `json:"created_at"`
			SentAt    *string        `json:"sent_at"`
			DecidedAt *string        `json:"decided_at"`
		} `json:"rows"`
		Counts map[string]int `json:"counts"`
	}
	if err := dbJSON(suggestionsAdminSQL, &out, tab, (page-1)*suggestPage); err != nil {
		return unavailable()
	}
	s := loadSettings()
	editsOn := suggestEditsOn()
	rows := make([]map[string]any, 0, len(out.Rows))
	for _, k := range out.Rows {
		var e entryRef
		if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": k.EntityID}, &e); err != nil {
			e = entryRef{}
		}
		row := map[string]any{
			"id": k.ID, "entity_id": k.EntityID, "entry": plainText(e.Name, false), "email": maskAddr(k.Email), "status": k.Status,
			"created_at": k.CreatedAt, "sent_at": k.SentAt, "decided_at": k.DecidedAt, "diff": suggestionDiff(k.Fields, e.Attributes),
		}
		if k.Status == "open" || k.Status == "sent" {
			payload, ok := encodePayload(stagePayload{K: "edit", ID: k.ID, E: k.EntityID, F: filterSuggest(s, k.Fields)})
			switch {
			case !editsOn:
			case ok:
				row["payload"] = payload
			default:
				row["too_big"] = true
			}
		}
		rows = append(rows, row)
	}
	return jsonReply(http.StatusOK, map[string]any{"edits_on": editsOn, "rows": rows, "counts": out.Counts, "page": page, "more": len(out.Rows) == suggestPage})
}

// suggestionDiff lists each suggested key with its current and suggested
// value as display text, in suggestAllow order.
func suggestionDiff(fields, current map[string]any) []map[string]any {
	diff := []map[string]any{}
	for _, k := range suggestAllow {
		v, ok := fields[k]
		if !ok {
			continue
		}
		diff = append(diff, map[string]any{"field": k, "label": suggestLabels[k], "current": displayValue(current[k]), "suggested": displayValue(v)})
	}
	return diff
}

// displayValue is a value as one line of text: lists joined by ", ", opening
// hours as "Mon 07:30-17:30".
func displayValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []string:
		return strings.Join(x, ", ")
	case []any:
		parts := make([]string, 0, len(x))
		for _, it := range x {
			parts = append(parts, displayValue(it))
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		if day, ok := x["day"].(string); ok {
			if closed, _ := x["closed"].(bool); closed {
				return abbrevDay(day) + " closed"
			}
			return fmt.Sprintf("%s %s-%s", abbrevDay(day), displayValue(x["opens"]), displayValue(x["closes"]))
		}
	}
	return "…"
}

func abbrevDay(day string) string {
	if k, ok := dayKey(day); ok {
		return strings.ToUpper(k[:1]) + k[1:] // "Mon"
	}
	return day
}

// serveSuggestionAction is POST /admin/suggestions/{id}/{action}, owner only:
// stage (mark it sent once the owner started the run) or decline (with a note
// the contributor reads).
func serveSuggestionAction(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	action := r.PathValues["action"]
	if !alertIDRe.MatchString(r.PathValues["id"]) || (action != "stage" && action != "decline") {
		return plain(http.StatusNotFound, "not found")
	}
	id, _ := strconv.ParseInt(r.PathValues["id"], 10, 64)
	if action == "stage" {
		// v is the created_at of the version the owner saw and started the run with.
		v, perr := time.Parse(time.RFC3339Nano, queryValue(r, "v"))
		if perr != nil {
			return failReply(http.StatusConflict, "This suggestion changed; reload.")
		}
		switch n, err := dbExecN(stageSuggestionSQL, id, v.UTC().Format(time.RFC3339Nano)); {
		case err != nil:
			return unavailable()
		case n == 0:
			return failReply(http.StatusConflict, "This suggestion changed; reload.")
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": "sent"})
	}
	note, msg := declineNote(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var who struct {
		Email    string `json:"email"`
		EntityID string `json:"entity_id"`
	}
	switch err := dbJSON(declineSuggestionSQL, &who, id, deciderOf(r.User)); {
	case err == errNoRows:
		return failReply(http.StatusConflict, "This suggestion changed; reload.")
	case err != nil:
		return unavailable()
	}
	var e entryRef
	_ = callHost(sdk.FnEntitiesGet, map[string]any{"id": who.EntityID}, &e)
	if err := sendMail(declinedMail(who.Email, e.Name, note)); err != nil {
		logMailStep("suggestion declined", err)
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": "declined"})
}

// deciderOf is the user id stored as decided_by.
func deciderOf(u *sdk.HTTPUser) string {
	if u == nil || u.ID == "" {
		return "owner"
	}
	return u.ID
}
