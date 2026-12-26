package main

import (
	"encoding/json"
	"errors"
)

// holdSlot takes the places of a cart for one time (slots.id) and writes the
// pending order with its pending attendees, or does nothing, in one statement.
// It is holdCart for scheduled entries: the same arguments, plus $17 (the slot)
// $18 (slot_window_days) and $19 (hold_minutes). A free booking uses it too, with a zero total and
// provider "none", and is completed by completeFree.
//
// Places are quantity times seats_each (the whole capacity for a whole_slot
// ticket). They come from one pool, the slots row, which is locked first
// (then the coupon). The guard is the UPDATE of slots: taken + places <=
// capacity, re-evaluated on the latest committed row after a lock wait. Ticket
// type capacity and taken are neither read nor changed. Party limits count
// tickets, not places; a null max_party is maxTicketsPerOrder. Seated types
// are refused (they count as changed). The share cap (greatest(1, capacity/2)
// places in unpaid holds) looks at other people's holds only: a cart is refused
// when the holds already there reach it, never for its own size.
func holdSlot(h holdIn) (holdResult, error) {
	var res holdResult
	if h.SlotID == 0 {
		return res, errors.New("no slot")
	}
	if h.HoldCode != "" {
		return res, errors.New("seats are not used on a slot")
	}
	lines, err := json.Marshal(h.Q.Lines)
	if err != nil {
		return res, err
	}
	codes, err := json.Marshal(h.Codes)
	if err != nil {
		return res, err
	}
	answers, err := json.Marshal(h.Buyer.Answers)
	if err != nil {
		return res, err
	}
	var couponID any // NULL without a coupon
	if h.Q.CouponID != 0 {
		couponID = h.Q.CouponID
	}
	window := h.WindowDays
	if window <= 0 {
		window = defaultSlotWindow
	}
	err = dbJSON(`WITH want AS (SELECT w."type" AS type_id, w.qty, w.unit
    FROM jsonb_to_recordset($2::jsonb) AS w("type" bigint, qty int, unit bigint)),
 sl AS (SELECT s.id, s.capacity, s.taken, s.status, s.starts_at,
        coalesce(sc.notice_hours, 0) AS notice_hours, coalesce(sc.min_party, 1) AS min_party, coalesce(sc.max_party, 10) AS max_party,
        (SELECT coalesce(sum(a.places), 0)::int FROM attendees a JOIN orders o ON o.id = a.order_id
            WHERE a.slot_id = s.id AND a.status = 'pending' AND o.status = 'pending' AND o.expires_at > now()) AS held
    FROM slots s LEFT JOIN schedules sc ON sc.id = coalesce(s.schedule_id, (SELECT min(x.id) FROM schedules x WHERE x.entity_id = s.entity_id))
    WHERE s.id = $17 AND s.entity_id = $1 FOR UPDATE OF s),
 ty AS (SELECT t.id, (t.on_sale AND `+saleOpenSQL("t")+`) AS on_sale, t.price_cents, t.seats_each, t.whole_slot, t.section_id IS NOT NULL AS seated
    FROM ticket_types t WHERE t.event_id = $1 AND t.id IN (SELECT type_id FROM want)
    AND (NOT EXISTS (SELECT 1 FROM slot_types st WHERE st.slot_id = $17)
         OR t.id IN (SELECT st.type_id FROM slot_types st WHERE st.slot_id = $17))),
 p AS (SELECT coalesce(sum(CASE WHEN ty.whole_slot THEN (SELECT capacity FROM sl) ELSE w.qty * ty.seats_each END), 0)::int AS places,
        coalesce(sum(w.qty), 0)::int AS tickets,
        coalesce(bool_or(ty.whole_slot), false) AS whole FROM want w JOIN ty ON ty.id = w.type_id),
 cp AS (SELECT c.id FROM coupons c WHERE $8::bigint IS NOT NULL AND c.id = $8::bigint AND c.active AND EXISTS (SELECT 1 FROM sl)
    AND (c.max_uses IS NULL OR c.used < c.max_uses) AND (c.expires_at IS NULL OR c.expires_at > now()) FOR UPDATE),
 ok AS (SELECT $16::text = ''
    AND (SELECT count(*) FROM ty JOIN want w ON w.type_id = ty.id WHERE ty.on_sale AND NOT ty.seated
            AND ty.price_cents = w.unit AND (NOT ty.whole_slot OR w.qty = 1)) = (SELECT count(*) FROM want)
    AND EXISTS (SELECT 1 FROM sl WHERE sl.status = 'open' AND sl.starts_at - make_interval(hours => sl.notice_hours) > now()
          AND sl.starts_at <= now() + make_interval(days => $18::int))
    AND EXISTS (SELECT 1 FROM sl, p WHERE p.places > 0 AND sl.taken + p.places <= sl.capacity AND (
          (p.whole AND (SELECT count(*) FROM want) = 1)
          OR (NOT p.whole AND p.tickets BETWEEN sl.min_party AND sl.max_party AND sl.held < greatest(1, sl.capacity / 2))))
    AND ($8::bigint IS NULL OR EXISTS (SELECT 1 FROM cp)) AS go),
 s AS (UPDATE slots SET taken = slots.taken + p.places FROM p, ok
    WHERE ok.go AND slots.id = $17 AND slots.taken + p.places <= slots.capacity RETURNING slots.id),
 c AS (UPDATE coupons SET used = used + 1 WHERE coupons.id = $8::bigint AND EXISTS (SELECT 1 FROM s) RETURNING coupons.id),
 o AS (INSERT INTO orders (event_id, slot_id, name, email, answers, status, currency, lines, subtotal_cents, discount_cents,
        fee_cents, fee_absorbed, total_cents, coupon_id, provider, pay_code, expires_at)
    SELECT $1, $17, $4, $5, $6::jsonb, 'pending', $7, $2::jsonb, $9, $10, $11, $12, $13, $8::bigint, $14, nullif($15::text, ''),
        now() + make_interval(mins => $19::int)
    FROM s RETURNING id),
 a AS (INSERT INTO attendees (order_id, event_id, type_id, code, status, slot_id, places)
    SELECT o.id, $1, ty.id, x->>'code', 'pending', $17, CASE WHEN ty.whole_slot THEN (SELECT capacity FROM sl) ELSE ty.seats_each END
    FROM o, jsonb_array_elements($3::jsonb) AS x JOIN ty ON ty.id = (x->>'type')::bigint RETURNING id)
SELECT jsonb_build_object('order_id', (SELECT id FROM o), 'full', '[]'::jsonb,
    'changed', (SELECT coalesce(jsonb_agg(w.type_id ORDER BY w.type_id), '[]'::jsonb) FROM want w LEFT JOIN ty ON ty.id = w.type_id
        WHERE ty.id IS NULL OR ty.price_cents <> w.unit OR ty.seated),
    'coupon_gone', ($8::bigint IS NOT NULL AND NOT EXISTS (SELECT 1 FROM cp)),
    'slot_closed', NOT EXISTS (SELECT 1 FROM sl WHERE sl.status = 'open' AND sl.starts_at - make_interval(hours => sl.notice_hours) > now()
        AND sl.starts_at <= now() + make_interval(days => $18::int)),
    'slot_full', EXISTS (SELECT 1 FROM sl, p WHERE sl.taken + p.places > sl.capacity
        OR (NOT p.whole AND sl.held >= greatest(1, sl.capacity / 2))),
    'party', EXISTS (SELECT 1 FROM sl, p WHERE NOT p.whole AND p.tickets NOT BETWEEN sl.min_party AND sl.max_party))`,
		&res, h.EventID, string(lines), string(codes), h.Buyer.Name, h.Buyer.Email, string(answers), h.Q.Currency,
		couponID, h.Q.Subtotal, h.Q.Discount, h.Q.Fee, h.Q.FeeAbsorbed, h.Q.Total, h.Provider, h.PayCode, h.HoldCode,
		h.SlotID, window, h.minutes())
	if res.Full == nil {
		res.Full = []int64{}
	}
	if res.Changed == nil {
		res.Changed = []int64{}
	}
	return res, err
}
