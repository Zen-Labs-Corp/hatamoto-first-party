package main

import (
	"net/http"
	"time"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("GET /admin/bookings", serveBookingsDay)
	adminRoute("POST /admin/bookings/{id}/no-show", serveNoShow)
}

// markNoShowSQL sets a confirmed booking whose time has come to no_show. The
// claims and counters stay as they are: a no-show keeps its table for the
// evening. The answer says whether the booking exists, whether this call moved
// it and whether it was a no-show already. $1 the booking id.
const markNoShowSQL = `WITH u AS (UPDATE tb_bookings SET status = 'no_show', no_show_at = now(), updated_at = now()
   WHERE id = $1::bigint AND status = 'confirmed' AND starts_at <= now() RETURNING 1)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM tb_bookings WHERE id = $1::bigint), 'moved', (SELECT count(*) FROM u),
  'was', EXISTS (SELECT 1 FROM tb_bookings WHERE id = $1::bigint AND status = 'no_show'))`

// feeMarked is the reply when the booking is a no-show and nothing was charged.
const feeMarked = "marked"

// serveNoShow is POST /admin/bookings/{id}/no-show {"charge": bool}: the desk
// marks a booking whose time has come as a no-show and, with charge, takes the
// no-show fee the guest agreed to. The owner and an editor may both do it. The
// amount is the booking's own, never a body field.
func serveNoShow(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var body struct {
		Charge bool `json:"charge"`
	}
	if !decodeBody(r, &body) {
		return badRequest()
	}
	var m struct {
		Found bool  `json:"found"`
		Moved int64 `json:"moved"`
		Was   bool  `json:"was"`
	}
	if err := dbJSON(markNoShowSQL, &m, id); err != nil {
		logStep("no_show", err)
		return unavailable()
	}
	if !m.Found {
		return failReply(http.StatusNotFound, "not found")
	}
	if !body.Charge {
		if m.Moved == 0 && !m.Was {
			return jsonReply(http.StatusOK, map[string]string{"status": feeNotAllowed})
		}
		return jsonReply(http.StatusOK, map[string]string{"status": feeMarked})
	}
	res, err := chargeNoShow(id, r.User.Role)
	if err != nil {
		logStep("no_show_charge", err)
	}
	return jsonReply(http.StatusOK, map[string]string{"status": res.Outcome})
}

// maxDayRowsText is the most bookings one day answers; more sets truncated.
const (
	maxDayRowsText = "300"
	maxDayRowsPlus = "301" // one more than shown tells whether there are more
)

// bookingsDaySQL lists the bookings that start in a window ($1 from, $2 to,
// both instants): the money line of the desk and nothing else. No email,
// phone, diet note, Stripe id or checkout URL leaves the database. "chargeable"
// is the rule of claimFeeSQL (a fee row that is settled already is not offered
// again); "refundable" is a paid deposit, prepaid or fee row Stripe can give
// back.
const bookingsDaySQL = `WITH r AS (SELECT b.id, COALESCE(b.ref, '') AS ref, extract(epoch FROM b.starts_at)::bigint AS starts,
     COALESCE(b.name, '') AS name, b.party, b.status, b.pay_kind, b.currency, b.noshow_fee_cents,
     COALESCE(extract(epoch FROM b.cancel_by)::bigint, 0) AS cancel_by, COALESCE(extract(epoch FROM b.cancelled_at)::bigint, 0) AS cancelled_at,
     COALESCE((SELECT jsonb_agg(t.label ORDER BY t.label) FROM tb_tables t WHERE t.id = ANY (b.table_ids)), '[]'::jsonb) AS tables,
     COALESCE((SELECT jsonb_agg(jsonb_build_object('kind', p.kind, 'status', p.status, 'amount', p.amount_cents, 'refunded', p.refunded_cents) ORDER BY p.id)
       FROM tb_payments p WHERE p.booking_id = b.id AND p.status IN ('paid', 'saved', 'refund_due', 'refund_failed', 'refunded', 'requires_action', 'pending')), '[]'::jsonb) AS money,
     COALESCE((SELECT sum(p.amount_cents) FROM tb_payments p WHERE p.booking_id = b.id AND p.status IN ('paid', 'refund_due', 'refund_failed', 'refunded')), 0)::bigint AS paid_cents,
     COALESCE((SELECT sum(p.refunded_cents) FROM tb_payments p WHERE p.booking_id = b.id), 0)::bigint AS refunded_cents,
     (` + chargeableSQL + `
       AND NOT EXISTS (SELECT 1 FROM tb_payments x WHERE x.booking_id = b.id AND x.kind = 'fee' AND x.status NOT IN ('failed', 'expired', 'unsettled'))) AS chargeable,
     EXISTS (SELECT 1 FROM tb_payments p WHERE p.booking_id = b.id AND p.kind IN ('deposit', 'prepaid', 'fee')
       AND p.status IN ('paid', 'refund_failed') AND p.stripe_intent_id IS NOT NULL) AS refundable
   FROM tb_bookings b WHERE b.status IN ('confirmed', 'seated', 'left', 'no_show', 'cancelled') AND b.starts_at >= $1::timestamptz AND b.starts_at < $2::timestamptz
   ORDER BY b.starts_at, b.id LIMIT ` + maxDayRowsPlus + `)
SELECT jsonb_build_object('rows', COALESCE((SELECT jsonb_agg(to_jsonb(x)) FROM (SELECT * FROM r ORDER BY starts, id LIMIT ` + maxDayRowsText + `) x), '[]'::jsonb),
  'truncated', (SELECT count(*) FROM r) > ` + maxDayRowsText + `)`

// serveBookingsDay is GET /admin/bookings?date=YYYY-MM-DD: the bookings of one
// local day (today by default) with their money line, for the desk.
func serveBookingsDay(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := readEngineSettings()
	if err != nil {
		logStep("bookings_day", err)
		return unavailable()
	}
	day := today(s.Loc)
	if raw := dateParam(r); raw != "" {
		d, ok := parseDate(raw)
		if !ok {
			return badRequest()
		}
		day = d
	}
	from := time.Date(day.Y, day.M, day.D, 0, 0, 0, 0, s.Loc)
	next := day.addDays(1)
	to := time.Date(next.Y, next.M, next.D, 0, 0, 0, 0, s.Loc)
	var out struct {
		Rows      []map[string]any `json:"rows"`
		Truncated bool             `json:"truncated"`
	}
	if err := dbJSON(bookingsDaySQL, &out, from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339)); err != nil {
		logStep("bookings_day", err)
		return unavailable()
	}
	for _, row := range out.Rows {
		if starts, ok := row["starts"].(float64); ok {
			row["time"] = time.Unix(int64(starts), 0).In(s.Loc).Format("15:04")
		}
	}
	if out.Rows == nil {
		out.Rows = []map[string]any{}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "date": day.String(), "currency": s.Currency,
		"currency_exp": currencyExp(s.Currency), "rows": out.Rows, "truncated": out.Truncated})
}

// dateParam is the first "date" query value, "" for none.
func dateParam(r sdk.HTTPRequest) string {
	if v := r.Query["date"]; len(v) > 0 {
		return v[0]
	}
	return ""
}
