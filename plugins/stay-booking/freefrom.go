package main

import "encoding/json"

// freeFromDays is how far past the wanted check-in the hint looks.
const freeFromDays = 60

// freeFromSQL finds, per room type, the first arrival after the wanted one
// (up to 60 days on) on which some active unit is free for the whole stay
// length: no live night, by the inventory's rule (booking_id set or an
// unexpired hold), and no closed date over the unit, its room type or the
// hotel (the predicate of holdUnitSQL). $1 check-in, $2 check-out, $3 JSON
// array of room type ids. It answers one object, room type id to YYYY-MM-DD.
const freeFromSQL = `WITH w AS (SELECT $1::date AS ci, ($2::date - $1::date) AS n),
d AS (SELECT w.ci + i AS arrive, w.n FROM w, generate_series(1, 60) AS i),
f AS (SELECT rt.id AS room_type_id, min(d.arrive) AS arrive
      FROM jsonb_array_elements_text($3::jsonb) AS rt(id)
      CROSS JOIN d
      JOIN stay_units su ON su.room_type_id = rt.id AND su.active
      WHERE NOT EXISTS (SELECT 1 FROM stay_nights n
                        WHERE n.unit_id = su.id AND n.night >= d.arrive AND n.night < d.arrive + d.n
                          AND (n.booking_id IS NOT NULL OR n.expires_at > now()))
        AND NOT EXISTS (SELECT 1 FROM stay_closed_dates c
                        WHERE c.first_night < d.arrive + d.n AND c.last_night >= d.arrive
                          AND (c.unit_id = su.id OR (c.unit_id IS NULL AND (c.room_type_id IS NULL OR c.room_type_id = su.room_type_id))))
      GROUP BY rt.id)
SELECT COALESCE(jsonb_object_agg(f.room_type_id, to_char(f.arrive, 'YYYY-MM-DD')), '{}'::jsonb) FROM f`

// freeFrom answers the "Free from 16 Jun." hint of sold-out rooms with one
// statement. It is a hint only: it ignores minimum stays, closed arrivals and
// prices, the next search checks those. Room types with no free arrival in
// the window are missing from the answer.
func freeFrom(roomTypeIDs []string, q stayQuery) (map[string]string, error) {
	ids, err := json.Marshal(roomTypeIDs)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if err := dbJSON(freeFromSQL, &out, q.CheckIn, q.CheckOut, string(ids)); err != nil {
		return nil, err
	}
	return out, nil
}
