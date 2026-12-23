package main

import (
	"crypto/sha256"
	"encoding/hex"
)

// Door lockout: attempts are counted before the hash runs, so a burst of
// parallel guesses cannot all reach argon2. Counters live in cg_door_fails for
// a 15 minute window; the gallery counter sums the password and pin rows.
const (
	galleryMaxFails = 10
	visitorMaxFails = 5
)

// visitorScope is the stored scope of a visitor key: "k:" and the first 32 hex
// of its sha256, never the key. It is "" without a key (gallery counter only).
func visitorScope(addrKey string) string {
	if addrKey == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(addrKey))
	return "k:" + hex.EncodeToString(sum[:])[:32]
}

// sqlReserve counts one attempt. $1 gallery id, $2 kind, $3 visitor scope (” = none).
// The visitor row is counted first; the gallery row only when the visitor is
// still inside its limit, so one client cannot use up the gallery's slots. Each
// upsert resets its window in the same statement and takes a row lock, which
// serialises parallel attempts. The result is the gallery count (this kind
// plus the other kind inside its window) and the visitor count.
const sqlReserve = `WITH v AS (
  INSERT INTO cg_door_fails AS f (gallery_id, scope, kind, fails, window_start)
  SELECT $1::bigint, $3::text, $2::text, 1, now() WHERE $3::text <> ''
  ON CONFLICT (gallery_id, scope, kind) DO UPDATE SET
    fails = CASE WHEN f.window_start < now() - interval '15 minutes' THEN 1 ELSE f.fails + 1 END,
    window_start = CASE WHEN f.window_start < now() - interval '15 minutes' THEN now() ELSE f.window_start END
  RETURNING fails),
g AS (
  INSERT INTO cg_door_fails AS f (gallery_id, scope, kind, fails, window_start)
  SELECT $1::bigint, 'gallery', $2::text, 1, now() WHERE NOT EXISTS (SELECT 1 FROM v WHERE v.fails > 5)
  ON CONFLICT (gallery_id, scope, kind) DO UPDATE SET
    fails = CASE WHEN f.window_start < now() - interval '15 minutes' THEN 1 ELSE f.fails + 1 END,
    window_start = CASE WHEN f.window_start < now() - interval '15 minutes' THEN now() ELSE f.window_start END
  RETURNING fails)
SELECT jsonb_build_object(
  'gallery', coalesce((SELECT fails FROM g), 0) + coalesce((SELECT o.fails FROM cg_door_fails o
    WHERE o.gallery_id = $1::bigint AND o.scope = 'gallery' AND o.kind <> $2::text AND o.window_start > now() - interval '15 minutes'), 0),
  'visitor', coalesce((SELECT fails FROM v), 0))`

// sqlRefund gives one attempt back after a right answer. $1 gallery id, $2 kind, $3 visitor scope.
const sqlRefund = `UPDATE cg_door_fails SET fails = greatest(fails - 1, 0)
WHERE gallery_id = $1::bigint AND kind = $2::text AND scope IN ('gallery', $3::text)`

// reserveAttempt counts an attempt and reports whether it may go on to the hash.
func reserveAttempt(id int64, kind, scope string) (bool, error) {
	var c struct {
		Gallery int `json:"gallery"`
		Visitor int `json:"visitor"`
	}
	if err := dbJSON(sqlReserve, &c, id, kind, scope); err != nil {
		return false, err
	}
	return c.Gallery > 0 && c.Gallery <= galleryMaxFails && c.Visitor <= visitorMaxFails, nil
}

// refundAttempt gives back the slot of a right answer.
func refundAttempt(id int64, kind, scope string) error {
	return dbExec(sqlRefund, id, kind, scope)
}
