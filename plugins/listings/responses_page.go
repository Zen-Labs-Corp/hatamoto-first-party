package main

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

const (
	responsesLimit   = 100
	responsesPages   = 10
	responsesBudget  = 300 * time.Millisecond
	maxStages        = 8
	responsesPathFmt = "/responses/"
)

// stageIDRe is the shape of a stage id, stored in lst_responses.stage.
var stageIDRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// stage is one step of the submitter's list of responses.
type stage struct{ ID, Label string }

var defaultStages = []stage{{"new", "New"}, {"shortlisted", "Shortlisted"}, {"interview", "Interview"}, {"declined", "Declined"}, {"hired", "Hired"}}

// dashStages reads the stages prop ([{id, label}], at most 8). A list that is
// empty or has an invalid id falls back to the default. The first stage is the
// initial one, stored as ”.
func dashStages(content map[string]any) []stage {
	list, _ := content["stages"].([]any)
	var out []stage
	for _, it := range list {
		m, _ := it.(map[string]any)
		id, _ := m["id"].(string)
		l, _ := m["label"].(string)
		if !stageIDRe.MatchString(id) || label(l) == "" || len(out) == maxStages {
			return defaultStages
		}
		out = append(out, stage{id, label(l)})
	}
	if len(out) == 0 {
		return defaultStages
	}
	return out
}

// responseRow is one response as lst_responses and lst_enquiries hold it.
type responseRow struct {
	ID           int64  `json:"id"`
	SubmissionID string `json:"submission_id"`
	FormSlug     string `json:"form_slug"`
	Stage        string `json:"stage"`
	Note         string `json:"note"`
	FileField    string `json:"file_field"`
	ReceivedAt   string `json:"received_at"`
	Declined     bool   `json:"declined"`
}

// responsesBox is the result of responsesSQL: the entry and its rows, with the
// reader's digest preference (empty mode = none stored).
type responsesBox struct {
	Name string        `json:"name"`
	Mode string        `json:"mode"`
	Hour int           `json:"hour"`
	Rows []responseRow `json:"rows"`
}

// responsesSQL reads the responses to entry $2 for the holder of an approved
// submission claim $1 on it, newest first; null for anyone else.
const responsesSQL = `SELECT CASE WHEN EXISTS (SELECT 1 FROM lst_claims k WHERE k.entity_id = $2::text AND k.contributor_id = $1::bigint AND k.method = 'submission' AND k.status = 'approved')
 THEN jsonb_build_object('name', COALESCE((SELECT e.name FROM lst_entries e WHERE e.entity_id = $2::text), ''),
  'mode', COALESCE((SELECT d.mode FROM lst_digest_prefs d WHERE d.contributor_id = $1::bigint), ''),
  'hour', COALESCE((SELECT d.hour FROM lst_digest_prefs d WHERE d.contributor_id = $1::bigint), 8),
  'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', q.enquiry_id, 'submission_id', q.submission_id, 'form_slug', q.form_slug, 'stage', q.stage,
    'note', q.note, 'file_field', q.file_field, 'received_at', q.received_at, 'declined', q.declined_at IS NOT NULL) ORDER BY q.received_at DESC, q.enquiry_id DESC)
   FROM (SELECT r.*, n.submission_id, n.form_slug FROM lst_responses r JOIN lst_enquiries n ON n.id = r.enquiry_id
    WHERE r.entity_id = $2::text ORDER BY r.received_at DESC, r.enquiry_id DESC LIMIT 100) q), '[]'::jsonb))
 ELSE 'null'::jsonb END`

