package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("POST /admin/sessions/{id}/cancel", serveStudioCancel) }

// studioCancelSQL cancels a class and everything booked on it, in one
// statement. $1 session, $2 actor role, $3 actor id.
//
// The bookings are read as they were before the update (old), so a mail goes
// to the booked ones and not to a held place nobody confirmed. A booking that
// spent a class (a card payment, or a drop-in, intro or pack credit: it has a
// net negative ledger row) gets one new row on the same purchase with the
// same expiry that gives back the net it spent (one per attendee), unless the purchase was refunded. An unpaid desk booking and a
// membership booking get none. A booking the plan covered (ids) gets its days
// back from allowanceReturnSQL, as a plan row, never as a session credit. The waitlist is emptied. Cancelling again changes nothing.
const studioCancelSQL = `WITH old AS (SELECT id, status FROM cb_bookings WHERE session_id = $1::bigint AND status IN ('held', 'booked')),
 u AS (UPDATE cb_sessions SET status = 'cancelled', cancelled_at = now(), updated_at = now(), claim_seq = claim_seq + 1
        WHERE id = $1::bigint AND status = 'scheduled' RETURNING id),
 b AS (UPDATE cb_bookings x SET status = 'cancelled_by_studio', cancelled_at = now(), updated_at = now()
        WHERE x.id IN (SELECT id FROM old) AND EXISTS (SELECT 1 FROM u) AND x.status IN ('held', 'booked') RETURNING x.id, x.customer_id, x.purchase_id, x.allowance_used),
 k AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, booking_id, expires_at)
        SELECT b.customer_id, -(SELECT sum(c.delta) FROM cb_credits c WHERE c.booking_id = b.id AND c.kind = 'session'), 'session_cancelled', b.purchase_id, b.id,
               (SELECT c.expires_at FROM cb_credits c WHERE c.booking_id = b.id AND c.kind = 'session' AND c.reason = 'booking' ORDER BY c.id DESC LIMIT 1)
          FROM b JOIN cb_purchases pu ON pu.id = b.purchase_id AND pu.status <> 'refunded'
         WHERE (SELECT COALESCE(sum(c.delta), 0) FROM cb_credits c WHERE c.booking_id = b.id AND c.kind = 'session') < 0 RETURNING id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'session_cancelled', b.id FROM b JOIN old ON old.id = b.id WHERE old.status = 'booked'
        ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id),
 w AS (DELETE FROM cb_waitlist WHERE session_id IN (SELECT id FROM u) RETURNING id),
 a AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id) SELECT $2::text, $3::text, 'session_cancel', 'session', id FROM u RETURNING id)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM cb_sessions WHERE id = $1::bigint), 'cancelled', EXISTS (SELECT 1 FROM u),
  'bookings', (SELECT count(*) FROM b), 'credits', (SELECT count(*) FROM k), 'mails', (SELECT count(*) FROM q),
  'ids', COALESCE((SELECT jsonb_agg(id) FROM b WHERE allowance_used > 0), '[]'::jsonb))`

// serveStudioCancel is POST /admin/sessions/{id}/cancel (owner and editor).
func serveStudioCancel(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return badRequest()
	}
	var out struct {
		Found     bool    `json:"found"`
		Cancelled bool    `json:"cancelled"`
		Bookings  int     `json:"bookings"`
		Credits   int     `json:"credits"`
		Mails     int     `json:"mails"`
		IDs       []int64 `json:"ids"`
	}
	if err := dbJSON(studioCancelSQL, &out, id, r.User.Role, r.User.ID); err != nil {
		return writeError(err)
	}
	returnAllowances(out.IDs) // a covered day goes back to the plan, never to the session credits
	switch {
	case !out.Found:
		return failReply(http.StatusNotFound, "not found")
	case !out.Cancelled:
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "cancelled": false, "already": true})
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "cancelled": true, "bookings": out.Bookings, "credits": out.Credits, "mails": out.Mails})
}
