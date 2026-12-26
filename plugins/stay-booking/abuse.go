package main

import "strconv"

// Limits on what an anonymous visitor can reserve. The plugin sees no client
// address, so the limits are counts the plugin can see itself.

// maxHeldUnitsFactor is the default cap of live unpaid held bookings, as a
// multiple of the active units of the room type.
const maxHeldUnitsFactor = 3

// consumeTokenSQL ($1 key, $2 expiry in ms, $3 now in ms) records a form token
// as used, and drops the used-token rows that are past their expiry. It tells
// whether this call was the first to use the token.
const consumeTokenSQL = `WITH gone AS (DELETE FROM stay_meta WHERE key LIKE 'ft:%'
  AND CASE WHEN value ~ '^[0-9]{1,15}$' THEN value::bigint < $3::bigint ELSE false END),
used AS (INSERT INTO stay_meta (key, value) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING RETURNING 1)
SELECT to_jsonb(EXISTS (SELECT 1 FROM used))`

// consumeFormToken makes a form token that tokenFresh accepted single-use: it
// reports true for the first call with a token and false for any later one.
// The rows live in stay_meta until the token could no longer pass tokenFresh.
func consumeFormToken(token string) (bool, error) {
	_, issued, mac, ok := splitFormToken(token)
	ms, err := strconv.ParseInt(issued, 10, 64)
	if !ok || err != nil {
		return false, nil
	}
	var first bool
	err = dbJSON(consumeTokenSQL, &first, "ft:"+mac, strconv.FormatInt(ms+tokenMaxAge.Milliseconds(), 10),
		now().UnixMilli())
	return first, err
}

// holdCapSQL ($1 the setting, 0 for automatic; $2 the factor; $3 the room type
// id) tells whether a new hold is refused. A setting counts the live held
// bookings of the whole site, those whose hold has not lapsed. Automatic counts
// those of the room type against $2 times its active units, so the holds of one
// room type never lock another.
const holdCapSQL = `SELECT to_jsonb(CASE WHEN $1::bigint > 0 THEN
  (SELECT count(*) FROM stay_bookings b WHERE b.status = 'held'
    AND EXISTS (SELECT 1 FROM stay_holds h WHERE h.id = b.hold_id AND h.expires_at > now())) >= $1::bigint
ELSE
  (SELECT count(*) FROM stay_bookings b WHERE b.status = 'held' AND b.room_type_id = $3::text
    AND EXISTS (SELECT 1 FROM stay_holds h WHERE h.id = b.hold_id AND h.expires_at > now()))
  >= $2::bigint * (SELECT count(*) FROM stay_units WHERE active AND room_type_id = $3::text)
END)`

// holdCapReached reports whether no more unpaid held bookings of the room type are taken.
func holdCapReached(s settings, roomTypeID string) (bool, error) {
	var full bool
	err := dbJSON(holdCapSQL, &full, s.MaxUnpaidHolds, maxHeldUnitsFactor, roomTypeID)
	return full, err
}

// hotelPayCount is how many pay at hotel bookings an email address confirmed
// in the last day, cancelled ones included.
func hotelPayCount(email string) (int64, error) {
	var n int64
	err := dbJSON(`SELECT to_jsonb(count(*)) FROM stay_bookings
WHERE lower(guest_email) = lower($1) AND pay_mode = 'pay_at_hotel' AND confirmed_at > now() - interval '1 day'`, &n, email)
	return n, err
}