// responsesView sets lst["responses"], the responses to one entry of the
// signed-in contributor. For an entry that is not theirs it sets the "gone"
// message and no table. It only reads; applicant names come from core's
// submissions within a small budget and are never stored.
func responsesView(lst map[string]any, s settings, me *contributor, entityID string, words map[string]string, stages []stage, path string) bool {
	var found *responsesBox
	if err := dbJSON(responsesSQL, &found, me.ID, entityID); err != nil && err != errNoRows {
		return false
	}
	if found == nil {
		lst["message"] = words["gone"]
		return true
	}
	box := *found
	b, _ := lst["b"].(string)
	c, _ := lst["c"].(string)
	names, gone := responseNames(box.Rows)
	first := stages[0].ID
	labels := map[string]string{"declined": words["resp_declined"]}
	for _, st := range stages {
		labels[st.ID] = st.Label
	}
	items := make([]map[string]any, 0, len(box.Rows))
	for _, r := range box.Rows {
		if gone[r.SubmissionID] { // a full walk did not find it: hidden until the sweep deletes the row
			continue
		}
		id := strconv.FormatInt(r.ID, 10)
		cur := r.Stage
		if cur == "" {
			cur = first
		}
		received, _ := time.Parse(time.RFC3339, r.ReceivedAt)
		name := names[r.SubmissionID]
		if name == "" {
			name = fmt.Sprintf(words["resp_unknown"], received.UTC().Format("2006-01-02"))
		}
		opts := make([]map[string]any, 0, len(stages)+1)
		known := false
		for _, st := range stages {
			known = known || st.ID == cur
			opts = append(opts, map[string]any{"v": st.ID, "l": st.Label, "on": st.ID == cur})
		}
		if !known { // a stage the prop no longer lists (declined, or a renamed one)
			opts = append(opts, map[string]any{"v": cur, "l": stageLabel(labels, cur), "on": true})
		}
		act := func(a string) string { return dashBase + responsesPathFmt + id + "/" + a }
		it := map[string]any{
			"name": name, "applied": appliedWords(received, words), "stage": stageLabel(labels, cur), "stages": opts, "note": r.Note,
			"stage_action": act("stage"), "note_action": act("note"), "declined": r.Declined,
		}
		if !r.Declined {
			it["decline_action"] = act("decline")
		}
		if r.FileField != "" {
			it["link_action"] = act("link")
		}
		items = append(items, it)
	}
	mode := box.Mode
	if mode == "" {
		mode = s.ResponseDigest
	}
	hours := make([]map[string]any, 24)
	for h := range hours {
		hours[h] = map[string]any{"v": strconv.Itoa(h), "l": fmt.Sprintf("%02d:00", h), "on": h == box.Hour}
	}
	rb := map[string]any{
		"title": fmt.Sprintf(words["resp_title"], plainText(box.Name, false)), "back_href": path, "b": b, "c": c, "rows": items,
		"col_name": words["resp_col_name"], "col_applied": words["resp_col_applied"], "col_stage": words["resp_col_stage"],
		"file": words["resp_file"], "note_label": words["resp_note"], "save": words["resp_save"], "decline": words["resp_decline"],
		"back": words["resp_back"], "empty": words["resp_empty"], "export": words["resp_export"],
		"csv_href":     dashBase + "/responses.csv?e=" + entityID,
		"digest_label": words["resp_digest"], "hour_label": words["resp_hour"], "digest_action": dashBase + responsesPathFmt + "all/digest",
		"modes": []map[string]any{
			{"v": "instant", "l": words["resp_instant"], "on": mode != "daily"},
			{"v": "daily", "l": words["resp_daily"], "on": mode == "daily"},
		},
		"hours": hours,
	}
	lst["responses"] = rb
	return true
}

func stageLabel(labels map[string]string, id string) string {
	if l, ok := labels[id]; ok {
		return l
	}
	return id
}

// appliedWords is how long ago a response arrived: "today" or "N days".
func appliedWords(t time.Time, words map[string]string) string {
	days := int(now().Sub(t).Hours() / 24)
	if days <= 0 {
		return words["resp_today"]
	}
	return fmt.Sprintf(words["resp_days"], days)
}

// responseNames reads the sender names of the rows from core, per form, within
// the view's budget. A name not found stays missing. gone holds the ids a
// complete, error-free walk of their form did not find: the submission is
// purged, so the row is hidden and the sweep deletes it.
func responseNames(rows []responseRow) (names map[string]string, gone map[string]bool) {
	byForm := map[string][]string{}
	for _, r := range rows {
		byForm[r.FormSlug] = append(byForm[r.FormSlug], r.SubmissionID)
	}
	deadline := now().Add(responsesBudget)
	names, gone = map[string]string{}, map[string]bool{}
	for form, ids := range byForm {
		found, complete, err := findSubmissions(form, ids, responsesPages, deadline)
		for id, sub := range found {
			names[id] = fieldText(sub.Data, "name", false, 80)
		}
		if err != nil || !complete {
			continue
		}
		for _, id := range ids {
			if _, ok := found[id]; !ok {
				gone[id] = true
			}
		}
	}
	return names, gone
}
