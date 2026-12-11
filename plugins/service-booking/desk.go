package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// deskLimit is the most visits one desk day lists.
const deskLimit = 300

// deskSQL lists the visits of one day ($1 start, $2 end, both instants) for
// the front desk: treatments and test visits that are booked, arrived, done
// or no-show. One statement, one jsonb cell, and no sealed field: it never
// reads a note.
//
// fee is the agreed no-show fee, shown only when pay's chargeNoShow could
// charge it (the same five conditions as claimFeeSQL); the list makes no
// Stripe call. fee_state is the newest fee row's status, so the screen can
// hide a charge that is already live. fee_chargeable applies the stale rule
// of expireStaleFeesSQL to that row (a pending row Stripe never answered for,
// a requires_action row without a live link), so a charge that can be retried
// is not hidden for good. refundable is the predicate of the
// owner's refund route.
const deskSQL = `SELECT COALESCE(jsonb_agg(x.j ORDER BY x.starts_at, x.id), '[]'::jsonb) FROM (
 SELECT b.id, b.starts_at, jsonb_build_object(
   'id', b.id, 'ref', b.ref, 'status', b.status, 'starts_at', b.starts_at, 'ends_at', b.ends_at, 'source', b.source,
   'payment_mode', b.payment_mode, 'total_cents', b.total_cents, 'paid_cents', b.paid_cents, 'currency', b.currency,
   'is_test', b.parent_booking_id IS NOT NULL,
   'client', jsonb_build_object('id', b.client_id, 'name', COALESCE(NULLIF(b.guest_name, ''), cl.name, ''),
     'no_show_count', COALESCE(cl.no_show_count, 0),
     'first_visit', b.client_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM sbk_bookings p
        WHERE p.client_id = b.client_id AND p.status = 'done' AND p.parent_booking_id IS NULL AND p.starts_at < b.starts_at)),
   'services', COALESCE((SELECT jsonb_agg(sv.name ORDER BY i.position) FROM sbk_booking_items i
        JOIN sbk_services sv ON sv.service_id = i.service_id WHERE i.booking_id = b.id), '[]'::jsonb),
   'staff', COALESCE((SELECT p.name FROM sbk_staff p WHERE p.id = b.staff_id), ''),
   'paid', COALESCE((SELECT jsonb_agg(jsonb_build_object('kind', y.kind, 'method', y.method, 'amount_cents', y.amount_cents,
        'refunded_cents', y.refunded_cents, 'status', y.status) ORDER BY y.id)
      FROM sbk_payments y WHERE y.booking_id = b.id AND y.status IN ('paid', 'saved', 'refund_due', 'refunded')), '[]'::jsonb),
   'fee', CASE WHEN b.payment_mode = 'card' AND b.stripe_customer_id IS NOT NULL AND b.stripe_payment_method_id IS NOT NULL
        AND b.fee_agreed_at IS NOT NULL AND b.noshow_fee_cents > 0 THEN b.noshow_fee_cents END,
   'fee_state', (SELECT y.status FROM sbk_payments y WHERE y.booking_id = b.id AND y.kind = 'fee' ORDER BY y.id DESC LIMIT 1),
   'fee_chargeable', COALESCE((SELECT y.status NOT IN ('paid', 'pending', 'requires_action', 'refund_due', 'refund_failed', 'refunded')
        OR (y.status = 'pending' AND y.updated_at < now() - interval '` + feeStale + `')
        OR (y.status = 'requires_action' AND COALESCE(y.session_expires_at, y.updated_at + interval '` + feeStale + `') < now())
      FROM sbk_payments y WHERE y.booking_id = b.id AND y.kind = 'fee' ORDER BY y.id DESC LIMIT 1), true),
   'refundable', EXISTS (SELECT 1 FROM sbk_payments y WHERE y.booking_id = b.id AND y.kind IN ('deposit', 'fee')
        AND y.status IN ('paid', 'refund_failed') AND y.stripe_intent_id IS NOT NULL),
   'last_test', (SELECT jsonb_build_object('service', sv.name, 'tested_on', t.tested_on, 'result', t.result)
        FROM sbk_test_records t JOIN sbk_services sv ON sv.service_id = t.service_id
        WHERE t.client_id = b.client_id ORDER BY t.tested_on DESC, t.id DESC LIMIT 1)) AS j
 FROM sbk_bookings b LEFT JOIN sbk_clients cl ON cl.id = b.client_id
 WHERE b.starts_at >= $1::timestamptz AND b.starts_at < $2::timestamptz AND b.status NOT IN ('held', 'cancelled', 'expired')
 ORDER BY b.starts_at, b.id LIMIT 300) x`

