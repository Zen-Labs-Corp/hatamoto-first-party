package main

import (
	"net/http"
	"strconv"

	"hatamoto.dev/sdk"
)

// clientHoldsText is what a connection over its open-hold limit is told; the
// Book a time widget shows it for the error "client_holds".
const clientHoldsText = "Too many open bookings from your connection. Finish or wait a few minutes."

func tooManyClientHolds() sdk.HTTPResponse {
	return jsonReply(http.StatusTooManyRequests, map[string]any{"ok": false, "error": "client_holds", "message": clientHoldsText})
}

// clientLimit is the cap on one key: open holds and held places.
type clientLimit struct {
	kind, hash    string
	holds, places int
}

// clientLimits is one limit per key the host gave. Without the client.key
// grant both keys are empty and nothing is limited; holdLimits then uses the
// coarse limits instead.
func clientLimits(g guardedPost, s settings) []clientLimit {
	var out []clientLimit
	if g.Addr != "" {
		out = append(out, clientLimit{"addr", codeMAC(g.Key, "client-addr", g.Addr), s.clientHolds(), s.clientHoldPlaces()})
	}
	if g.Net != "" {
		out = append(out, clientLimit{"net", codeMAC(g.Key, "client-net", g.Net), s.networkHolds(), s.networkHoldPlaces()})
	}
	return out
}

// coarsePlaces is the places limit of a coarse limit: none, only open holds count.
const coarsePlaces = 1<<31 - 1

// coarseLimits is the limit without visitor keys (no client.key grant): open
// holds per time and for the whole site, all clients together. The rows use
// kind "net" (migration 008 allows addr and net only); the HMAC domains
// hold-slot and hold-site keep them apart from real network hashes. The time
// comes first: claimClient gives it back when the site limit refuses.
func coarseLimits(key []byte, slotID int64, s settings) []clientLimit {
	return []clientLimit{
		{"net", codeMAC(key, "hold-slot", strconv.FormatInt(slotID, 10)), s.slotHolds(), coarsePlaces},
		{"net", codeMAC(key, "hold-site", "all"), s.siteHolds(), coarsePlaces},
	}
}

// plainHoldLimits picks the limits of a plain-event checkout: only the
// per-connection limit, and none without the client.key grant. The network
// limit and the site-wide coarse limit are made for bookings of times; on the
// main ticket sale a shared network (an office, a mobile carrier) or a few
// unpaid checkouts would turn real buyers away.
func plainHoldLimits(g guardedPost, s settings) []clientLimit {
	if g.Addr == "" {
		return nil
	}
	return clientLimits(guardedPost{Key: g.Key, Addr: g.Addr}, s)
}

// holdLimits picks the limits of a slot checkout: the per-connection limits
// when the host gave a key, the coarse ones otherwise (coarse is true).
func holdLimits(g guardedPost, s settings, slotID int64) (limits []clientLimit, coarse bool) {
	if g.Addr != "" || g.Net != "" {
		return clientLimits(g, s), false
	}
	return coarseLimits(g.Key, slotID, s), true
}

// liveLease: the lease has not run out and its order (once visible) is still pending.
const liveLease = `(e->>'u')::timestamptz > now() AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.pay_code = e->>'c' AND o.status <> 'pending')`

// claimSQL adds a lease to one key unless it is over its limit. The conflict
// update takes the row lock and checks the limit on the newest version, so
// parallel claims of one key run one after the other. A key with no live lease
// is never refused for the size of the hold. Arguments: kind, key hash, pay
// code, places, hold minutes, most holds, most places.
const claimSQL = `INSERT INTO hold_clients AS h (kind, key_hash, leases, touched)
VALUES ($1::text, $2::text, jsonb_build_array(jsonb_build_object('c', $3::text, 'p', $4::int, 'u', now() + make_interval(mins => $5::int))), now())
ON CONFLICT (kind, key_hash) DO UPDATE SET
  leases = coalesce((SELECT jsonb_agg(e) FROM jsonb_array_elements(h.leases) e WHERE ` + liveLease + `), '[]'::jsonb)
    || jsonb_build_array(jsonb_build_object('c', $3::text, 'p', $4::int, 'u', now() + make_interval(mins => $5::int))),
  touched = now()
WHERE (SELECT count(*) < $6::int AND (count(*) = 0 OR coalesce(sum((e->>'p')::int), 0) + $4::int <= $7::int)
    FROM jsonb_array_elements(h.leases) e WHERE ` + liveLease + `)`

const unclaimSQL = `UPDATE hold_clients h SET leases = coalesce((SELECT jsonb_agg(e) FROM jsonb_array_elements(h.leases) e
    WHERE e->>'c' <> $3::text), '[]'::jsonb) WHERE h.kind = $1::text AND h.key_hash = $2::text`

// claimClient takes one lease per limit. A refused limit gives back the leases
// already taken and reports false.
func claimClient(limits []clientLimit, payCode string, places, minutes int) (bool, error) {
	for i, l := range limits {
		n, err := dbExecN(claimSQL, l.kind, l.hash, payCode, places, minutes, l.holds, l.places)
		if err != nil || n == 0 {
			unclaimClient(limits[:i], payCode)
			return false, err
		}
	}
	return true, nil
}

// unclaimClient drops the lease of payCode from every limit. A failure leaves
// the lease to run out with its hold.
func unclaimClient(limits []clientLimit, payCode string) {
	for _, l := range limits {
		_ = dbExec(unclaimSQL, l.kind, l.hash, payCode)
	}
}

// holdSlotForClient is holdSlot behind the connection limits. capped is true
// when a limit refused and nothing was held. A hold that fails or holds
// nothing gives the leases back.
func holdSlotForClient(limits []clientLimit, h holdIn, places int) (res holdResult, capped bool, err error) {
	ok, err := claimClient(limits, h.PayCode, places, h.minutes())
	if err != nil {
		return res, false, err
	}
	if !ok {
		return res, true, nil
	}
	res, err = holdSlot(h)
	if err != nil || res.OrderID == nil {
		unclaimClient(limits, h.PayCode)
	}
	return res, false, err
}

// holdCartForClient is holdCart behind the connection limits, as
// holdSlotForClient is for times. capped is true when a limit refused and
// nothing was held.
func holdCartForClient(limits []clientLimit, h holdIn, places int) (res holdResult, capped bool, err error) {
	ok, err := claimClient(limits, h.PayCode, places, h.minutes())
	if err != nil {
		return res, false, err
	}
	if !ok {
		return res, true, nil
	}
	res, err = holdCart(h)
	if err != nil || res.OrderID == nil {
		unclaimClient(limits, h.PayCode)
	}
	return res, false, err
}
