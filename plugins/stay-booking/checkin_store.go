package main

import (
	"encoding/json"
	"errors"
	"time"
)

// Check-in rows. Nothing here selects fields_sealed: only the admin card and
// export read it, and they open it per row.

type checkinRow struct {
	Status      string `json:"status"`
	Preset      string `json:"preset"`
	ArrivalTime string `json:"arrival_time"`
	CarPlate    string `json:"car_plate"`
	Requests    string `json:"requests"`
	SignedName  string `json:"signed_name"`
	SignedAt    string `json:"signed_at"`
}

type guestRow struct {
	No          int               `json:"no"`
	FirstName   string            `json:"first_name"`
	Surname     string            `json:"surname"`
	Nationality string            `json:"nationality"`
	BirthDate   string            `json:"birth_date"`
	Masked      map[string]string `json:"masked"`
	HasSealed   bool              `json:"has_sealed"`
	Complete    bool              `json:"complete"`
	Deleted     bool              `json:"deleted"`
}

// checkinView is a booking, its check-in row and its guests, found by a
// valid check-in token.
type checkinView struct {
	BookingID      int64
	Code           string
	Status         string
	GuestName      string
	GuestEmail     string
	Room           string
	RoomTypeID     string
	Kind           string // stay_kind of the room type, set by the card page; "" = room
	Unit           string
	CheckIn        string
	CheckOut       string
	SiteOrigin     string
	Currency       string
	BookingArrival string
	Adults         int
	Balance        int64
	CityTax        int64
	C              checkinRow
	Guests         []guestRow
	Token          string
}

// checkinViewSQL is one statement: the booking by its secret (the secret
// itself and the pay code stay out of the answer), its room, check-in row and
// guests.
const checkinViewSQL = `SELECT COALESCE((SELECT jsonb_build_object(
    'b', to_jsonb(b) - 'secret' - 'pay_code', 'room', rt.name, 'unit', u.label,
    'c', (SELECT to_jsonb(c) FROM stay_checkin c WHERE c.booking_id = b.id),
    'g', COALESCE((SELECT jsonb_agg(jsonb_build_object('no', g.guest_no, 'first_name', g.first_name,
        'surname', g.surname, 'nationality', g.nationality, 'birth_date', g.birth_date,
        'masked', g.fields_masked, 'has_sealed', g.fields_sealed <> '', 'complete', g.complete,
        'deleted', g.deleted_at IS NOT NULL) ORDER BY g.guest_no)
      FROM stay_checkin_guests g WHERE g.booking_id = b.id), '[]'::jsonb))
  FROM stay_bookings b
  LEFT JOIN stay_room_types rt ON rt.id = b.room_type_id
  LEFT JOIN stay_units u ON u.id = b.unit_id
  WHERE b.secret = $1), 'null'::jsonb)`

// checkinBySecretToken finds the booking of a check-in link. Any problem (bad
// format, bad signature, wrong kind, unknown booking, a host error) is the
// same answer: nil, false. A token of the wrong shape makes no host call.
func checkinBySecretToken(tok string) (*checkinView, bool) {
	if !tokenRe.MatchString(tok) {
		return nil, false
	}
	key, err := hmacSecret()
	if err != nil {
		return nil, false
	}
	secret, ok := verifyToken(key, kindCheckin, tok)
	if !ok {
		return nil, false
	}
	var doc *struct {
		B struct {
			ID           int64  `json:"id"`
			Code         string `json:"code"`
			Status       string `json:"status"`
			GuestName    string `json:"guest_name"`
			GuestEmail   string `json:"guest_email"`
			RoomTypeID   string `json:"room_type_id"`
			CheckIn      string `json:"check_in"`
			CheckOut     string `json:"check_out"`
			SiteOrigin   string `json:"site_origin"`
			Currency     string `json:"currency"`
			ArrivalTime  string `json:"arrival_time"`
			Adults       int    `json:"adults"`
			BalanceCents int64  `json:"balance_cents"`
			CityTaxCents int64  `json:"city_tax_cents"`
		} `json:"b"`
		Room string      `json:"room"`
		Unit string      `json:"unit"`
		C    *checkinRow `json:"c"`
		G    []guestRow  `json:"g"`
	}
	if err := dbJSON(checkinViewSQL, &doc, secret); err != nil || doc == nil {
		return nil, false
	}
	v := &checkinView{
		BookingID: doc.B.ID, Code: doc.B.Code, Status: doc.B.Status, GuestName: doc.B.GuestName,
		GuestEmail: doc.B.GuestEmail, Room: doc.Room, RoomTypeID: doc.B.RoomTypeID, Unit: doc.Unit, CheckIn: doc.B.CheckIn,
		CheckOut: doc.B.CheckOut, SiteOrigin: doc.B.SiteOrigin, Currency: doc.B.Currency,
		BookingArrival: doc.B.ArrivalTime, Adults: doc.B.Adults, Balance: doc.B.BalanceCents,
		CityTax: doc.B.CityTaxCents, Guests: doc.G, Token: tok,
		C: checkinRow{Status: ckNone},
	}
	if doc.C != nil {
		v.C = *doc.C
	}
	return v, true
}

// usable reports whether the link still opens check-in: the booking is
// confirmed or arrived and today (hotel time) is not after the check-out
// day. Dates are YYYY-MM-DD, so strings compare as dates.
func (v *checkinView) usable(today string) bool {
	return (v.Status == "confirmed" || v.Status == "arrived") && today <= v.CheckOut
}

