package main

import (
	"encoding/json"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
)

// inWindow reports that the visit is inside the cancellation window: it starts
// in cancel_window_hours or less (or has started). A visit inside it cannot be
// moved online; it can still be cancelled.
func inWindow(start time.Time, set settings) bool {
	return !now().Before(start.Add(-time.Duration(set.CancelWindowHours) * time.Hour))
}

// freeUntil is the last moment a move or a free change is offered.
func freeUntil(start time.Time, set settings) time.Time {
	return start.Add(-time.Duration(set.CancelWindowHours) * time.Hour)
}

// moveSQL moves a confirmed booking in ONE statement, or changes nothing. It
// takes the cells of the new time (a cell that is free, or the booking's own,
// is taken; a cell of anyone else leaves the count short and
// sbk_bookings_all_cells rolls the statement back), deletes the booking's
// other cells, re-times the service lines by position, counts the move,
// resets the reminder and queues the changed mail and the owner notice. The
// booking keeps its ref, secret and person. $1 the booking id, $2 the ranges
// [{k,id,s,e}] of the new time, $3 the lines [{position,starts_at,ends_at,
// resource_id}], $4 the new start, $5 the new end, $6 the moves the caller
// read (a booking that changed meanwhile is left alone; one that has started is not moved), $7 the owner's
// address ("" = none), $8 and $9 the bounds of the arrival window the new time
// lies in (NULL = none: a visit at the business, or a time outside every
// window). The row b is read first in the answer: its lock must be taken
// before u changes the row.
const moveSQL = `WITH b AS (SELECT id, client_id FROM sbk_bookings WHERE id = $1::bigint AND status = 'confirmed' AND moves = $6::int AND starts_at > now() FOR UPDATE),
 r AS (SELECT * FROM jsonb_to_recordset($2::jsonb) AS x(k text, id bigint, s timestamptz, e timestamptz)),
 want AS (SELECT DISTINCT r.k, r.id, g AS c FROM r, b, generate_series(r.s, r.e - interval '5 minutes', interval '5 minutes') g),
 c AS (INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, booking_id)
   SELECT want.k, want.id, want.c, $1::bigint FROM want ORDER BY want.k, want.id, want.c
   ON CONFLICT ON CONSTRAINT sbk_cells_owner_cell DO UPDATE SET booking_id = $1::bigint, hold_id = NULL,
     expires_at = NULL, block_id = NULL, time_off_id = NULL
     WHERE (` + freeCellCond + `) OR sbk_cells.booking_id = $1::bigint
   RETURNING 1),
 del AS (DELETE FROM sbk_cells WHERE booking_id = $1::bigint AND EXISTS (SELECT 1 FROM b)
   AND NOT EXISTS (SELECT 1 FROM want WHERE want.k = sbk_cells.owner_kind AND want.id = sbk_cells.owner_id AND want.c = sbk_cells.cell_start)
   RETURNING 1),
 it AS (UPDATE sbk_booking_items SET starts_at = x.starts_at, ends_at = x.ends_at, resource_id = NULLIF(x.resource_id, 0)
   FROM jsonb_to_recordset($3::jsonb) AS x(position int, starts_at timestamptz, ends_at timestamptz, resource_id bigint)
   WHERE sbk_booking_items.booking_id = $1::bigint AND sbk_booking_items.kind = 'service' AND sbk_booking_items.position = x.position
     AND EXISTS (SELECT 1 FROM b) RETURNING 1),
 u AS (UPDATE sbk_bookings SET starts_at = $4::timestamptz, ends_at = $5::timestamptz, moves = sbk_bookings.moves + 1,
     reminder_queued_at = NULL, window_starts_at = $8::timestamptz, window_ends_at = $9::timestamptz, cells_wanted = (SELECT count(*) FROM want), cells_taken = (SELECT count(*) FROM c), updated_at = now()
   FROM b WHERE sbk_bookings.id = b.id
   RETURNING sbk_bookings.id, sbk_bookings.moves),
 m AS (INSERT INTO sbk_mail_queue (kind, ref, to_email)
   SELECT '` + mailChanged + `', u.id::text || ':' || u.moves, cl.email FROM u, b, sbk_clients cl WHERE cl.id = b.client_id AND cl.email <> ''
   UNION ALL SELECT '` + mailOwner + `', u.id::text || ':moved:' || u.moves, $7::text FROM u WHERE $7::text <> ''
   ON CONFLICT ON CONSTRAINT sbk_mail_queue_kind_ref_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('locked', (SELECT count(*) FROM b), 'id', (SELECT id FROM u), 'moves', (SELECT moves FROM u),
  'mail', (SELECT count(*) FROM m))`

type moveItem struct {
	Position   int    `json:"position"`
	StartsAt   string `json:"starts_at"`
	EndsAt     string `json:"ends_at"`
	ResourceID int64  `json:"resource_id"`
}

