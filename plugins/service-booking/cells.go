package main

import (
	"strings"
	"time"
)

// cellHit is one live range of cells in the way of a booking, block or time
// off, for a readable refusal. Kind is booking, hold, block or time_off.
type cellHit struct {
	Kind  string `json:"kind"`
	First string `json:"first"`
	End   string `json:"end"`
	Label string `json:"label"`
}

const maxHits = 20

// hitsText is "booking 10:00-11:00 (Ana); block 12:00-13:00" in the site's time
// zone, each distinct entry once.
func hitsText(hits []cellHit, loc *time.Location) string {
	parts := make([]string, 0, len(hits))
	seen := map[cellHit]bool{}
	for _, h := range hits {
		if len(parts) == maxHits {
			break
		}
		if seen[h] {
			continue
		}
		seen[h] = true
		first, err1 := time.Parse(time.RFC3339, h.First)
		end, err2 := time.Parse(time.RFC3339, h.End)
		if err1 != nil || err2 != nil {
			parts = append(parts, h.Kind)
			continue
		}
		part := h.Kind + " " + first.In(loc).Format("15:04") + "-" + end.In(loc).Format("15:04")
		if h.Label != "" {
			part += " (" + h.Label + ")"
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "; ")
}

// freeCellCond is the free-cell rule of the contract (section 9, plus this
// part's time_off_id): a free cell may be taken over by the statement that
// needs it. Bookings, blocks and time off keep expires_at NULL, so their cells
// are never free.
const freeCellCond = `sbk_cells.booking_id IS NULL AND sbk_cells.block_id IS NULL AND sbk_cells.time_off_id IS NULL AND sbk_cells.expires_at <= now()`

// liveHitsCTE lists what is in the way: the live cells of the owners in own
// (kind, id) inside w (s, e), one row per booking, block, time off or hold,
// with its own time range and a label (client name or block note). Statements that occupy cells
// share it and take only when it is empty.
const liveHitsCTE = `hit AS (SELECT g.kind, COALESCE(b.starts_at, k.starts_at, o.starts_at, g.first) AS first,
   COALESCE(b.ends_at, k.ends_at, o.ends_at, g.e) AS e,
   COALESCE(CASE WHEN g.kind = 'booking' THEN cl.name WHEN g.kind = 'block' THEN k.note END, '') AS label
 FROM (SELECT min(c.cell_start) AS first, max(c.cell_start) + interval '5 minutes' AS e,
   CASE WHEN c.booking_id IS NOT NULL THEN 'booking' WHEN c.block_id IS NOT NULL THEN 'block'
        WHEN c.time_off_id IS NOT NULL THEN 'time_off' ELSE 'hold' END AS kind,
   COALESCE(c.booking_id, c.block_id, c.time_off_id, c.hold_id) AS ref
  FROM sbk_cells c JOIN own ON c.owner_kind = own.kind AND c.owner_id = own.id, w
  WHERE c.cell_start >= w.s AND c.cell_start < w.e
   AND NOT (c.booking_id IS NULL AND c.block_id IS NULL AND c.time_off_id IS NULL AND COALESCE(c.expires_at <= now(), false))
  GROUP BY 3, 4 ORDER BY 1 LIMIT 20) g
 LEFT JOIN sbk_bookings b ON g.kind = 'booking' AND b.id = g.ref
 LEFT JOIN sbk_clients cl ON cl.id = b.client_id
 LEFT JOIN sbk_blocks k ON g.kind = 'block' AND k.id = g.ref
 LEFT JOIN sbk_time_off o ON g.kind = 'time_off' AND o.id = g.ref)`

// occupier describes a parent row (a block or a time off) that takes the cells
// of one owner. cols and vals fill the parent insert; vals may use bid (the
// new id), w (s, e) and the arguments below.
type occupier struct {
	table, seq, refCol, cols, vals string
}

// occupySQL builds the one statement that takes every 5-minute cell of one
// owner between $3 and $4 for a parent row, or takes nothing. $1 is the owner
// kind (staff or resource), $2 the owner id, $3 and $4 the instants, $5 the
// note, $6 who. The answer holds target_ok, the new id and the hits that
// refused it. A cell taken by a concurrent statement leaves the count short,
// and the parent's count check refuses the row.
func occupySQL(o occupier) string {
	return `WITH w AS (SELECT $3::timestamptz AS s, $4::timestamptz AS e),
 own AS (SELECT $1::text AS kind, $2::bigint AS id),
 target AS (SELECT CASE WHEN $1::text = 'staff'
     THEN EXISTS (SELECT 1 FROM sbk_staff WHERE id = $2::bigint AND active)
     ELSE EXISTS (SELECT 1 FROM sbk_resources WHERE id = $2::bigint AND active) END AS ok),
 ` + liveHitsCTE + `,
 ok AS (SELECT 1 AS one FROM target WHERE ok AND NOT EXISTS (SELECT 1 FROM hit)),
 bid AS (SELECT nextval('` + o.seq + `') AS id FROM ok),
 c AS (INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, ` + o.refCol + `)
   SELECT own.kind, own.id, g, bid.id FROM own, bid, w, generate_series(w.s, w.e - interval '5 minutes', interval '5 minutes') g
   ON CONFLICT ON CONSTRAINT sbk_cells_owner_cell DO UPDATE SET ` + o.refCol + ` = EXCLUDED.` + o.refCol + `, hold_id = NULL, expires_at = NULL
     WHERE ` + freeCellCond + `
   RETURNING 1),
 p AS (INSERT INTO ` + o.table + ` (id, ` + o.cols + `, starts_at, ends_at, note, cells_wanted, cells_taken, created_by)
   SELECT bid.id, ` + o.vals + `, w.s, w.e, $5::text, (extract(epoch FROM w.e - w.s) / 300)::int, (SELECT count(*) FROM c), $6::text
   FROM bid, w RETURNING id)
SELECT jsonb_build_object('target_ok', (SELECT ok FROM target), 'id', (SELECT id FROM p),
  'hits', COALESCE((SELECT jsonb_agg(jsonb_build_object('kind', kind, 'first', first, 'end', e, 'label', label) ORDER BY first) FROM hit), '[]'::jsonb))`
}

type occupyOut struct {
	TargetOK bool      `json:"target_ok"`
	ID       *int64    `json:"id"`
	Hits     []cellHit `json:"hits"`
}
