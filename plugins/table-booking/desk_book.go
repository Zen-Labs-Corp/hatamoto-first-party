package main

import (
	"net/http"
	"slices"
	"strings"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("POST /admin/desk/bookings", serveDeskBook)
}

// deskConsentText is the wording stored with a guest the desk signs up for
// news by phone.
const deskConsentText = "Agreed when booking by phone to receive news from the venue."

// deskIn is the body of POST /admin/desk/bookings.
type deskIn struct {
	Kind     string  `json:"kind"`       // phone | walk_in
	Date     string  `json:"date"`       // YYYY-MM-DD; walk_in: today
	Time     string  `json:"time"`       // HH:MM; walk_in: "" = the current 15 minute cell
	Service  int64   `json:"service_id"` // the sitting
	Party    int     `json:"party"`
	Tables   []int64 `json:"tables"`     // optional: seat exactly these tables
	Name     string  `json:"name"`       // phone: required; walk_in: "Walk-in" when empty
	Email    string  `json:"email"`      // optional
	Phone    string  `json:"phone"`      // optional
	Occasion string  `json:"occasion"`   // one of occasions
	Notes    string  `json:"notes"`      // dietary note, sealed, 500 characters
	Staff    string  `json:"staff_note"` // plain, 300 characters
	News     bool    `json:"news"`       // only with an email
}

// maxDeskTables is the most tables one desk entry names.
const maxDeskTables = 20

// deskConfirmSQL turns a held booking of the desk into a confirmed (phone) or
// seated (walk-in) one in ONE statement, as confirmSQL does for a guest. The
// differences: a guest record only when an email is given, no per-email limit,
// no owner mail, the confirm mail only for a phone entry with an email, and the
// source and staff note are stored. A desk entry never needs a reminder: its
// reminder is marked queued unless a phone guest with an email books ahead of
// the reminder window. Arguments: $1 booking, $2 name, $3 email, $4 phone,
// $5 news, $6 consent text, $7 occasion, $8 sealed note (or null), $9 sealed
// manage secret (or null), $10 reference prefix, $11 reminder hours,
// $12 source (phone or walk_in), $13 staff note (or null).
const deskConfirmSQL = `WITH h AS (SELECT id FROM tb_holds WHERE id = (SELECT hold_id FROM tb_bookings WHERE id = $1::bigint AND status = 'held') FOR UPDATE),
g AS (INSERT INTO tb_guests (email, name, phone, news_opt_in, news_consent_at, news_consent_text)
  SELECT lower($3::text), $2::text, NULLIF($4::text, ''), $5::bool, CASE WHEN $5::bool THEN now() END, CASE WHEN $5::bool THEN $6::text END
  FROM h WHERE $3::text <> ''
  ON CONFLICT (email) DO UPDATE SET updated_at = now(),
    name = COALESCE(NULLIF(tb_guests.name, ''), EXCLUDED.name),
    phone = COALESCE(NULLIF(tb_guests.phone, ''), EXCLUDED.phone)
  RETURNING id),
c AS (UPDATE tb_table_claims SET booking_id = $1::bigint, hold_id = NULL
  WHERE hold_id = (SELECT id FROM h) AND booking_id IS NULL RETURNING 1),
d AS (DELETE FROM tb_holds WHERE id IN (SELECT id FROM h) RETURNING 1),
u AS (UPDATE tb_bookings b SET status = CASE WHEN $12::text = 'walk_in' THEN 'seated' ELSE 'confirmed' END,
    source = $12::text, seated_at = CASE WHEN $12::text = 'walk_in' THEN now() END,
    ref = $10::text || '-' || nextval('tb_booking_ref_seq')::text, hold_id = NULL,
    guest_id = (SELECT id FROM g), name = $2::text, email = NULLIF(lower($3::text), ''), phone = NULLIF($4::text, ''), occasion = $7::text,
    diet_sealed = $8::text, staff_note = NULLIF($13::text, ''), token_sealed = $9::text,
    claims_taken = (SELECT count(*) FROM c), counts_taken = b.counts_expected,
    reminder_queued_at = CASE WHEN $3::text = '' OR $12::text = 'walk_in' OR b.starts_at - make_interval(hours => $11::int) <= now() THEN now() END,
    confirmed_at = now(), updated_at = now()
  WHERE b.id = $1::bigint AND b.status = 'held' AND EXISTS (SELECT 1 FROM h) RETURNING b.id, b.ref, b.status),
q AS (INSERT INTO tb_mail_queue (kind, booking_id) SELECT 'confirm', id FROM u WHERE $3::text <> '' AND $12::text = 'phone' RETURNING 1)
SELECT jsonb_build_object('outcome', CASE WHEN EXISTS (SELECT 1 FROM u) THEN 'confirmed' ELSE 'none' END,
  'ref', (SELECT ref FROM u), 'status', (SELECT status FROM u))`

