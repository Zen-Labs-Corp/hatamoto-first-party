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
// repeated key answers the purchase it made. A membership or a drop-in is not
// sold here, and an intro only to a customer pay's introUsedSQL allows (it
// reads the customer as $2). No receipt mail is queued.
// $1 product, $2 customer, $3 method, $4 desk key, $5 actor role, $6 actor id.
const deskSaleSQL = `WITH c AS (SELECT id FROM cb_customers WHERE id = $2::bigint AND anonymised_at IS NULL),
 pr AS (SELECT id, kind, price_cents, currency, credits, validity_days FROM cb_products
   WHERE id = $1::bigint AND active AND kind IN ('pack', 'intro') AND applies_to NOT LIKE 'room:%'),
 old AS (SELECT id FROM cb_purchases WHERE desk_key = $4::text),
 intro AS (SELECT ` + introUsedSQL + ` AS used),
 why AS (SELECT CASE WHEN EXISTS (SELECT 1 FROM old) THEN 'already' WHEN NOT EXISTS (SELECT 1 FROM c) THEN 'customer'
   WHEN NOT EXISTS (SELECT 1 FROM pr) THEN 'product' WHEN (SELECT kind FROM pr) = 'intro' AND (SELECT used FROM intro) THEN 'intro' ELSE 'ok' END AS reason),
 p AS (INSERT INTO cb_purchases (customer_id, product_id, amount_cents, currency, method, status, paid_at, credits, validity_days, desk_key)
   SELECT $2::bigint, pr.id, pr.price_cents, pr.currency, $3::text, 'paid', now(), pr.credits, pr.validity_days, $4::text FROM pr
   WHERE (SELECT reason FROM why) = 'ok' ON CONFLICT (desk_key) WHERE desk_key IS NOT NULL DO NOTHING
   RETURNING id, paid_at, credits, validity_days, amount_cents, currency),
 k AS (INSERT INTO cb_credits (customer_id, delta, reason, purchase_id, expires_at)
   SELECT $2::bigint, p.credits, 'purchase', p.id, CASE WHEN p.validity_days IS NULL THEN NULL ELSE p.paid_at + make_interval(days => p.validity_days) END FROM p RETURNING id),
 au AS (INSERT INTO cb_audit (actor_role, actor_id, action, ref_kind, ref_id, detail)
   SELECT $5::text, $6::text, 'desk_sale', 'purchase', p.id, $3::text || ' ' || p.amount_cents || ' ' || p.currency FROM p RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM p) THEN 'ok' WHEN (SELECT reason FROM why) = 'ok' THEN 'already' ELSE (SELECT reason FROM why) END,
  'purchase_id', COALESCE((SELECT id FROM p), (SELECT id FROM old)))`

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
	}
	if err := dbJSON(deskSaleSQL, &out, body.ProductID, id, body.Method, body.DeskKey, role, user); err != nil {
		logStep("desk sale", err)
		return unavailable()
	}
	switch out.Reason {
	case "ok":
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "purchase_id": out.PurchaseID})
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
