package main

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("POST /admin/blocks", serveBlockCreate)
	adminRoute("POST /admin/blocks/{id}/delete", serveBlockDelete)
}

// maxBlockTables is the most tables one block request names.
const maxBlockTables = 50

// lastBlockMinute is the latest end of a block that runs past midnight (08:00),
// as the cells the booking engine reads end at 08:00 of the next day.
const lastBlockMinute = 8 * 60

// insertBlocksSQL blocks tables for [$2, $3) with the reason $4 ($1 the table
// ids as JSON). Nothing is inserted when a table is unknown or a live claim of
// a booking or an unexpired hold overlaps the span on any of them; the answer
// lists the tables that clash. Blocks do not look at area holds: a block on a
// table of a held area changes nothing for the enquiry.
const insertBlocksSQL = `WITH want AS (SELECT DISTINCT x::bigint AS id FROM jsonb_array_elements_text($1::jsonb) AS x),
known AS (SELECT t.id, t.label FROM want JOIN tb_tables t ON t.id = want.id),
clash AS (SELECT DISTINCT k.label FROM known k JOIN tb_table_claims c ON c.table_id = k.id
  WHERE c.slot_at < $3::timestamptz AND c.slot_at + interval '15 minutes' > $2::timestamptz
    AND (c.booking_id IS NOT NULL OR c.expires_at > now())),
ins AS (INSERT INTO tb_table_blocks (table_id, starts_at, ends_at, reason)
  SELECT k.id, $2::timestamptz, $3::timestamptz, $4::text FROM known k
  WHERE NOT EXISTS (SELECT 1 FROM clash) AND (SELECT count(*) FROM known) = (SELECT count(*) FROM want) RETURNING 1)
SELECT jsonb_build_object('wanted', (SELECT count(*) FROM want), 'known', (SELECT count(*) FROM known),
  'created', (SELECT count(*) FROM ins), 'conflicts', COALESCE((SELECT jsonb_agg(label ORDER BY label) FROM clash), '[]'::jsonb))`

// deleteBlockSQL removes one block ($1 its id).
const deleteBlockSQL = `WITH d AS (DELETE FROM tb_table_blocks WHERE id = $1::bigint RETURNING 1)
SELECT jsonb_build_object('deleted', (SELECT count(*) FROM d))`

// serveBlockCreate is POST /admin/blocks {"table_ids", "date", "from", "to",
// "reason"}: take tables off the book for a span of one local day (or an
// evening that runs to 08:00 the next day). It answers 409 with the labels of
// the tables that have a live booking or hold in the span, and creates
// nothing then. A hold computed just before the block can still win; staff see
// it on the timeline.
func serveBlockCreate(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in struct {
		TableIDs []int64 `json:"table_ids"`
		Date     string  `json:"date"`
		From     string  `json:"from"`
		To       string  `json:"to"`
		Reason   string  `json:"reason"`
	}
	if !decodeBody(r, &in) {
		return badRequest()
	}
	day, ok := parseDate(in.Date)
	from, ok1 := minutes(in.From)
	to, ok2 := minutes(in.To)
	in.Reason = strings.TrimSpace(in.Reason)
	if !ok || !ok1 || !ok2 || len(in.TableIDs) < 1 || len(in.TableIDs) > maxBlockTables || !validNote(in.Reason, 80) || to == from ||
		(to < from && to > lastBlockMinute) || slices.ContainsFunc(in.TableIDs, func(id int64) bool { return !validID(id) }) {
		return badRequest()
	}
	s, err := readEngineSettings()
	if err != nil {
		logStep("desk_block", err)
		return unavailable()
	}
	starts := time.Date(day.Y, day.M, day.D, from/60, from%60, 0, 0, s.Loc)
	end := day
	if to < from {
		end = day.addDays(1)
	}
	ends := time.Date(end.Y, end.M, end.D, to/60, to%60, 0, 0, s.Loc)
	var out struct {
		Wanted    int      `json:"wanted"`
		Known     int      `json:"known"`
		Created   int      `json:"created"`
		Conflicts []string `json:"conflicts"`
	}
	if err := dbJSON(insertBlocksSQL, &out, jsonText(in.TableIDs), starts.UTC().Format(time.RFC3339), ends.UTC().Format(time.RFC3339), in.Reason); err != nil {
		logStep("desk_block", err)
		return unavailable()
	}
	switch {
	case out.Known != out.Wanted:
		return failReply(http.StatusBadRequest, "unknown table")
	case len(out.Conflicts) > 0:
		return jsonReply(http.StatusConflict, map[string]any{"ok": false, "error": "booked", "conflicts": out.Conflicts})
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "created": out.Created})
}

// serveBlockDelete is POST /admin/blocks/{id}/delete.
func serveBlockDelete(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var body struct{}
	if r.Body != "" && !decodeBody(r, &body) {
		return badRequest()
	}
	var out struct {
		Deleted int `json:"deleted"`
	}
	if err := dbJSON(deleteBlockSQL, &out, id); err != nil {
		logStep("desk_block_delete", err)
		return unavailable()
	}
	if out.Deleted == 0 {
		return failReply(http.StatusNotFound, "not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