// moveBooking moves a confirmed booking to the slot. moved is false when the
// booking is no longer confirmed or has moved since the caller read it
// (nothing is written). A time taken meanwhile is the error for which
// isLostRace is true. win is the arrival window of the new time, nil for none.
func moveBooking(id int64, s slots.Slot, oldMoves int, contact string, win *[2]time.Time) (moved bool, err error) {
	ranges, _ := json.Marshal(rangesOf(s))
	lines := make([]moveItem, 0, len(s.Items))
	for i, it := range s.Items {
		lines = append(lines, moveItem{Position: i + 1, StartsAt: utcText(it.Start), EndsAt: utcText(it.End), ResourceID: it.ResourceID})
	}
	items, _ := json.Marshal(lines)
	var out struct {
		ID *int64 `json:"id"`
	}
	var winStart, winEnd any
	if win != nil {
		winStart, winEnd = utcText(win[0]), utcText(win[1])
	}
	err = dbJSON(moveSQL, &out, id, string(ranges), string(items), utcText(s.Start), utcText(s.Items[len(s.Items)-1].End), oldMoves, contact, winStart, winEnd)
	return out.ID != nil, err
}

// cancelSQL cancels a confirmed booking and the test visits still booked for
// it, and frees their cells, in ONE statement. It queues the cancelled mail
// and the owner notice once. $1 the booking id, $2 the owner's address
// ("" = none), $3 whether the deposit is given back (the cancel is outside
// the window): a paid deposit row then becomes refund_due in the same
// statement, and runRefunds gives the money back after the commit. Outside
// the window the gift voucher value the booking redeemed also goes back: vc
// writes one refund row per voucher (the unique index lets a repeat insert
// nothing) and vb adds it to the balance, in the same statement. Never cash.
// Nothing happens for a booking that is not confirmed or whose start has
// passed.
const cancelSQL = `WITH fam AS (SELECT b.id, b.client_id FROM sbk_bookings b
   WHERE (b.id = $1::bigint AND b.status = 'confirmed' AND b.starts_at > now())
     OR (b.parent_booking_id = $1::bigint AND b.status IN ('held', 'confirmed')
         AND EXISTS (SELECT 1 FROM sbk_bookings q WHERE q.id = $1::bigint AND q.status = 'confirmed' AND q.starts_at > now()))
   ORDER BY b.id FOR UPDATE),
 d AS (DELETE FROM sbk_cells WHERE booking_id IN (SELECT id FROM fam) RETURNING 1),
 u AS (UPDATE sbk_bookings SET status = 'cancelled', cancelled_at = now(), updated_at = now()
   WHERE id IN (SELECT id FROM fam) RETURNING id),
 r AS (UPDATE sbk_payments SET status = 'refund_due', updated_at = now()
   WHERE booking_id = $1::bigint AND kind = 'deposit' AND status = 'paid' AND $3::boolean
     AND EXISTS (SELECT 1 FROM u WHERE u.id = $1::bigint) RETURNING id),
 vc AS (INSERT INTO sbk_voucher_ledger (voucher_id, booking_id, delta_cents, reason, by_role)
   SELECT lg.voucher_id, $1::bigint, sum(-lg.delta_cents), 'refund', 'client' FROM sbk_voucher_ledger lg
   WHERE lg.booking_id = $1::bigint AND lg.reason = 'redeem' AND $3::boolean AND EXISTS (SELECT 1 FROM u WHERE u.id = $1::bigint)
   GROUP BY lg.voucher_id
   ON CONFLICT (voucher_id, booking_id) WHERE reason = 'refund' DO NOTHING RETURNING voucher_id, delta_cents),
 vb AS (UPDATE sbk_vouchers v SET balance_cents = v.balance_cents + vc.delta_cents, updated_at = now() FROM vc
   WHERE v.id = vc.voucher_id RETURNING v.id),
 m AS (INSERT INTO sbk_mail_queue (kind, ref, to_email)
   SELECT '` + mailCancelled + `', $1::text, cl.email FROM fam JOIN sbk_clients cl ON cl.id = fam.client_id
     WHERE fam.id = $1::bigint AND cl.email <> ''
   UNION ALL SELECT '` + mailOwner + `', $1::text || ':cancelled', $2::text FROM fam WHERE fam.id = $1::bigint AND $2::text <> ''
   ON CONFLICT ON CONSTRAINT sbk_mail_queue_kind_ref_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('locked', (SELECT count(*) FROM fam), 'cancelled', (SELECT count(*) FROM u),
  'cells', (SELECT count(*) FROM d), 'mail', (SELECT count(*) FROM m), 'refund_due', (SELECT count(*) FROM r),
  'voucher_credit', (SELECT count(*) FROM vb))`

// cancelBooking cancels the booking and its test visits. cancelled is false
// when the booking was not confirmed (nothing is written). refund marks the
// paid deposit to be given back.
func cancelBooking(id int64, contact string, refund bool) (cancelled bool, err error) {
	var out struct {
		Cancelled int `json:"cancelled"`
	}
	err = dbJSON(cancelSQL, &out, id, contact, refund)
	return out.Cancelled > 0, err
}
