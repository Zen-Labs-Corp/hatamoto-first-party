package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("POST /admin/bookings/{id}/paid", serveDeskPaid) }

// deskPaidSQL records that a desk booking was paid at the desk, in one
// statement: a paid purchase of the product the booking names (desk_product_id,
// active or archived: the customer was promised it; an intro owes the intro,
// and it is not checked again for a first visit, because the attended booking
// itself makes the intro used), else the desk drop-in (the same pick as the
// roster's price and pay's lowestDropIn: lowest price, then lowest id); amount,
// currency, credits and validity come from the product, never from the
// request. The ledger gets a +credits purchase and a -N booking row of that
// purchase (a drop-in nets nothing for the customer; an intro leaves the rest
// of its credits; a booking for N people owes N times the price and gets N
// credits and a -N row; a booking that spent a lot is what the studio-cancel and
// cancel rules refund), and the booking gets its purchase_id. The booking row is locked first, so
// two clicks at once make one purchase. An anonymised customer's booking is
// not found, as in the customer detail. The source stays 'desk'.
// $1 booking, $2 method (cash or card), $3 actor role, $4 actor id.
const deskPaidSQL = `WITH bk AS (SELECT b.id, b.customer_id, b.desk_product_id, b.attendee_count AS n FROM cb_bookings b JOIN cb_customers c ON c.id = b.customer_id AND c.anonymised_at IS NULL
   WHERE b.id = $1::bigint AND b.room_id IS NULL AND b.source = 'desk' AND b.purchase_id IS NULL AND b.status IN ('booked', 'attended') FOR UPDATE OF b),
 pr AS (SELECT id, price_cents, currency, validity_days, COALESCE(credits, 1) AS credits FROM cb_products
   WHERE id = (SELECT desk_product_id FROM bk) OR (kind = 'drop-in' AND active AND applies_to NOT LIKE 'room:%' AND applies_to <> 'kind:day')
   ORDER BY (id IS NOT DISTINCT FROM (SELECT desk_product_id FROM bk)) DESC, price_cents, id LIMIT 1),
 p AS (INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, paid_at, credits, validity_days)
   SELECT bk.customer_id, pr.id, pr.price_cents * bk.n, pr.currency, $2::text, 'paid', now(), pr.credits * bk.n, pr.validity_days FROM bk, pr
   RETURNING id, customer_id, paid_at, validity_days, amount_cents, currency, credits),
 x AS (SELECT p.*, CASE WHEN p.validity_days IS NULL THEN NULL ELSE p.paid_at + make_interval(days => p.validity_days) END AS exp FROM p),
 k AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, booking_id, expires_at)
   SELECT x.customer_id, x.credits, 'purchase', x.id, NULL, x.exp FROM x
   UNION ALL SELECT x.customer_id, -(SELECT n FROM bk), 'booking', x.id, $1::bigint, x.exp FROM x RETURNING id),
 u AS (UPDATE cb_bookings SET purchase_id = (SELECT id FROM p), updated_at = now() WHERE id = $1::bigint AND EXISTS (SELECT 1 FROM p) RETURNING id),
 sq AS (UPDATE cb_customers SET spend_seq = spend_seq + 1 WHERE id = (SELECT customer_id FROM p) RETURNING id),
 au AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id, detail)
   SELECT $3::text, $4::text, 'desk_paid', 'booking', $1::bigint, $2::text || ' ' || x.amount_cents || ' ' || x.currency FROM x RETURNING id)
SELECT jsonb_build_object('done', EXISTS (SELECT 1 FROM u), 'found', EXISTS (SELECT 1 FROM cb_bookings b JOIN cb_customers c ON c.id = b.customer_id
    WHERE b.id = $1::bigint AND b.room_id IS NULL AND c.anonymised_at IS NULL),
  'no_product', NOT EXISTS (SELECT 1 FROM pr),
  'status', COALESCE((SELECT status FROM cb_bookings WHERE id = $1::bigint), ''),
  'paid', COALESCE((SELECT purchase_id IS NOT NULL FROM cb_bookings WHERE id = $1::bigint), false),
  'source', COALESCE((SELECT source FROM cb_bookings WHERE id = $1::bigint), ''))`

// deskPaid is what deskPaidSQL answers.
type deskPaid struct {
	Done      bool   `json:"done"`
	Found     bool   `json:"found"`
	NoProduct bool   `json:"no_product"`
	Status    string `json:"status"`
	Paid      bool   `json:"paid"`
	Source    string `json:"source"`
}

// serveDeskPaid is POST /admin/bookings/{id}/paid {method: cash|card}.
func serveDeskPaid(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var body struct {
		Method string `json:"method"`
	}
	if !ok || !decodeBody(r, &body) || (body.Method != "cash" && body.Method != "card") {
		return badRequest()
	}
	role, user := actor(r)
	// A click that waited for another one reads its answer from before that
	// click: one more try sees the booking as it is now.
	for range 2 {
		var res deskPaid
		if err := dbJSON(deskPaidSQL, &res, id, body.Method, role, user); err != nil {
			logStep("desk paid", err)
			return unavailable()
		}
		switch {
		case res.Done:
			return jsonReply(http.StatusOK, map[string]any{"ok": true, "paid": true})
		case !res.Found:
			return failReply(http.StatusNotFound, "not found")
		case res.Source != "desk":
			return failReply(http.StatusConflict, "This booking is not paid at the desk.")
		case res.Status != "booked" && res.Status != "attended":
			return failReply(http.StatusConflict, "This booking is cancelled.")
		case res.Paid:
			return jsonReply(http.StatusOK, map[string]any{"ok": true, "paid": true, "already": true})
		case res.NoProduct:
			return failReply(http.StatusConflict, "Add a drop-in product first.")
		}
	}
	return unavailable()
}
