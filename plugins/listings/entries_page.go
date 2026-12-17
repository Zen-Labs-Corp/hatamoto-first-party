package main

import (
	"strconv"

	"hatamoto.dev/sdk"
)

const (
	entriesLimit  = 50
	renewSoonDays = 7
	defaultSubmit = "/submit"
)

// entriesSQL lists the contributor's entries ($1): the ones they manage (an
// approved claim and an expiry row) and their posts that are not live yet
// (rejected ones for 30 days after the decision). One query, 50 rows at most.
const entriesSQL = `SELECT COALESCE(json_agg(r ORDER BY r.rank, r.sort_at, r.id), '[]'::json) FROM (
 SELECT * FROM (
  SELECT 0 AS rank, x.ends_at::timestamptz AS sort_at, x.entity_id AS id, 'entry' AS kind, COALESCE(e.name, '') AS name, COALESCE(e.path, '') AS path,
   COALESCE(e.status, '') AS status, x.reopen AS reopen, (x.ends_at - (now() AT TIME ZONE 'UTC')::date) AS days_left,
   EXISTS (SELECT 1 FROM lst_pending p WHERE p.entity_id = x.entity_id AND p.state IN ('waiting_review', 'queued', 'ready', 'staged')) AS busy,
   (SELECT count(*) FROM lst_responses r WHERE r.entity_id = x.entity_id) AS responses,
   COALESCE((SELECT sum(o.count) FROM lst_out_clicks o WHERE o.entity_id = x.entity_id), 0) AS clicks,
   EXISTS (SELECT 1 FROM lst_claims k WHERE k.entity_id = x.entity_id AND k.contributor_id = $1::bigint AND k.method = 'submission' AND k.status = 'approved') AS mine
  FROM (SELECT entity_id FROM lst_claims WHERE contributor_id = $1::bigint AND status = 'approved') c
  JOIN lst_entry_expiry x ON x.entity_id = c.entity_id
  LEFT JOIN lst_entries e ON e.entity_id = x.entity_id
  UNION ALL
  SELECT 1, p.created_at, p.id::text, 'post', p.name, '', p.state, '', 0, false, 0, 0, false
  FROM lst_pending p WHERE p.contributor_id = $1::bigint AND p.kind = 'create' AND p.state <> 'published'
   AND (p.state <> 'rejected' OR p.decided_at > now() - interval '30 days')
 ) u LIMIT 50) r`

// managedRow is one row of entriesSQL.
type managedRow struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Path      string `json:"path"`
	Status    string `json:"status"`
	Reopen    string `json:"reopen"`
	DaysLeft  int    `json:"days_left"`
	Busy      bool   `json:"busy"`
	Responses int    `json:"responses"`
	Clicks    int    `json:"clicks"`
	Mine      bool   `json:"mine"`
}

// entriesView sets lst["entries"], the table of the contributor's posted
// entries, and leaves lst alone when there is none. It only reads.
func entriesView(lst map[string]any, key []byte, me *contributor, words map[string]string, submitPath, path string) {
	var rows []managedRow
	if err := dbJSON(entriesSQL, &rows, me.ID); err != nil || len(rows) == 0 {
		return
	}
	b, _ := lst["b"].(string)
	c, _ := lst["c"].(string)
	form := func(id, action string) map[string]any {
		return map[string]any{"action": dashBase + "/entry/" + id + "/" + action, "b": b, "c": c, "label": words["act_"+action]}
	}
	// One balance read for the whole table; an error shows no Feature button.
	featureCredits := func() bool {
		bal, err := ledgerBalance(me.ID, now())
		return err == nil && bal.Feature > 0
	}
	var canFeature *bool
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		it := map[string]any{"name": plainText(r.Name, false), "responses": "-", "clicks": "-", "days": "-"}
		if r.Kind == "entry" {
			live := r.Status == r.Reopen
			it["href"] = sitePath(r.Path)
			it["status"] = words["st_closed"]
			it["responses"] = strconv.Itoa(r.Responses)
			it["clicks"] = strconv.Itoa(r.Clicks)
			if r.Mine {
				it["responses_href"] = path + "?t=" + signView(key, view{K: "responses", E: r.ID, X: now().Add(editViewTTL).Unix()})
			}
			if live {
				it["status"] = words["st_live"]
				it["days"] = strconv.Itoa(max(0, r.DaysLeft))
			}
			switch {
			case r.Busy:
				it["change"] = words["st_change"]
			case live:
				it["edit_href"] = submitPath + "?t=" + signView(key, view{K: "post_edit", E: r.ID, X: now().Add(editViewTTL).Unix()})
				it["close"] = form(r.ID, "close")
				if canFeature == nil {
					ok := featureCredits()
					canFeature = &ok
				}
				if *canFeature {
					it["feature"] = form(r.ID, "feature")
				}
				if r.DaysLeft <= renewSoonDays {
					it["renew"] = form(r.ID, "renew")
				}
			case r.Reopen != "":
				it["renew"] = form(r.ID, "renew")
			}
		} else {
			it["status"] = words[draftWord(r.Status)]
			if r.Status == "draft" {
				it["edit_href"] = submitPath + "?t=" + signView(key, view{K: "post", E: r.ID, X: now().Add(editViewTTL).Unix()})
			}
		}
		items = append(items, it)
	}
	lst["entries"] = map[string]any{
		"title": words["entries_title"], "col_entry": words["col_entry"], "col_status": words["col_status"], "col_days": words["col_days"],
		"col_responses": words["col_responses"], "col_clicks": words["col_clicks"], "act_edit": words["act_edit"], "rows": items,
	}
	if me, ok := lst["me"].(map[string]any); ok {
		me["delete_note"] = words["delete_entries_note"]
	}
}

// draftWord is the word key of the state of a post that is not live yet.
func draftWord(state string) string {
	switch state {
	case "draft":
		return "st_draft"
	case "rejected":
		return "st_rejected"
	}
	return "st_review"
}

// dashSubmitPath is the page that holds the entry form: the submit_path prop.
func dashSubmitPath(b sdk.Block) string {
	if v, ok := b.Content["submit_path"].(string); ok && alertsPathRe.MatchString(v) {
		return v
	}
	return defaultSubmit
}
