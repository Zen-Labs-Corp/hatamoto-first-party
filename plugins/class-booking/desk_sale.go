package main

import (
	"net/http"
	"regexp"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("POST /admin/customers/{id}/purchases", serveDeskSale) }

// deskKeyRe is a desk sale key: the page makes one per sale, so a repeated
// click or a retry records one purchase.
var deskKeyRe = regexp.MustCompile(`^[A-Za-z0-9-]{16,64}$`)

// deskSaleSQL sells a pack or an intro offer at the desk, paid in cash or by
// card: one paid purchase with the product's price, credits and validity as
// they are now, and one +credits ledger row expiring paid_at + validity. A
// repeated key answers the purchase it made and settles nothing. A membership
// or a drop-in is not sold here, and an intro only to a customer pay's
// introUsedSQL allows (it reads the customer as $2), or whose open desk booking
// names this intro and who has not bought one yet (the walk-in that promised it).
//
// A new sale also pays the customer's open desk bookings (source desk, no
// purchase yet) that are attended, or booked and not over: bookings naming the
// sold product first, then earliest first, at most as many attendees as the credits sold (a party booking takes one
// credit per attendee and stops the run when it does not fit; an intro, which
// is for one person, settles single bookings only).
// A booking is settled only within the validity of the lot (the usableLotSQL
// rule) and when the product applies to all classes or the booking names it
// (the category of the class is not known here). Each settled booking gets
// the purchase, a -attendee_count 'booking' ledger row and a desk_paid audit row, and spend_seq
// moves once when any was settled. The rows are locked in the same statement.
// No receipt mail is queued.
// $1 product, $2 customer, $3 method, $4 desk key, $5 actor role, $6 actor id.
const deskSaleSQL = `WITH c AS (SELECT id FROM cb_customers WHERE id = $2::bigint AND anonymised_at IS NULL),
 pr AS (SELECT id, kind, price_cents, currency, credits, validity_days, applies_to FROM cb_products
   WHERE id = $1::bigint AND active AND kind IN ('pack', 'intro') AND applies_to NOT LIKE 'room:%' AND applies_to <> 'kind:day'),
 old AS (SELECT id FROM cb_purchases WHERE desk_key = $4::text),
 intro AS (SELECT ` + introUsedSQL + ` AS used,
   (EXISTS (SELECT 1 FROM cb_bookings pb JOIN cb_sessions ps ON ps.id = pb.session_id WHERE pb.customer_id = $2::bigint
       AND pb.source = 'desk' AND pb.purchase_id IS NULL AND pb.desk_product_id = $1::bigint
       AND (pb.status = 'attended' OR (pb.status = 'booked' AND ps.ends_at > now())))
    AND NOT EXISTS (SELECT 1 FROM cb_purchases ip JOIN cb_products ipr ON ipr.id = ip.product_id WHERE ip.customer_id IN ` + sameCustomerSQL + `
       AND ipr.kind = 'intro' AND (ip.status IN ('paid', 'refunded') OR (ip.status = 'pending' AND ip.created_at > now() - interval '35 minutes')))) AS promised),
 why AS (SELECT CASE WHEN EXISTS (SELECT 1 FROM old) THEN 'already' WHEN NOT EXISTS (SELECT 1 FROM c) THEN 'customer'
   WHEN NOT EXISTS (SELECT 1 FROM pr) THEN 'product'
   WHEN (SELECT kind FROM pr) = 'intro' AND (SELECT used FROM intro) AND NOT (SELECT promised FROM intro) THEN 'intro' ELSE 'ok' END AS reason),
 p AS (INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, paid_at, credits, validity_days, desk_key)
   SELECT $2::bigint, pr.id, pr.price_cents, pr.currency, $3::text, 'paid', now(), pr.credits, pr.validity_days, $4::text FROM pr
   WHERE (SELECT reason FROM why) = 'ok' ON CONFLICT (desk_key) WHERE desk_key IS NOT NULL DO NOTHING
   RETURNING id, paid_at, credits, validity_days, amount_cents, currency),
 x AS (SELECT p.*, CASE WHEN p.validity_days IS NULL THEN NULL ELSE p.paid_at + make_interval(days => p.validity_days) END AS exp FROM p),
 k AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, expires_at)
   SELECT $2::bigint, x.credits, 'purchase', x.id, x.exp FROM x RETURNING id),
 cand AS (SELECT b.id, b.attendee_count, (b.desk_product_id IS NOT DISTINCT FROM $1::bigint) AS named, b.starts_at
   FROM cb_bookings b JOIN cb_sessions s ON s.id = b.session_id, x
   WHERE b.customer_id = $2::bigint AND b.source = 'desk' AND b.purchase_id IS NULL
     AND (b.status = 'attended' OR (b.status = 'booked' AND s.ends_at > now()))
     AND ((SELECT applies_to FROM pr) = 'all' OR b.desk_product_id = $1::bigint)
     AND (x.exp IS NULL OR b.starts_at < x.exp)
     AND ((SELECT kind FROM pr) <> 'intro' OR b.attendee_count = 1)
   ORDER BY named DESC, b.starts_at, b.id FOR UPDATE OF b),
 ob AS (SELECT id, attendee_count FROM (SELECT cand.id, cand.attendee_count, sum(cand.attendee_count) OVER (ORDER BY cand.named DESC, cand.starts_at, cand.id) AS run FROM cand) w
   WHERE run <= (SELECT COALESCE(credits, 1) FROM x)),
 kb AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, booking_id, expires_at)
   SELECT $2::bigint, -ob.attendee_count, 'booking', x.id, ob.id, x.exp FROM ob, x RETURNING id),
 ub AS (UPDATE cb_bookings SET purchase_id = (SELECT id FROM x), updated_at = now() WHERE id IN (SELECT id FROM ob) RETURNING id),
 sq AS (UPDATE cb_customers SET spend_seq = spend_seq + 1 WHERE id = $2::bigint AND EXISTS (SELECT 1 FROM ub) RETURNING id),
 au AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id, detail)
   SELECT $5::text, $6::text, 'desk_sale', 'purchase', p.id, $3::text || ' ' || p.amount_cents || ' ' || p.currency FROM p RETURNING id),
 ap AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id, detail)
   SELECT $5::text, $6::text, 'desk_paid', 'booking', ub.id, $3::text || ' sale' FROM ub RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM p) THEN 'ok' WHEN (SELECT reason FROM why) = 'ok' THEN 'already' ELSE (SELECT reason FROM why) END,
  'purchase_id', COALESCE((SELECT id FROM p), (SELECT id FROM old)), 'settled', (SELECT count(*) FROM ub))`

