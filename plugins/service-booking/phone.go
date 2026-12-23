package main

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

type phoneRow struct {
	Date       string `json:"date"`  // local YYYY-MM-DD
	Start      string `json:"start"` // local HH:MM, a multiple of 5
	ServiceID  string `json:"service_id"`
	StaffID    int64  `json:"staff_id"`
	ResourceID int64  `json:"resource_id"` // 0 = none
	Name       string `json:"name"`
	Email      string `json:"email"`
	Phone      string `json:"phone"`
}

// phoneBookSQL takes the time of the person (and the room) and writes the
// booking, its item and the client in one statement: nothing is written when
// a cell is taken. $1 staff, $2 room or NULL, $3 start, $4 service id, $5 ref,
// $6 name, $7 email, $8 phone, $9 created by, $10 currency, $11 the travel
// minutes setting. The cells cover the duration and the service's buffer after
// it; a service at the customer's address also takes the person's travel
// minutes before and after (no room: a room is refused for such a service).
var phoneBookSQL = `WITH p AS (SELECT s.service_id, s.buffer_after_minutes AS buf,
    COALESCE(ss.duration_minutes, s.duration_minutes) AS dur, COALESCE(ss.price_cents, s.price_from_cents, 0) AS price,
    CASE WHEN s.location = 'at_customer' THEN $11::int ELSE 0 END AS tr, s.location AS loc
  FROM sbk_services s LEFT JOIN sbk_staff_services ss ON ss.service_id = s.service_id AND ss.staff_id = $1::bigint
  WHERE s.service_id = $4::text AND s.active),
 target AS (SELECT CASE
   WHEN NOT EXISTS (SELECT 1 FROM sbk_staff WHERE id = $1::bigint AND active AND bookable) THEN 'staff'
   WHEN NOT EXISTS (SELECT 1 FROM p) THEN 'service'
   WHEN EXISTS (SELECT 1 FROM sbk_staff_services WHERE service_id = $4::text)
     AND NOT EXISTS (SELECT 1 FROM sbk_staff_services WHERE service_id = $4::text AND staff_id = $1::bigint) THEN 'staff_service'
   WHEN $2::bigint IS NOT NULL AND (SELECT loc FROM p) = 'at_customer' THEN 'resource_service'
   WHEN $2::bigint IS NULL AND EXISTS (SELECT 1 FROM sbk_service_resources WHERE service_id = $4::text) THEN 'resource_needed'
   WHEN $2::bigint IS NOT NULL AND NOT EXISTS (SELECT 1 FROM sbk_resources WHERE id = $2::bigint AND active) THEN 'resource'
   WHEN $2::bigint IS NOT NULL AND EXISTS (SELECT 1 FROM sbk_service_resources WHERE service_id = $4::text)
     AND NOT EXISTS (SELECT 1 FROM sbk_service_resources WHERE service_id = $4::text AND resource_id = $2::bigint) THEN 'resource_service'
   ELSE '' END AS reason),
 w AS (SELECT $3::timestamptz - make_interval(mins => p.tr) AS s,
   $3::timestamptz + make_interval(mins => p.dur + p.buf + p.tr) AS e, $3::timestamptz AS vs, p.* FROM p),
 own AS (SELECT 'staff'::text AS kind, $1::bigint AS id UNION ALL SELECT 'resource', $2::bigint WHERE $2::bigint IS NOT NULL),
 ` + liveHitsCTE + `,
 ok AS (SELECT 1 AS one FROM target WHERE reason = '' AND NOT EXISTS (SELECT 1 FROM hit)),
 bid AS (SELECT nextval('sbk_bookings_id_seq') AS id FROM ok),
 ex AS (SELECT id FROM sbk_clients WHERE $7::text <> '' AND lower(email) = lower($7::text) ORDER BY id LIMIT 1),
 cl AS (INSERT INTO sbk_clients (name, email, phone) SELECT $6::text, $7::text, $8::text FROM ok
   WHERE NOT EXISTS (SELECT 1 FROM ex) RETURNING id),
 c AS (INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, booking_id)
   SELECT own.kind, own.id, g, bid.id FROM own, bid, w, generate_series(w.s, w.e - interval '5 minutes', interval '5 minutes') g
   ON CONFLICT ON CONSTRAINT sbk_cells_owner_cell DO UPDATE SET booking_id = EXCLUDED.booking_id, hold_id = NULL, expires_at = NULL
     WHERE ` + freeCellCond + `
   RETURNING 1),
 b AS (INSERT INTO sbk_bookings (id, ref, client_id, staff_id, source, status, starts_at, ends_at, payment_mode, deposit_cents,
     paid_cents, cells_wanted, cells_taken, total_cents, currency, created_by)
   SELECT bid.id, $5::text, COALESCE((SELECT id FROM ex), (SELECT id FROM cl)), $1::bigint, 'phone', 'confirmed', w.vs,
     w.vs + make_interval(mins => w.dur), 'none', 0, 0, (SELECT count(*) FROM own) * ((w.dur + w.buf + 2 * w.tr) / 5),
     (SELECT count(*) FROM c), w.price, $10::text, $9::text
   FROM bid, w RETURNING id, ref, starts_at, ends_at),
 i AS (INSERT INTO sbk_booking_items (booking_id, position, kind, service_id, staff_id, resource_id, starts_at, ends_at,
     duration_minutes, buffer_after_minutes, price_cents, travel_minutes)
   SELECT b.id, 1, 'service', w.service_id, $1::bigint, $2::bigint, w.vs, w.vs + make_interval(mins => w.dur), w.dur, w.buf, w.price, w.tr
   FROM b, w RETURNING 1)
SELECT jsonb_build_object('reason', (SELECT reason FROM target), 'id', (SELECT id FROM b), 'ref', (SELECT ref FROM b),
  'starts_at', (SELECT starts_at FROM b), 'ends_at', (SELECT ends_at FROM b),
  'hits', COALESCE((SELECT jsonb_agg(jsonb_build_object('kind', kind, 'first', first, 'end', e, 'label', label) ORDER BY first) FROM hit), '[]'::jsonb))`

