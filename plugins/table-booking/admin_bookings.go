package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("POST /admin/bookings/{id}/no-show", serveNoShow)
}

// markNoShowSQL sets a confirmed booking whose time has come to no_show. The
// claims and counters stay as they are: a no-show keeps its table for the
// evening. The answer says whether the booking exists, whether this call moved
// it and whether it was a no-show already. $1 the booking id.
const markNoShowSQL = `WITH u AS (UPDATE tb_bookings SET status = 'no_show', no_show_at = now(), updated_at = now()
   WHERE id = $1::bigint AND status = 'confirmed' AND starts_at <= now() RETURNING 1)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM tb_bookings WHERE id = $1::bigint), 'moved', (SELECT count(*) FROM u),
  'was', EXISTS (SELECT 1 FROM tb_bookings WHERE id = $1::bigint AND status = 'no_show'))`

// feeMarked is the reply when the booking is a no-show and nothing was charged.
const feeMarked = "marked"

// serveNoShow is POST /admin/bookings/{id}/no-show {"charge": bool}: the desk
// marks a booking whose time has come as a no-show and, with charge, takes the
// no-show fee the guest agreed to. The owner and an editor may both do it. The
// amount is the booking's own, never a body field.
func serveNoShow(r sdk.HTTPRequest) sdk.HTTPResponse {
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var body struct {
		Charge bool `json:"charge"`
	}
	if !decodeBody(r, &body) {
		return badRequest()
	}
	var m struct {
		Found bool  `json:"found"`
		Moved int64 `json:"moved"`
		Was   bool  `json:"was"`
	}
	if err := dbJSON(markNoShowSQL, &m, id); err != nil {
		logStep("no_show", err)
		return unavailable()
	}
	if !m.Found {
		return failReply(http.StatusNotFound, "not found")
	}
	if !body.Charge {
		if m.Moved == 0 && !m.Was {
			return jsonReply(http.StatusOK, map[string]string{"status": feeNotAllowed})
		}
		return jsonReply(http.StatusOK, map[string]string{"status": feeMarked})
	}
	res, err := chargeNoShow(id, r.User.Role)
	if err != nil {
		logStep("no_show_charge", err)
	}
	return jsonReply(http.StatusOK, map[string]string{"status": res.Outcome})
}
