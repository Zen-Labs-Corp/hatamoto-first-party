package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"hatamoto.dev/sdk"
)

func init() { adminRoute("GET /admin/sessions/{id}/roster", serveRoster) }

// deskPriceSQL is what a desk booking owes: the cheapest active drop-in that is
// not for one room, the same pick as pay's lowestDropIn (lowest price, then
// lowest id), so the desk charges what the booked screen told the customer. It
// is the price of a desk booking that names no product; one that names a
// product owes that product's price (desk_cents on its row).
const deskPriceSQL = `SELECT jsonb_build_object('cents', p.price_cents, 'currency', p.currency)
   FROM cb_products p WHERE p.kind = 'drop-in' AND p.active AND p.applies_to NOT LIKE 'room:%' AND p.applies_to <> 'kind:day' ORDER BY p.price_cents, p.id LIMIT 1`

// rosterSQL is one session, what a desk booking owes and who is on it, in one
// jsonb cell. $1 session. A lot is the credits of the purchase a booking
// spent; an anonymised customer shows no name and no address. Held, booked,
// attended and no-show bookings are listed, cancelled ones are not.
const rosterSQL = `SELECT jsonb_build_object(
 'session', (` + sessionDetailSQL + `),
 'desk_price', (` + deskPriceSQL + `),
 'walkins', COALESCE((SELECT jsonb_agg(jsonb_build_object('name', w.walkin_name, 'mark', w.mark) ORDER BY lower(w.walkin_name))
   FROM cb_register w WHERE w.session_id = $1::bigint AND w.walkin_name IS NOT NULL), '[]'::jsonb),
 'rows', COALESCE((SELECT jsonb_agg(to_jsonb(x) ORDER BY lower(x.name), x.booking_id) FROM (
   SELECT b.id AS booking_id, b.status, b.source, b.first_class, b.attendee_count, c.id AS customer_id,
     CASE WHEN c.anonymised_at IS NULL THEN COALESCE((SELECT string_agg(a.first_name || CASE WHEN ini.i <> '' THEN ' ' || ini.i || '.' ELSE '' END, ', ' ORDER BY a.position)
       FROM cb_attendees a, LATERAL (SELECT CASE WHEN trim(c.name) ~ '\s' THEN upper(left(regexp_replace(trim(c.name), '^.*\s', ''), 1)) ELSE '' END AS i) ini
       WHERE a.booking_id = b.id), '') ELSE '' END AS attendees,
     COALESCE((SELECT jsonb_agg(jsonb_build_object('name', COALESCE(ra.first_name, ''), 'mark', g.mark) ORDER BY ra.position NULLS FIRST)
       FROM cb_register g LEFT JOIN cb_attendees ra ON ra.id = g.attendee_id WHERE g.booking_id = b.id), '[]'::jsonb) AS register,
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

// registerMark is one mark of the instructor's register: an attendee's first
// name (empty for a booking without attendee rows) or a walk-in's name.
type registerMark struct {
	Name string `json:"name"`
	Mark string `json:"mark"`
}

// rosterRow is one booking of a class as the desk sees it.
type rosterRow struct {
	BookingID  int64  `json:"booking_id"`
	Status     string `json:"status"`
	Source     string `json:"source"`
	FirstClass bool   `json:"first_class"`
	// AttendeeCount is the places the booking holds; Attendees their first
	// names with the customer's last initial, for the register only.
	AttendeeCount int    `json:"attendee_count"`
	Attendees     string `json:"attendees"`
	// Register is the marks the instructor made from the register link.
	Register    []registerMark `json:"register"`
	CustomerID  int64          `json:"customer_id"`
	Name        string         `json:"name"`
	Email       string         `json:"email"`
	ProductName string         `json:"product_name"`
	ProductKind string         `json:"product_kind"`
	LotLeft     int64          `json:"lot_left"`
	LotCredits  int64          `json:"lot_credits"`
	Unlimited   bool           `json:"unlimited"`
	PaidMethod  string         `json:"paid_method"`
	PaysWith    string         `json:"pays_with"`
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
	case r.Source == "included":
		return "Included"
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
		return "Pay at desk " + deskTimes(r.AttendeeCount, shortMoney(*r.DeskCents, r.DeskCurrency))
	case desk != nil:
		return "Pay at desk " + deskTimes(r.AttendeeCount, shortMoney(desk.Cents, desk.Currency))
	}
	return "Pay at desk"
}

// deskTimes is the price a desk booking of n people owes: "2 x EUR 22" for
// two, the plain price for one.
func deskTimes(n int, price string) string {
	if n > 1 {
		return fmt.Sprintf("%d x %s", n, price)
	}
	return price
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
		Walkins   []registerMark `json:"walkins"`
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
	if doc.Walkins == nil {
		doc.Walkins = []registerMark{}
	}
	for i := range doc.Rows {
		if doc.Rows[i].Register == nil {
			doc.Rows[i].Register = []registerMark{}
		}
		doc.Rows[i].PaysWith = paysWithText(doc.Rows[i], doc.DeskPrice)
	}
	choices, def := []deskChoice{}, int64(0)
	if ps, err := loadProducts(); err != nil {
		logStep("roster products", err)
	} else {
		category := classCategory(doc.Session.ClassID)
		choices = deskChoices(ps, category)
		if p := deskProduct(ps, 0, category, false); p != nil {
			def = p.ID
		}
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "session": doc.Session, "desk_price": doc.DeskPrice, "rows": doc.Rows, "walkins": doc.Walkins,
		"desk_products": choices, "desk_default": def,
		"label_customer": s.LabelCustomer, "timezone": s.Loc.String(),
		"today": now().In(s.Loc).Format(dayLayout),
	})
}

// deskChoice is a product a walk-in can owe, as the desk picker shows it.
type deskChoice struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	PriceCents int64  `json:"price_cents"`
	Currency   string `json:"currency"`
}

// deskChoices lists the products walkinProduct accepts for a class: active,
// not for one room, applying to the category; drop-ins by price, then intros,
// then packs by price.
func deskChoices(ps []product, category string) []deskChoice {
	rank := map[string]int{"drop-in": 0, "intro": 1, "pack": 2}
	var picked []product
	for _, p := range ps {
		if _, ok := rank[p.Kind]; ok && p.Active && !strings.HasPrefix(p.AppliesTo, "room:") && appliesToClass(p, category) {
			picked = append(picked, p)
		}
	}
	sort.SliceStable(picked, func(i, j int) bool {
		a, b := picked[i], picked[j]
		if rank[a.Kind] != rank[b.Kind] {
			return rank[a.Kind] < rank[b.Kind]
		}
		if a.PriceCents != b.PriceCents {
			return a.PriceCents < b.PriceCents
		}
		return a.ID < b.ID
	})
	out := make([]deskChoice, 0, len(picked))
	for _, p := range picked {
		out = append(out, deskChoice{p.ID, p.Name, p.Kind, p.PriceCents, p.Currency})
	}
	return out
}