// guest returns the stored row of guest n, or the zero row.
func (v *checkinView) guest(n int) guestRow {
	for _, g := range v.Guests {
		if g.No == n {
			return g
		}
	}
	return guestRow{No: n}
}

// cleanArrival applies the arrival step's rules: a time like 18:00 or none,
// the plate up to 20 characters, the request up to 500, control characters
// turned into spaces. ok is false for a time that is not HH:MM.
func cleanArrival(arrival, plate, requests string) (a, p, r string, ok bool) {
	a = plainText(arrival, false)
	if a != "" && !arrivalRe.MatchString(a) {
		return "", "", "", false
	}
	return a, capRunes(plainText(plate, false), 20), capRunes(plainText(requests, false), 500), true
}

var errBadArrival = errors.New("arrival time is not HH:MM")

// saveArrival stores the arrival step and marks check-in started. It returns
// false when the booking is already checked in (nothing changes then).
func saveArrival(bid int64, preset, arrival, plate, requests string) (bool, error) {
	a, p, r, ok := cleanArrival(arrival, plate, requests)
	if !ok {
		return false, errBadArrival
	}
	n, err := dbExecN(`INSERT INTO stay_checkin (booking_id, preset, arrival_time, car_plate, requests, status)
VALUES ($1, $2, $3, $4, $5, 'partial')
ON CONFLICT (booking_id) DO UPDATE SET preset = EXCLUDED.preset, arrival_time = EXCLUDED.arrival_time,
  car_plate = EXCLUDED.car_plate, requests = EXCLUDED.requests, status = 'partial', updated_at = now()
WHERE stay_checkin.status <> 'done'`, bid, preset, a, p, r)
	return n > 0, err
}

// guestBasic is the part of a guest that is stored in plain columns.
type guestBasic struct {
	FirstName, Surname, Nationality, BirthDate string
}

// saveCheckinGuest upserts one guest in one statement. keepSealed leaves the
// stored blob and masked hints as they are (the guest typed none of the
// document fields again). A guest whose data retention already deleted is not
// written.
func saveCheckinGuest(bid int64, n int, basic guestBasic, sealed string, keepSealed bool, masked map[string]string, complete bool) error {
	if masked == nil {
		masked = map[string]string{}
	}
	m, err := json.Marshal(masked)
	if err != nil {
		return err
	}
	return dbExec(`INSERT INTO stay_checkin_guests (booking_id, guest_no, first_name, surname, nationality, birth_date,
  fields_sealed, fields_masked, complete)
VALUES ($1, $2, $3, $4, $5, NULLIF($6::text, '')::date, $7, $8::jsonb, $9::boolean)
ON CONFLICT (booking_id, guest_no) DO UPDATE SET first_name = EXCLUDED.first_name, surname = EXCLUDED.surname,
  nationality = EXCLUDED.nationality, birth_date = EXCLUDED.birth_date,
  fields_sealed = CASE WHEN $10::boolean THEN stay_checkin_guests.fields_sealed ELSE EXCLUDED.fields_sealed END,
  fields_masked = CASE WHEN $10::boolean THEN stay_checkin_guests.fields_masked ELSE EXCLUDED.fields_masked END,
  complete = EXCLUDED.complete, updated_at = now()
WHERE stay_checkin_guests.deleted_at IS NULL`,
		bid, n, basic.FirstName, basic.Surname, basic.Nationality, basic.BirthDate, sealed, string(m), complete, keepSealed)
}

// signCheckin stores the typed name and the time and marks check-in done. A
// second call changes nothing and still reports success.
func signCheckin(bid int64, name string, at time.Time) (bool, error) {
	n, err := dbExecN(`INSERT INTO stay_checkin (booking_id, status, signed_name, signed_at)
VALUES ($1, 'done', $2, $3::timestamptz)
ON CONFLICT (booking_id) DO UPDATE SET status = 'done', signed_name = EXCLUDED.signed_name,
  signed_at = EXCLUDED.signed_at, updated_at = now()
WHERE stay_checkin.status <> 'done'`, bid, name, at.UTC().Format(time.RFC3339))
	return n > 0, err
}

// checkinStatusFor is the only check-in state other parts may read: for each
// booking id none, partial or done. Ids without a row are none.
func checkinStatusFor(ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	for _, id := range ids {
		out[id] = ckNone
	}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID     int64  `json:"id"`
		Status string `json:"status"`
	}
	if err := dbJSON(`SELECT COALESCE(jsonb_agg(jsonb_build_object('id', booking_id, 'status', status)), '[]'::jsonb)
FROM stay_checkin WHERE booking_id IN (SELECT value::bigint FROM jsonb_array_elements_text($1::jsonb))`, &rows, string(list)); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.Status == ckPartial || r.Status == ckDone {
			out[r.ID] = r.Status
		}
	}
	return out, nil
}

// arrivalPrefill is the arrival time the first step starts with: what the
// guest saved here, else the booking's free text when it is a time.
func arrivalPrefill(v *checkinView) string {
	if v.C.ArrivalTime != "" {
		return v.C.ArrivalTime
	}
	if arrivalRe.MatchString(v.BookingArrival) {
		return v.BookingArrival
	}
	return ""
}
