package main

import (
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

type cancelOutcome int

const (
	cancelDone       cancelOutcome = iota // the booking is cancelled
	cancelBusy                            // another refund of the order holds the claim
	cancelChanged                         // the order changed since it was read
	cancelNoProvider                      // a refund is due but cannot be sent online
	cancelFailed                          // the provider or the database failed
)

// auditManage records a guest action as a payment_events row (provider
// "manage"); the primary key makes one row per event id. A failed write
// loses the audit line, never the action.
func auditManage(eventID string, orderID int64, outcome string) {
	_ = dbExec(`INSERT INTO payment_events (provider, event_id, order_id, outcome) VALUES ('manage', $1, $2, $3) ON CONFLICT DO NOTHING`, eventID, orderID, outcome)
}

// guestCancel cancels a booking for its guest and, when the owner's rule is a
// full refund and money is left, refunds it first through the provider. who is
// the first 8 hex of the token hash. The refund follows serveRefund: claim,
// provider call with an idempotency key, then one guarded statement.
func guestCancel(s settings, m *managed, who string) (outcome cancelOutcome, refunded int64, err error) {
	amount := m.Total - m.Refunded
	if s.CancelRefund == "full" && amount > 0 {
		if (m.Provider != "stripe" && m.Provider != "paypal") || m.Ref == "" {
			return cancelNoProvider, 0, nil
		}
		claimed, err := claimRefund(m.ID, m.Refunded)
		if err != nil {
			return cancelFailed, 0, err
		}
		if !claimed {
			return cancelBusy, 0, nil
		}
		stored, err := refundIntent(m.ID, m.Refunded, amount)
		if err != nil {
			releaseRefundClaim(m.ID)
			return cancelFailed, 0, err
		}
		if stored != amount {
			releaseRefundClaim(m.ID)
			return cancelBusy, 0, nil
		}
		key := idemKey(m.PayCode, "refund-"+strconv.FormatInt(m.Refunded, 10)+"-"+strconv.FormatInt(amount, 10))
		if m.Provider == "stripe" {
			_, err = stripeRefund(s, m.Ref, amount, key, newDeadline(8*time.Second))
		} else {
			_, err = paypalRefund(s, m.Ref, amount, m.Currency, key, newDeadline(8*time.Second))
		}
		if err != nil {
			if errors.Is(err, errProviderRefused) {
				dropRefundIntent(m.ID, m.Refunded)
			}
			releaseRefundClaim(m.ID) // a timeout may have refunded: the same amount reuses the key
			return cancelFailed, 0, err
		}
		res, err := refundRows(m.ID, amount, m.Refunded, true, "[]", 0)
		if err != nil {
			return cancelFailed, 0, err
		}
		if res == nil {
			return cancelChanged, 0, nil
		}
		refunded = amount
	} else {
		done, err := cancelPaidOrder(m.ID, 0)
		if err != nil {
			return cancelFailed, 0, err
		}
		if !done {
			return cancelChanged, 0, nil
		}
	}
	id := strconv.FormatInt(m.ID, 10)
	auditManage("cancel:"+id, m.ID, "cancel "+s.CancelRefund+" "+strconv.FormatInt(refunded, 10)+" by "+who)
	return cancelDone, refunded, nil
}

// moveRes is what a move statement reports: exactly one flag is set. Closed
// covers a booking that is not live, a current time inside the notice window
// and a target that is not open.
type moveRes struct {
	Moved  bool `json:"moved"`
	Full   bool `json:"full"`   // the target has no room left
	Closed bool `json:"closed"` // the booking or the target cannot be moved now
	Party  bool `json:"party"`  // the party or its ticket types do not fit the target
}

// moveBooking moves a booking from one time to another in one statement: the
// order row, then both time rows in id order (so two crossing moves cannot
// deadlock), the checks, both counters, the order and its tickets, and the
// audit row. A move into a time that filled up meanwhile changes nothing: the
// counter update re-checks the capacity on the latest row. Places and prices
// stay as booked.
func moveBooking(orderID, from, to int64, hours, windowDays int, auditID, outcome string) (moveRes, error) {
	var res moveRes
	err := dbJSON(`WITH cur AS (SELECT o.id FROM orders o WHERE o.id = $1 AND o.slot_id = $2 AND o.status IN ('paid', 'confirmed') AND o.anonymised_at IS NULL FOR UPDATE),
 lk AS (SELECT id FROM slots WHERE id IN ($2, $3) ORDER BY id FOR UPDATE),
 a0 AS (SELECT count(*)::int AS tickets, coalesce(sum(a.places), 0)::int AS places, coalesce(bool_or(t.whole_slot), false) AS whole
    FROM attendees a JOIN ticket_types t ON t.id = a.type_id WHERE a.order_id = $1 AND a.status = 'active'),
 src AS (SELECT s.starts_at FROM slots s WHERE s.id = $2 AND s.id IN (SELECT id FROM lk)),
 tg AS (SELECT s.id, s.capacity, s.taken, s.status, s.starts_at, coalesce(sc.notice_hours, 0) AS nh,
        coalesce(sc.min_party, 1) AS mn, coalesce(sc.max_party, 10) AS mx
    FROM slots s LEFT JOIN schedules sc ON sc.id = coalesce(s.schedule_id, (SELECT min(x.id) FROM schedules x WHERE x.entity_id = s.entity_id))
    WHERE s.id = $3 AND s.id IN (SELECT id FROM lk) AND s.entity_id = (SELECT event_id FROM orders WHERE id = $1)),
 c AS (SELECT EXISTS (SELECT 1 FROM cur) AND $2::bigint <> $3::bigint AND EXISTS (SELECT 1 FROM src WHERE starts_at - make_interval(hours => $4::int) > now())
        AND EXISTS (SELECT 1 FROM tg WHERE status = 'open' AND starts_at - make_interval(hours => nh) > now()
            AND starts_at <= now() + make_interval(days => $5::int)) AS open,
    EXISTS (SELECT 1 FROM tg, a0 WHERE NOT a0.whole AND a0.places > 0 AND a0.tickets BETWEEN tg.mn AND tg.mx)
        AND NOT EXISTS (SELECT 1 FROM attendees a WHERE a.order_id = $1 AND a.status = 'active'
            AND EXISTS (SELECT 1 FROM slot_types st WHERE st.slot_id = $3)
            AND a.type_id NOT IN (SELECT st.type_id FROM slot_types st WHERE st.slot_id = $3)) AS fits),
 s1 AS (UPDATE slots SET taken = slots.taken + a0.places FROM a0, c
    WHERE c.open AND c.fits AND slots.id = $3 AND slots.taken + a0.places <= slots.capacity RETURNING slots.id),
 s0 AS (UPDATE slots SET taken = slots.taken - a0.places FROM a0 WHERE slots.id = $2 AND EXISTS (SELECT 1 FROM s1) RETURNING slots.id),
 o AS (UPDATE orders SET slot_id = $3 WHERE id = $1 AND EXISTS (SELECT 1 FROM s1) RETURNING id),
 a AS (UPDATE attendees SET slot_id = $3 WHERE order_id = $1 AND status = 'active' AND EXISTS (SELECT 1 FROM s1) RETURNING id),
 l AS (INSERT INTO payment_events (provider, event_id, order_id, outcome) SELECT 'manage', $6::text, $1, $7::text FROM s1 ON CONFLICT DO NOTHING RETURNING 1)
SELECT jsonb_build_object('moved', EXISTS (SELECT 1 FROM s1),
    'closed', NOT (SELECT open FROM c),
    'party', (SELECT open FROM c) AND NOT (SELECT fits FROM c),
    'full', NOT EXISTS (SELECT 1 FROM s1) AND (SELECT open AND fits FROM c))`,
		&res, orderID, from, to, hours, windowDays, auditID, outcome)
	return res, err
}

// moveTime is a time a booking can move to.
type moveTime struct {
	ID     int64     `json:"id"`
	Starts time.Time `json:"starts_at"`
	Ends   time.Time `json:"ends_at"`
	TZ     string    `json:"tz"`
	Left   int       `json:"left"`
}

// moveTimes lists up to 30 times of the booking's entry it can move to, soonest
// first: open, inside the notice and the selling window, with room for its
// places, a party that fits and every ticket type sold there. A booking that
// takes a whole time has none.
func moveTimes(m *managed, windowDays int) ([]moveTime, error) {
	if m.SlotID == 0 || m.Whole || m.Places < 1 {
		return nil, nil
	}
	types := make([]int64, 0, len(m.Tickets))
	for _, t := range m.Tickets {
		types = append(types, t.TypeID)
	}
	typesJSON, _ := json.Marshal(types)
	var out []moveTime
	err := dbJSON(`SELECT coalesce(jsonb_agg(jsonb_build_object('id', x.id, 'starts_at', x.starts_at, 'ends_at', x.ends_at, 'tz', x.tz, 'left', x.capacity - x.taken)
    ORDER BY x.starts_at, x.id), '[]'::jsonb)
FROM (SELECT s.id, s.starts_at, s.ends_at, s.capacity, s.taken, coalesce(sc.time_zone, '') AS tz
    FROM slots s LEFT JOIN schedules sc ON sc.id = coalesce(s.schedule_id, (SELECT min(y.id) FROM schedules y WHERE y.entity_id = s.entity_id))
    WHERE s.entity_id = $1 AND s.id <> $2 AND s.status = 'open'
      AND s.starts_at - make_interval(hours => coalesce(sc.notice_hours, 0)) > now()
      AND s.starts_at <= now() + make_interval(days => $3::int)
      AND s.taken + $4::int <= s.capacity
      AND $5::int BETWEEN coalesce(sc.min_party, 1) AND coalesce(sc.max_party, 10)
      AND (NOT EXISTS (SELECT 1 FROM slot_types st WHERE st.slot_id = s.id)
           OR NOT EXISTS (SELECT 1 FROM jsonb_array_elements_text($6::jsonb) b
               WHERE b::bigint NOT IN (SELECT st.type_id FROM slot_types st WHERE st.slot_id = s.id)))
    ORDER BY s.starts_at, s.id LIMIT 30) x`, &out, m.EventID, m.SlotID, windowDays, m.Places, m.Count, string(typesJSON))
	return out, err
}