// purchaseByKeySQL finds the purchase a desk key made, in a fresh snapshot.
const purchaseByKeySQL = `SELECT to_jsonb((SELECT id FROM cb_purchases WHERE desk_key = $1::text))`

// serveDeskSale is POST /admin/customers/{id}/purchases {product_id, method,
// desk_key}.
func serveDeskSale(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	var body struct {
		ProductID int64  `json:"product_id"`
		Method    string `json:"method"`
		DeskKey   string `json:"desk_key"`
	}
	if !ok || !decodeBody(r, &body) || body.ProductID < 1 || body.ProductID > maxID ||
		(body.Method != "cash" && body.Method != "card") || !deskKeyRe.MatchString(body.DeskKey) {
		return badRequest()
	}
	role, user := actor(r)
	var out struct {
		Reason     string `json:"reason"`
		PurchaseID *int64 `json:"purchase_id"`
		Settled    int    `json:"settled"`
	}
	if err := dbJSON(deskSaleSQL, &out, body.ProductID, id, body.Method, body.DeskKey, role, user); err != nil {
		logStep("desk sale", err)
		return unavailable()
	}
	switch out.Reason {
	case "ok":
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "purchase_id": out.PurchaseID, "settled": out.Settled})
	case "already":
		if out.PurchaseID == nil { // the click that made it committed after this statement began
			if err := dbJSON(purchaseByKeySQL, &out.PurchaseID, body.DeskKey); err != nil {
				logStep("desk sale", err)
				return unavailable()
			}
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "already": true, "purchase_id": out.PurchaseID})
	case "customer":
		return failReply(http.StatusNotFound, "not found")
	case "product":
		return failReply(http.StatusBadRequest, "Only an active pack or intro offer can be sold at the desk.")
	case "intro":
		return failReply(http.StatusConflict, "The intro offer is for first visits only.")
	}
	return unavailable()
}
