package main

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

type blockRow struct {
	OwnerKind string `json:"owner_kind"` // staff or resource
	OwnerID   int64  `json:"owner_id"`
	Date      string `json:"date"`  // local YYYY-MM-DD
	Start     string `json:"start"` // local HH:MM
	End       string `json:"end"`   // local HH:MM, 24:00 allowed
	Note      string `json:"note"`
}

// blockSQL: $1 owner kind, $2 owner id, $3 start, $4 end, $5 note, $6 who.
// A block has one owner, a person or a room.
var blockSQL = occupySQL(occupier{table: "sbk_blocks", seq: "sbk_blocks_id_seq", refCol: "block_id",
	cols: "owner_kind, owner_id", vals: "$1::text, $2::bigint"})

// validNote checks a note of up to 200 characters.
func validNote(s string) bool {
	return utf8.RuneCountInString(s) <= 200 && utf8.ValidString(s) && !hasControl(s)
}

// serveBlockSave is POST /admin/blocks for owner and editor: one person or one
// room is closed for part of one local day, unless something is in the way.
func serveBlockSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	op, in, bad := readOp[blockRow](r)
	if bad != nil {
		return *bad
	}
	if op == "delete" {
		return failReply(http.StatusBadRequest, "use POST /admin/blocks/{id}/delete")
	}
	note := strings.TrimSpace(in.Note)
	day, dayOK := parseDate(in.Date)
	start, startOK := parseClock(in.Start)
	end, endOK := parseClock(in.End)
	switch {
	case in.OwnerKind != "staff" && in.OwnerKind != "resource":
		return failReply(http.StatusBadRequest, "a block is for a person or a room")
	case in.OwnerID < 1:
		return failReply(http.StatusBadRequest, "pick a person or a room")
	case !dayOK:
		return failReply(http.StatusBadRequest, "the date is YYYY-MM-DD")
	case !startOK || !endOK || start >= 1440:
		return failReply(http.StatusBadRequest, "times are HH:MM in steps of 5 minutes")
	case end <= start:
		return failReply(http.StatusBadRequest, "the block ends after it starts")
	case !validNote(note):
		return failReply(http.StatusBadRequest, "the note is up to 200 characters")
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return *bad
	}
	s := localInstant(day, start, set.Loc).UTC()
	e := localInstant(day, end, set.Loc).UTC()
	return occupy(blockSQL, set, in.OwnerKind, in.OwnerID, s.Format(instantLayout), e.Format(instantLayout), note, r.User.ID)
}

const instantLayout = "2006-01-02T15:04:05Z"

// occupy runs an occupation statement and maps its outcome to a reply.
func occupy(sql string, set settings, kind string, id int64, start, end, note, who string) sdk.HTTPResponse {
	var out occupyOut
	err := dbJSON(sql, &out, kind, id, start, end, note, who)
	switch {
	case isLostRace(err):
		return failReply(http.StatusConflict, "just taken, try again")
	case err != nil:
		return unavailable()
	case !out.TargetOK:
		return failReply(http.StatusNotFound, "not found")
	case len(out.Hits) > 0:
		return failReply(http.StatusConflict, "in the way: "+hitsText(out.Hits, set.Loc))
	case out.ID == nil:
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": *out.ID})
}

// serveBlockDelete is POST /admin/blocks/{id}/delete: the block and its cells
// go in one statement.
func serveBlockDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	n, err := dbExecN(`WITH c AS (DELETE FROM sbk_cells WHERE block_id = $1) DELETE FROM sbk_blocks WHERE id = $1`, id)
	switch {
	case err != nil:
		return unavailable()
	case n == 0:
		return failReply(http.StatusNotFound, "not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
