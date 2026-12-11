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
}

const maxHits = 20

// hitsText is "booking 10:00-11:00; block 12:00-13:00" in the site's time zone.
func hitsText(hits []cellHit, loc *time.Location) string {
	parts := make([]string, 0, len(hits))
	for i, h := range hits {
		if i == maxHits {
			break
		}
		first, err1 := time.Parse(time.RFC3339, h.First)
		end, err2 := time.Parse(time.RFC3339, h.End)
		if err1 != nil || err2 != nil {
			parts = append(parts, h.Kind)
			continue
		}
		parts = append(parts, h.Kind+" "+first.In(loc).Format("15:04")+"-"+end.In(loc).Format("15:04"))
	}
	return strings.Join(parts, "; ")
}

// freeCellCond is the free-cell rule of the contract (section 9, plus this
// part's time_off_id): a free cell may be taken over by the statement that
// needs it. Bookings, blocks and time off keep expires_at NULL, so their cells
// are never free.
const freeCellCond = `sbk_cells.booking_id IS NULL AND sbk_cells.block_id IS NULL AND sbk_cells.time_off_id IS NULL AND sbk_cells.expires_at <= now()`

// liveHitsCTE lists what is in the way: the live cells of the owners in own
// (kind, id) inside w (s, e), grouped per parent. Statements that occupy cells
// share it and take only when it is empty.
const liveHitsCTE = `hit AS (SELECT c.owner_kind, c.owner_id, min(c.cell_start) AS first, max(c.cell_start) + interval '5 minutes' AS e,
   CASE WHEN c.booking_id IS NOT NULL THEN 'booking' WHEN c.block_id IS NOT NULL THEN 'block'
        WHEN c.time_off_id IS NOT NULL THEN 'time_off' ELSE 'hold' END AS kind,
   COALESCE(c.booking_id, c.block_id, c.time_off_id, c.hold_id) AS ref
 FROM sbk_cells c JOIN own ON c.owner_kind = own.kind AND c.owner_id = own.id, w
 WHERE c.cell_start >= w.s AND c.cell_start < w.e
   AND NOT (c.booking_id IS NULL AND c.block_id IS NULL AND c.time_off_id IS NULL AND COALESCE(c.expires_at <= now(), false))
 GROUP BY 1, 2, 5, 6 ORDER BY 3 LIMIT 20)`