// validPhoneRow checks the request; msg is empty when it is fine.
func validPhoneRow(in phoneRow) string {
	name := strings.TrimSpace(in.Name)
	switch {
	case !validName(name, 200):
		return "the client name is 1 to 200 characters"
	case !validEmail(strings.TrimSpace(in.Email)):
		return "the email address is not valid"
	case utf8.RuneCountInString(in.Phone) > 40 || hasControl(in.Phone):
		return "the phone number is up to 40 characters"
	case !serviceIDPattern.MatchString(in.ServiceID):
		return "pick a service"
	case in.StaffID < 1:
		return "pick a person"
	case in.ResourceID < 0:
		return "pick a room"
	}
	if _, ok := parseDate(in.Date); !ok {
		return "the date is YYYY-MM-DD"
	}
	if min, ok := parseClock(in.Start); !ok || min >= 1440 {
		return "the time is HH:MM in steps of 5 minutes"
	}
	return ""
}

type phoneOut struct {
	Reason   string    `json:"reason"`
	ID       *int64    `json:"id"`
	Ref      string    `json:"ref"`
	StartsAt string    `json:"starts_at"`
	EndsAt   string    `json:"ends_at"`
	Hits     []cellHit `json:"hits"`
}

// servePhoneBook is POST /admin/bookings for owner and editor: a phone
// booking that takes the time of one person (and one room) from the start for
// the service's duration plus its buffer. Cancelling comes with the front desk.
func servePhoneBook(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	op, in, bad := readOp[phoneRow](r)
	if bad != nil {
		return *bad
	}
	if op == "delete" {
		return failReply(http.StatusBadRequest, "cancelling a booking comes with the front desk in a later version")
	}
	if msg := validPhoneRow(in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return *bad
	}
	day, _ := parseDate(in.Date)
	min, _ := parseClock(in.Start)
	start := localInstant(day, min, set.Loc).UTC()
	var room any
	if in.ResourceID > 0 {
		room = in.ResourceID
	}
	var out phoneOut
	var err error
	// A reference collision is retried once with a new reference.
	for try := 0; try < 2; try++ {
		var ref string
		if ref, err = newBookingRef(); err != nil {
			return unavailable()
		}
		out = phoneOut{}
		err = dbJSON(phoneBookSQL, &out, in.StaffID, room, start.Format("2006-01-02T15:04:05Z"), in.ServiceID, ref,
			strings.TrimSpace(in.Name), strings.TrimSpace(in.Email), in.Phone, r.User.ID, set.Currency, set.TravelMinutes)
		if !hostMessageHas(err, "sbk_bookings_ref_key") {
			break
		}
	}
	switch {
	case isLostRace(err):
		return failReply(http.StatusConflict, "just taken, try again")
	case err != nil:
		return unavailable()
	}
	switch out.Reason {
	case "":
	case "staff":
		return failReply(http.StatusNotFound, "person not found")
	case "service":
		return failReply(http.StatusNotFound, "service not found")
	case "resource":
		return failReply(http.StatusNotFound, "room not found")
	case "staff_service":
		return failReply(http.StatusBadRequest, "that person does not do this service")
	default:
		return failReply(http.StatusBadRequest, "pick one of the service's rooms")
	}
	if len(out.Hits) > 0 {
		return failReply(http.StatusConflict, "already taken: "+hitsText(out.Hits, set.Loc))
	}
	if out.ID == nil {
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": *out.ID, "ref": out.Ref,
		"starts_at": out.StartsAt, "ends_at": out.EndsAt})
}