// deskEntry validates the body. A walk-in is for today, from the current
// quarter hour unless a time is given. It returns the entry, ready for the
// hold, and false for a body that is not an entry.
func deskEntry(in deskIn, s engineSettings) (deskIn, bool) {
	in.Name, in.Email, in.Phone = strings.TrimSpace(in.Name), strings.TrimSpace(in.Email), strings.TrimSpace(in.Phone)
	in.Notes, in.Staff = strings.TrimSpace(in.Notes), strings.TrimSpace(in.Staff)
	switch in.Kind {
	case "phone":
		if !validText(in.Name, 100) {
			return in, false
		}
	case "walk_in":
		today := today(s.Loc).String()
		if in.Date != "" && in.Date != today {
			return in, false
		}
		in.Date = today
		if in.Time == "" {
			in.Time = now().In(s.Loc).Truncate(cellLen).Format("15:04")
		}
		if in.Name == "" {
			in.Name = "Walk-in"
		}
		if !validText(in.Name, 100) {
			return in, false
		}
	default:
		return in, false
	}
	if _, ok := parseDate(in.Date); !ok || !validID(in.Service) || in.Party < 1 || in.Party > deskPartyMax {
		return in, false
	}
	if _, ok := minutes(in.Time); !ok || len(in.Tables) > maxDeskTables {
		return in, false
	}
	for _, id := range in.Tables {
		if !validID(id) {
			return in, false
		}
	}
	if in.Email != "" {
		if !validEmail(in.Email) {
			return in, false
		}
		in.Email = strings.ToLower(in.Email)
	}
	in.News = in.News && in.Email != ""
	if !validPhone(in.Phone) || !validNote(in.Notes, 500) || !validNote(in.Staff, 300) || !slices.Contains(occasions, in.Occasion) {
		return in, false
	}
	return in, true
}

// serveDeskBook is POST /admin/desk/bookings: a phone booking or a walk-in
// the desk enters. It takes the same race-safe hold as the web, with the
// desk's options, and confirms it with deskConfirmSQL. Area holds of paid
// private-space enquiries stay: the answer is 409 area_held.
func serveDeskBook(r sdk.HTTPRequest) sdk.HTTPResponse {
	var body deskIn
	if !decodeBody(r, &body) {
		return badRequest()
	}
	s, err := readEngineSettings()
	if err != nil {
		logStep("desk_book", err)
		return unavailable()
	}
	in, ok := deskEntry(body, s)
	if !ok {
		return badRequest()
	}
	res, err := holdWith(holdRequest{Date: in.Date, Time: in.Time, Party: in.Party, ServiceID: in.Service},
		holdOpts{Desk: true, Tables: in.Tables})
	if err != nil {
		logStep("desk_hold", err)
		return unavailable()
	}
	switch res.Status {
	case "held":
	case "area_held":
		return failReply(http.StatusConflict, "area_held")
	case "invalid":
		return badRequest()
	default:
		return failReply(http.StatusConflict, "unavailable")
	}
	tok, diet, noteKept := sealDetails(res.BookingID, res.Secret, in.Notes)
	var staffNote any
	if in.Staff != "" {
		staffNote = in.Staff
	}
	var out struct {
		Outcome string `json:"outcome"`
		Ref     string `json:"ref"`
		Status  string `json:"status"`
	}
	err = dbJSON(deskConfirmSQL, &out, res.BookingID, in.Name, in.Email, in.Phone, in.News, deskConsentText, in.Occasion, diet, tok,
		refPrefix(s.Venue), s.ReminderHours, in.Kind, staffNote)
	if isLostRace(err) || (err == nil && out.Outcome != "confirmed") {
		return failReply(http.StatusConflict, "unavailable")
	}
	if err != nil {
		logStep("desk_confirm", err)
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "status": out.Status, "id": res.BookingID, "ref": out.Ref, "note_kept": noteKept})
}
