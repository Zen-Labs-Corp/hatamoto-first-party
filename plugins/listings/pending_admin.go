package main

import (
	"net/http"
	"strconv"

	"hatamoto.dev/sdk"
)

// postsAdminSQL answers one page of the posts that wait for the owner. $1 is
// the offset. The address is masked in Go.
const postsAdminSQL = `SELECT jsonb_build_object(
 'rows', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', x.id, 'kind', x.kind, 'action', x.action, 'entity_id', coalesce(x.entity_id, ''),
    'name', x.name, 'email', x.email, 'reason', x.reason, 'state', x.state, 'attrs', x.attrs, 'created_at', x.created_at,
    'source', x.source, 'days', x.days, 'schema', x.schema_slug) ORDER BY x.created_at, x.id)
  FROM (SELECT p.*, coalesce(c.email, '') AS email, coalesce(e.pending_id, 0) AS source
        FROM lst_pending p LEFT JOIN lst_contributors c ON c.id = p.contributor_id
        LEFT JOIN lst_entry_expiry e ON e.entity_id = p.entity_id
        WHERE p.state IN ('waiting_review', 'staged') ORDER BY p.created_at, p.id LIMIT 20 OFFSET $1::int) x), '[]'::jsonb),
 'count', (SELECT count(*) FROM lst_pending WHERE state = 'waiting_review'))`

const postReadSQL = `SELECT jsonb_build_object('kind', kind, 'schema', schema_slug, 'name', name, 'attrs', attrs, 'reason', reason, 'state', state)
FROM lst_pending WHERE id = $1::bigint`

const postApproveSQL = `UPDATE lst_pending SET state = 'queued', decided_by = $2::text, decided_at = now(), updated_at = now()
WHERE id = $1::bigint AND state = 'waiting_review'`

const postStageSQL = `UPDATE lst_pending SET state = 'staged', decided_by = $2::text, updated_at = now()
WHERE id = $1::bigint AND state IN ('waiting_review', 'staged')`

const postRejectSQL = `UPDATE lst_pending SET state = 'rejected', decided_by = $2::text, decided_at = now(), updated_at = now()
WHERE id = $1::bigint AND state IN ('waiting_review', 'staged')`

// serveSubmissionsAdmin is GET /admin/submissions: the contributors' posts
// with view=posts, else the proposed new entries.
func serveSubmissionsAdmin(r sdk.HTTPRequest) sdk.HTTPResponse {
	if queryValue(r, "view") == "posts" {
		return servePendingAdmin(r)
	}
	return serveBizAdmin(r)
}

// serveSubmissionsAction is POST /admin/submissions/{id}/{action}: post_*
// actions act on a post (lst_pending id), the others on a submission.
func serveSubmissionsAction(r sdk.HTTPRequest) sdk.HTTPResponse {
	if _, ok := postActions[r.PathValues["action"]]; ok {
		return servePendingAction(r)
	}
	return serveBizAction(r)
}

var postActions = map[string]string{
	"post_approve": postApproveSQL,
	"post_stage":   postStageSQL,
	"post_reject":  postRejectSQL,
}

// postCanQueue reports whether Approve may queue a post: only a create
// held by the standing hold setting or for a link, whose content is predicted
// clean. A link hold with clean content is a new link host: a link the rule
// would not accept never passes the content check.
func postCanQueue(kind, schema, name, reason string, attrs map[string]any) bool {
	return kind == "create" && schema == suggestSchema && (reason == "first_post" || reason == "all_posts" || reason == "link") && waitReason("create", name, attrs, nil, nil) == ""
}

// servePendingAdmin lists the posts that wait for the owner, owner only.
func servePendingAdmin(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	page, msg := pageArg(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var out struct {
		Rows []struct {
			ID        int64          `json:"id"`
			Kind      string         `json:"kind"`
			Action    string         `json:"action"`
			EntityID  string         `json:"entity_id"`
			Name      string         `json:"name"`
			Email     string         `json:"email"`
			Reason    string         `json:"reason"`
			State     string         `json:"state"`
			Attrs     map[string]any `json:"attrs"`
			CreatedAt string         `json:"created_at"`
			Source    int64          `json:"source"`
			Days      int            `json:"days"`
			Schema    string         `json:"schema"`
		} `json:"rows"`
		Count int `json:"count"`
	}
	if err := dbJSON(postsAdminSQL, &out, (page-1)*suggestPage); err != nil {
		return unavailable()
	}
	s := loadSettings()
	rows := make([]map[string]any, 0, len(out.Rows))
	for _, k := range out.Rows {
		canQueue := k.State == "waiting_review" && postCanQueue(k.Kind, k.Schema, k.Name, k.Reason, k.Attrs)
		row := map[string]any{
			"id": k.ID, "kind": k.Kind, "action": k.Action, "name": plainText(k.Name, false), "contributor": maskAddr(k.Email),
			"reason": k.Reason, "state": k.State, "created_at": k.CreatedAt, "attrs": bizAttrRows(s, k.Attrs), "can_queue": canQueue,
		}
		if !canQueue {
			p := stagePayload{K: "post", ID: k.ID, N: k.Name, S: k.Schema, D: k.Days, F: k.Attrs}
			if k.Kind != "create" {
				p = stagePayload{K: "post_edit", ID: k.ID, E: k.EntityID, N: k.Name, O: k.Source, F: k.Attrs}
			}
			if parts, ok := encodePayloadParts(p); ok {
				row["payload"] = parts
			} else {
				row["too_big"] = true
			}
		}
		rows = append(rows, row)
	}
	return jsonReply(http.StatusOK, map[string]any{"rows": rows, "count": out.Count, "page": page, "more": len(out.Rows) == suggestPage})
}

// servePendingAction is POST /admin/submissions/{id}/post_*, owner only:
// approve (queue a clean held post), stage (mark it staged once the owner
// started the run) or reject.
func servePendingAction(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	action := r.PathValues["action"]
	sql, ok := postActions[action]
	if !ok || !alertIDRe.MatchString(r.PathValues["id"]) {
		return plain(http.StatusNotFound, "not found")
	}
	id, _ := strconv.ParseInt(r.PathValues["id"], 10, 64)
	changed := failReply(http.StatusConflict, "This entry changed; reload.")
	if action == "post_approve" {
		var row struct {
			Kind   string         `json:"kind"`
			Schema string         `json:"schema"`
			Name   string         `json:"name"`
			Attrs  map[string]any `json:"attrs"`
			Reason string         `json:"reason"`
			State  string         `json:"state"`
		}
		switch err := dbJSON(postReadSQL, &row, id); {
		case err == errNoRows || (err == nil && row.State != "waiting_review"):
			return changed
		case err != nil:
			return unavailable()
		case !postCanQueue(row.Kind, row.Schema, row.Name, row.Reason, row.Attrs):
			return failReply(http.StatusConflict, "This entry needs Stage for review.")
		}
	}
	switch n, err := dbExecN(sql, id, deciderOf(r.User)); {
	case err != nil:
		return unavailable()
	case n == 0:
		return changed
	}
	if action == "post_reject" {
		if _, err := ledgerReturnForPending(id, now()); err != nil {
			logID("listings ledger return failed", strconv.FormatInt(id, 10))
		}
	}
	state := map[string]string{"post_approve": "queued", "post_stage": "staged", "post_reject": "rejected"}[action]
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "state": state})
}
