package main

import (
	"fmt"
	"net/http"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("GET /admin/sessions/{id}/roster", serveRoster) }

// deskPriceSQL is what a desk booking owes: the cheapest active drop-in that is
// not for one room, the same pick as pay's lowestDropIn (lowest price, then
// lowest id), so the desk charges what the booked screen told the customer. It
// is the price of a desk booking that names no product; one that names a
// product owes that product's price (desk_cents on its row).
const deskPriceSQL = `SELECT jsonb_build_object('cents', p.price_cents, 'currency', p.currency)
   FROM cb_products p WHERE p.kind = 'drop-in' AND p.active AND p.applies_to NOT LIKE 'room:%' ORDER BY p.price_cents, p.id LIMIT 1`

// rosterSQL is one session, what a desk booking owes and who is on it, in one
// jsonb cell. $1 session. A lot is the credits of the purchase a booking
// spent; an anonymised customer shows no name and no address. Held, booked,
// attended and no-show bookings are listed, cancelled ones are not.
const rosterSQL = `SELECT jsonb_build_object(
 'session', (` + sessionDetailSQL + `),
 'desk_price', (` + deskPriceSQL + `),
 'rows', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY lower(x.name), x.booking_id) FROM (
   SELECT b.id AS booking_id, b.status, b.source, b.first_class, c.id AS customer_id,
     CASE WHEN c.anonymised_at IS NULL THEN c.name ELSE '' END AS name,
     CASE WHEN c.anonymised_at IS NULL THEN c.email ELSE '' END AS email,
     COALESCE(pr.name, '') AS product_name, COALESCE(pr.kind, '') AS product_kind,
     COALESCE((SELECT sum(k.delta) FROM cb_credits k WHERE k.purchase_id = b.purchase_id AND k.kind = 'session'), 0) AS lot_left,
     COALESCE(pu.credits, (SELECT sum(k.delta) FROM cb_credits k WHERE k.purchase_id = b.purchase_id AND k.kind = 'session' AND k.delta > 0), 0) AS lot_credits,
     (b.source = 'membership' AND mp.allowance_count IS NULL) AS unlimited,
     COALESCE(pu.method, '') AS paid_method,
     dp.price_cents AS desk_cents, COALESCE(dp.currency, '') AS desk_currency
   FROM cb_bookings b JOIN cb_customers c ON c.id = b.customer_id
   LEFT JOIN cb_purchases pu ON pu.id = b.purchase_id LEFT JOIN cb_products pr ON pr.id = pu.product_id
   LEFT JOIN cb_memberships mm ON mm.id = b.membership_id LEFT JOIN cb_products mp ON mp.id = mm.product_id
   LEFT JOIN cb_products dp ON dp.id = b.desk_product_id
   WHERE b.session_id = $1::bigint AND b.status IN ('held', 'booked', 'attended', 'no_show')
   ORDER BY lower(c.name), b.id LIMIT 500) x), '[]'::jsonb))`

// deskMoney is a price in minor units.
type deskMoney struct {
	Cents    int64  `json:"cents"`
	Currency string `json:"currency"`
}

// rosterRow is one booking of a class as the desk sees it.
type rosterRow struct {
	BookingID   int64  `json:"booking_id"`
	Status      string `json:"status"`
	Source      string `json:"source"`
	FirstClass  bool   `json:"first_class"`
	CustomerID  int64  `json:"customer_id"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	ProductName string `json:"product_name"`
	ProductKind string `json:"product_kind"`
	LotLeft     int64  `json:"lot_left"`
	LotCredits  int64  `json:"lot_credits"`
	Unlimited   bool   `json:"unlimited"`
	PaidMethod  string `json:"paid_method"`
	PaysWith    string `json:"pays_with"`
	// DeskCents and DeskCurrency are the price of the product a desk booking names.
	DeskCents    *int64 `json:"desk_cents"`
	DeskCurrency string `json:"desk_currency"`
}

// paysWithText is the "Pays with" column of the roster: what the booking was
// paid, or will be paid, with.
func paysWithText(r rosterRow, desk *deskMoney) string {
	switch {
	case r.Source == "membership":
		return "Membership"
	case r.Source == "card" && r.Status == "held":
		return "Paying online"
	case r.Source == "card":
		return "Paid online"
	case r.Source == "credit" && r.ProductName != "":
		return fmt.Sprintf("%s %d/%d", r.ProductName, r.LotLeft, r.LotCredits)
	case r.Source == "credit":
		return "Credit"
	case r.PaidMethod != "":
		return "Paid at desk (" + r.PaidMethod + ")"
	case r.DeskCents != nil:
		return "Pay at desk " + shortMoney(*r.DeskCents, r.DeskCurrency)
	case desk != nil:
		return "Pay at desk " + shortMoney(desk.Cents, desk.Currency)
	}
	return "Pay at desk"
}

// serveRoster is GET /admin/sessions/{id}/roster: the class and who is on it,
// for the Front desk tab. Names and addresses live only in this answer.
func serveRoster(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return badRequest()
	}
	s, err := loadSettings()
	if err != nil {
		logStep("roster settings", err)
		return unavailable()
	}
	var doc struct {
		Session   *sessionDetail `json:"session"`
		DeskPrice *deskMoney     `json:"desk_price"`
		Rows      []rosterRow    `json:"rows"`
	}
	if err := dbJSON(rosterSQL, &doc, id); err != nil {
		logStep("roster", err)
		return unavailable()
	}
	if doc.Session == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	l, e := doc.Session.StartsAt.In(s.Loc), doc.Session.EndsAt.In(s.Loc)
	doc.Session.Date, doc.Session.Start, doc.Session.End = l.Format(dayLayout), l.Format("15:04"), e.Format("15:04")
	if doc.Rows == nil {
		doc.Rows = []rosterRow{}
	}
	for i := range doc.Rows {
		doc.Rows[i].PaysWith = paysWithText(doc.Rows[i], doc.DeskPrice)
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "session": doc.Session, "desk_price": doc.DeskPrice, "rows": doc.Rows,
		"label_customer": s.LabelCustomer, "timezone": s.Loc.String(),
		"today": now().In(s.Loc).Format(dayLayout),
	})
}