type deskPaid struct {
	Kind          string  `json:"kind"`
	Method        *string `json:"method"`
	AmountCents   int64   `json:"amount_cents"`
	RefundedCents int64   `json:"refunded_cents"`
	Status        string  `json:"status"`
}

type deskClient struct {
	ID          *int64 `json:"id"`
	Name        string `json:"name"`
	NoShowCount int    `json:"no_show_count"`
	FirstVisit  bool   `json:"first_visit"`
}

type deskTest struct {
	Service  string `json:"service"`
	TestedOn string `json:"tested_on"`
	Result   string `json:"result"`
}

// deskRow is one visit of the desk list, as the SQL reads it and as the
// screen gets it (Start and End are filled in as site-local clock times).
type deskRow struct {
	ID            int64      `json:"id"`
	Ref           string     `json:"ref"`
	Status        string     `json:"status"`
	StartsAt      string     `json:"starts_at"`
	EndsAt        string     `json:"ends_at,omitempty"`
	Start         string     `json:"start"`
	End           string     `json:"end"`
	Source        string     `json:"source"`
	PaymentMode   string     `json:"payment_mode"`
	TotalCents    int64      `json:"total_cents"`
	PaidCents     int64      `json:"paid_cents"`
	Currency      string     `json:"currency"`
	IsTest        bool       `json:"is_test"`
	Client        deskClient `json:"client"`
	Services      []string   `json:"services"`
	Staff         string     `json:"staff"`
	Paid          []deskPaid `json:"paid"`
	Fee           *int64     `json:"fee"`
	FeeState      *string    `json:"fee_state"`
	FeeChargeable bool       `json:"fee_chargeable"`
	Refundable    bool       `json:"refundable"`
	LastTest      *deskTest  `json:"last_test"`
}

// serveDesk is GET /admin/desk?date=: the day's visits for the front desk.
// An empty date is today on the site clock.
func serveDesk(r sdk.HTTPRequest) sdk.HTTPResponse {
	if deskUser(r.User) == nil {
		return forbidden()
	}
	set := loadSettings()
	date := now().In(set.Loc).Format(dateLayout)
	if v := r.Query["date"]; len(v) > 0 && v[0] != "" {
		date = v[0]
	}
	day, ok := parseDate(date)
	if !ok {
		return failReply(http.StatusBadRequest, "date is YYYY-MM-DD")
	}
	from, to := localInstant(day, 0, set.Loc), localInstant(day, 1440, set.Loc)
	var rows []deskRow
	if err := dbJSON(deskSQL, &rows, from.UTC().Format(instantLayout), to.UTC().Format(instantLayout)); err != nil {
		return unavailable()
	}
	if rows == nil {
		rows = []deskRow{}
	}
	for i := range rows {
		rows[i].Start = localClock(rows[i].StartsAt, set.Loc)
		rows[i].End = localClock(rows[i].EndsAt, set.Loc)
		rows[i].EndsAt = ""
		if rows[i].Services == nil {
			rows[i].Services = []string{}
		}
		if rows[i].Paid == nil {
			rows[i].Paid = []deskPaid{}
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "date": date, "timezone": set.Timezone, "rows": rows})
}
