package main

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const maxReasonRunes = 200

// canMove encodes the status edges of CONTRACT.md section 6 for the status
// route. quoted to quoted is a new quote version (the builder's send path),
// not a move, so it is refused here. msg is a plain sentence for the admin.
func canMove(from, to string, owner bool, reason string) (ok bool, msg string) {
	switch {
	case from == to:
		return false, "The request is already " + to + "."
	case from == "new" && (to == "quoted" || to == "lost"),
		from == "quoted" && (to == "accepted" || to == "lost"),
		from == "accepted" && to == "done":
		return true, ""
	case from == "accepted" && to == "lost":
		if !owner {
			return false, "Only the owner can mark an accepted request lost."
		}
		if strings.TrimSpace(reason) == "" {
			return false, "Give a reason to mark an accepted request lost."
		}
		return true, ""
	}
	return false, "A " + from + " request cannot move to " + to + "."
}

// movesFrom lists the statuses a request can move to for this user.
func movesFrom(status string, owner bool) []string {
	moves := []string{}
	for _, to := range statuses {
		if ok, _ := canMove(status, to, owner, "x"); ok {
			moves = append(moves, to)
		}
	}
	return moves
}

const (
	statusReadSQL = `SELECT COALESCE((SELECT to_jsonb(status) FROM requests WHERE id = $1::bigint), 'null'::jsonb)`
	// statusMoveSQL moves the request only from the status the check was made
	// on, and records the event in the same statement.
	statusMoveSQL = `WITH m AS (UPDATE requests SET status = $3::text,
    lost_reason = CASE WHEN $3::text = 'lost' THEN $4::text ELSE lost_reason END, updated_at = now()
  WHERE id = $1::bigint AND status = $2::text RETURNING id)
INSERT INTO request_events (request_id, from_status, to_status, actor, reason)
SELECT id, $2::text, $3::text, $5::text, $4::text FROM m`
)

// serveRequestStatus is POST /admin/requests/{id}/status.
func serveRequestStatus(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var body struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if msg := decodeBody(r, &body); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	if !validStatus(body.Status) {
		return failReply(http.StatusBadRequest, "unknown status")
	}
	body.Reason = strings.TrimSpace(body.Reason)
	if utf8.RuneCountInString(body.Reason) > maxReasonRunes {
		return failReply(http.StatusBadRequest, "the reason is too long")
	}
	var cur string
	if err := dbJSON(statusReadSQL, &cur, id); err != nil {
		return unavailable()
	}
	if cur == "" {
		return notFound()
	}
	if ok, msg := canMove(cur, body.Status, ownerOnly(r.User), body.Reason); !ok {
		return failReply(http.StatusConflict, msg)
	}
	n, err := dbExecN(statusMoveSQL, id, cur, body.Status, body.Reason, capRunes(r.User.ID, 64))
	if err != nil {
		return unavailable()
	}
	if n == 0 {
		return failReply(http.StatusConflict, "The request changed. Reload and try again.")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": body.Status})
}
