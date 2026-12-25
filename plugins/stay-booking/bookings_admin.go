package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// Admin views of bookings. A reply is always built from the explicit structs
// below: the booking's link secret, pay code and Stripe ids are never selected.

const (
	bookingsPage = 50
	maxNoteChars = 2000
)

var bookingStatuses = map[string]bool{
	"held": true, "confirmed": true, "cancelled": true, "expired": true, "failed": true,
	"attention": true, "no_show": true, "arrived": true, "departed": true,
}

// bookingFilter is the validated query of the list and the CSV.
type bookingFilter struct {
	pattern, status, source, from, to string
	balance                           string // "" or "due": confirmed or arrived bookings that still owe a balance
	cursor                            int64
}

// likeEscape makes s a literal inside an ILIKE pattern (ESCAPE '\').
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func queryValue(r sdk.HTTPRequest, key string) string {
	if v := r.Query[key]; len(v) > 0 {
		return strings.TrimSpace(v[0])
	}
	return ""
}

// parseBookingFilter reads q, status, source, from, to, balance and cursor. msg is
// empty when the query is fine.
func parseBookingFilter(r sdk.HTTPRequest) (f bookingFilter, msg string) {
	if q := queryValue(r, "q"); q != "" {
		if utf8.RuneCountInString(q) > 100 || !utf8.ValidString(q) {
			return f, "search is too long"
		}
		f.pattern = "%" + likeEscape(q) + "%"
	}
	f.status, f.source = queryValue(r, "status"), queryValue(r, "source")
	if f.status != "" && !bookingStatuses[f.status] {
		return f, "unknown status"
	}
	if f.source != "" && f.source != "direct" && f.source != "manual" {
		return f, "unknown source"
	}
	if f.balance = queryValue(r, "balance"); f.balance != "" && f.balance != "due" {
		return f, "unknown balance filter"
	}
	for _, d := range []struct {
		key string
		dst *string
	}{{"from", &f.from}, {"to", &f.to}} {
		*d.dst = queryValue(r, d.key)
		if *d.dst == "" {
			continue
		}
		if _, err := time.Parse(dateLayout, *d.dst); err != nil {
			return f, "dates are YYYY-MM-DD"
		}
	}
	if c := queryValue(r, "cursor"); c != "" {
		n, err := strconv.ParseInt(c, 10, 64)
		if err != nil || n < 1 {
			return f, "bad cursor"
		}
		f.cursor = n
	}
	return f, ""
}

// balanceOwedSQL is the predicate of a booking that still owes its balance:
// confirmed or arrived, a balance due date, nothing paid yet. The "Balance
// due" filter and the calendar banner share it.
const balanceOwedSQL = `b.status IN ('confirmed', 'arrived') AND b.balance_due IS NOT NULL
  AND b.balance_paid_at IS NULL AND b.balance_cents > 0`

// bookingWhere ($1 pattern, $2 status, $3 source, $4 from, $5 to, $7 balance
// filter) is the filter of the list and the CSV. Without a status the
// abandoned web holds (held, expired, failed) are left out. from and to bound
// the check-in date. $7 is "" or "due" (only bookings that owe the balance).
const bookingWhere = `(($2::text = '' AND b.status NOT IN ('held', 'expired', 'failed')) OR b.status = $2::text)
  AND ($3::text = '' OR b.source = $3::text)
  AND ($4::text = '' OR b.check_in >= $4::date)
  AND ($5::text = '' OR b.check_in <= $5::date)
  AND ($7::text = '' OR (` + balanceOwedSQL + `))
  AND ($1::text = '' OR b.code ILIKE $1::text ESCAPE '\' OR b.guest_name ILIKE $1::text ESCAPE '\'
       OR b.guest_email ILIKE $1::text ESCAPE '\')`

// bookingListSQL adds $6: only rows older than this id (0 = from the newest).
const bookingListSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', x.id, 'code', x.code, 'guest_name', x.guest_name,
  'unit_label', x.label, 'check_in', x.check_in, 'check_out', x.check_out, 'status', x.status,
  'paid_cents', x.paid_cents, 'balance_cents', x.balance_cents, 'currency', x.currency, 'source', x.source,
  'balance_due', x.balance_due, 'balance_paid_at', x.balance_paid_at) ORDER BY x.id DESC), '[]'::jsonb)
FROM (SELECT b.*, COALESCE(u.label, '') AS label FROM stay_bookings b LEFT JOIN stay_units u ON u.id = b.unit_id
  WHERE ` + bookingWhere + ` AND ($6::bigint = 0 OR b.id < $6::bigint) ORDER BY b.id DESC LIMIT 51) x`

type bookingListRow struct {
	ID            int64  `json:"id"`
	Code          string `json:"code"`
	GuestName     string `json:"guest_name"`
	UnitLabel     string `json:"unit_label"`
	CheckIn       string `json:"check_in"`
	CheckOut      string `json:"check_out"`
	Status        string `json:"status"`
	PaidCents     int64  `json:"paid_cents"`
	BalanceCents  int64  `json:"balance_cents"`
	Currency      string `json:"currency"`
	Source        string `json:"source"`
	BalanceDue    string `json:"balance_due,omitempty"`
	BalancePaidAt string `json:"balance_paid_at,omitempty"`
}

// serveBookingList is GET /admin/bookings for owner and editor.
func serveBookingList(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	f, msg := parseBookingFilter(r)
	if msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	var rows []bookingListRow
	if err := dbJSON(bookingListSQL, &rows, f.pattern, f.status, f.source, f.from, f.to, f.cursor, f.balance); err != nil {
		return unavailable()
	}
	if rows == nil {
		rows = []bookingListRow{}
	}
	var next *int64
	if len(rows) > bookingsPage {
		rows = rows[:bookingsPage]
		next = &rows[bookingsPage-1].ID
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "rows": rows, "next_cursor": next})
}

type bookingNote struct {
	Body      string `json:"body"`
	AuthorID  string `json:"author_id"`
	CreatedAt string `json:"created_at"`
}

type bookingUnit struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
}

// bookingDetail is what the booking page shows: no secret, no pay code, no
// Stripe ids.
type bookingDetail struct {
	ID             int64           `json:"id"`
	Code           string          `json:"code"`
	GuestName      string          `json:"guest_name"`
	GuestEmail     string          `json:"guest_email"`
	GuestPhone     string          `json:"guest_phone"`
	ArrivalTime    string          `json:"arrival_time"`
	Unit           bookingUnit     `json:"unit"`
	RoomType       string          `json:"room_type"`
	CheckIn        string          `json:"check_in"`
	CheckOut       string          `json:"check_out"`
	Nights         int             `json:"nights"`
	Adults         int             `json:"adults"`
	Children       int             `json:"children"`
	RatePlanName   string          `json:"rate_plan_name"`
	Quote          json.RawMessage `json:"quote"`
	TotalCents     int64           `json:"total_cents"`
	PaidCents      int64           `json:"paid_cents"`
	BalanceCents   int64           `json:"balance_cents"`
	RefundedCents  int64           `json:"refunded_cents"`
	CityTaxCents   int64           `json:"city_tax_cents"`
	Currency       string          `json:"currency"`
	Status         string          `json:"status"`
	Source         string          `json:"source"`
	PayMode        string          `json:"pay_mode"`
	CancelDeadline *string         `json:"cancel_deadline"`
	Notes          []bookingNote   `json:"notes"`
	CanRefund      bool            `json:"can_refund"`
	Checkin        string          `json:"checkin,omitempty"`     // checkinState, as on Today; unset when unknown
	CheckinURL     string          `json:"checkin_url,omitempty"` // the finished link only; unset when none applies
}

// bookingDetailSQL ($1 booking id) is one jsonb cell, null when there is none.
const bookingDetailSQL = `SELECT COALESCE((SELECT jsonb_build_object('id', b.id, 'code', b.code, 'guest_name', b.guest_name,
  'guest_email', b.guest_email, 'guest_phone', b.guest_phone, 'arrival_time', b.arrival_time,
  'unit', jsonb_build_object('id', COALESCE(b.unit_id, 0), 'label', COALESCE(u.label, '')), 'room_type', COALESCE(rt.name, ''),
  'check_in', b.check_in, 'check_out', b.check_out, 'nights', b.check_out - b.check_in,
  'adults', b.adults, 'children', b.children, 'rate_plan_name', b.rate_plan_name, 'quote', b.quote,
  'total_cents', b.total_cents, 'paid_cents', b.paid_cents, 'balance_cents', b.balance_cents,
  'refunded_cents', b.refunded_cents, 'city_tax_cents', b.city_tax_cents, 'currency', b.currency,
  'status', b.status, 'source', b.source, 'pay_mode', b.pay_mode, 'cancel_deadline', b.cancel_deadline,
  'notes', (SELECT COALESCE(jsonb_agg(jsonb_build_object('body', n.body, 'author_id', n.author_id, 'created_at', n.created_at)
      ORDER BY n.created_at DESC, n.id DESC), '[]'::jsonb)
    FROM (SELECT * FROM stay_notes WHERE booking_id = b.id ORDER BY created_at DESC, id DESC LIMIT 50) n))
  FROM stay_bookings b LEFT JOIN stay_units u ON u.id = b.unit_id LEFT JOIN stay_room_types rt ON rt.id = b.room_type_id
  WHERE b.id = $1), 'null'::jsonb)`

// bookingID reads {id}; ok is false for anything that is not a positive number.
func bookingID(r sdk.HTTPRequest) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValues["id"], 10, 64)
	return id, err == nil && id > 0
}

// serveBookingDetail is GET /admin/bookings/{id} for owner and editor.
func serveBookingDetail(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := bookingID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var d *bookingDetail
	if err := dbJSON(bookingDetailSQL, &d, id); err != nil {
		return unavailable()
	}
	if d == nil {
		return failReply(http.StatusNotFound, "not found")
	}
	if d.Notes == nil {
		d.Notes = []bookingNote{}
	}
	if len(d.Quote) == 0 {
		d.Quote = json.RawMessage("[]")
	}
	d.CanRefund = r.User.Role == "owner" && d.Status == "confirmed"
	// Fail open: a lookup error only leaves the check-in line unset.
	if d.Source != "ical" {
		if status, err := checkinStatusFor([]int64{id}); err == nil {
			st := status[id]
			d.Checkin = checkinState(st == ckPartial || st == ckDone, st == ckDone)
		}
		fs, _ := readFlowSettings()
		if l := newCheckinLinker(hotelToday(fs.Loc)); l.on {
			if secrets, err := checkinSecrets([]int64{id}); err == nil {
				if r, ok := secrets[id]; ok {
					d.CheckinURL = l.url(r.Secret, r.Status, r.CheckOut, r.Origin)
				}
			}
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "booking": d})
}

// insertNote adds a staff note; false when the booking does not exist. The
// author is the admin user's id (a long id is cut to the column's 64).
func insertNote(id int64, body, author string) (bool, error) {
	n, err := dbExecN(`INSERT INTO stay_notes (booking_id, body, author_id)
SELECT $1, $2, $3 WHERE EXISTS (SELECT 1 FROM stay_bookings WHERE id = $1)`, id, body, capRunes(author, 64))
	return n > 0, err
}

// serveBookingNote is POST /admin/bookings/{id}/notes for owner and editor.
func serveBookingNote(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := bookingID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var in struct {
		Body string `json:"body"`
	}
	if msg := decodeBody(r, &in); msg != "" {
		return failReply(http.StatusBadRequest, msg)
	}
	body := strings.TrimSpace(in.Body)
	if n := utf8.RuneCountInString(body); n < 1 || n > maxNoteChars || !utf8.ValidString(body) {
		return failReply(http.StatusBadRequest, "a note is 1 to 2000 characters")
	}
	added, err := insertNote(id, body, r.User.ID)
	switch {
	case err != nil:
		return unavailable()
	case !added:
		return failReply(http.StatusNotFound, "not found")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}

// moveBookingSQL ($1 booking, $2 unit) moves every night of a confirmed or
// arrived booking to another active unit of its room type, in one statement:
// either all nights and the booking move, or nothing does. A night that is
// taken on the target unit raises stay_nights_unit_night and the statement
// rolls back.
const moveBookingSQL = `WITH b AS (SELECT id, check_in, check_out, room_type_id FROM stay_bookings
  WHERE id = $1 AND status IN ('confirmed', 'arrived') FOR UPDATE),
u AS (SELECT su.id FROM stay_units su, b WHERE su.id = $2 AND su.active AND su.room_type_id = b.room_type_id),
moved AS (UPDATE stay_nights SET unit_id = (SELECT id FROM u)
  WHERE booking_id = (SELECT id FROM b) AND EXISTS (SELECT 1 FROM u) RETURNING 1),
bk AS (UPDATE stay_bookings SET unit_id = (SELECT id FROM u), updated_at = now()
  WHERE id = (SELECT id FROM b) AND (SELECT count(*) FROM moved) = (SELECT check_out - check_in FROM b) RETURNING id)
SELECT jsonb_build_object('moved', EXISTS (SELECT 1 FROM bk))`

// moveBooking moves a booking to another unit of its room type. moved is
// false when the booking is not confirmed or arrived, or the unit is not an
// active unit of the booking's room type; err is a lost race (isLostRace) when
// a night is taken on the unit.
func moveBooking(id, unitID int64) (moved bool, err error) {
	var out struct {
		Moved bool `json:"moved"`
	}
	if err := dbJSON(moveBookingSQL, &out, id, unitID); err != nil {
		return false, err
	}
	return out.Moved, nil
}

// serveBookingMove is POST /admin/bookings/{id}/move for owner and editor.
func serveBookingMove(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := bookingID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var in struct {
		UnitID int64 `json:"unit_id"`
	}
	if msg := decodeBody(r, &in); msg != "" || in.UnitID < 1 {
		return failReply(http.StatusBadRequest, "bad request")
	}
	moved, err := moveBooking(id, in.UnitID)
	switch {
	case isLostRace(err):
		return failReply(http.StatusConflict, "that room is taken on those nights")
	case err != nil:
		return unavailable()
	case moved:
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	}
	var status *string
	if err := dbJSON(`SELECT to_jsonb((SELECT status FROM stay_bookings WHERE id = $1))`, &status, id); err != nil {
		return unavailable()
	}
	switch {
	case status == nil:
		return failReply(http.StatusNotFound, "not found")
	case *status != "confirmed" && *status != "arrived":
		return failReply(http.StatusConflict, "only a confirmed booking can move")
	}
	return failReply(http.StatusBadRequest, "pick an active room of the same type")
}

// serveBookingRefund is POST /admin/bookings/{id}/refund (owner). refund true
// cancels under the rate plan's rule and refunds what the rule allows; false
// cancels with no money movement (the owner settles it outside).
func serveBookingRefund(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !ownerOnly(r.User) {
		return forbidden()
	}
	id, ok := bookingID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var in struct {
		Refund *bool `json:"refund"`
	}
	if msg := decodeBody(r, &in); msg != "" || in.Refund == nil {
		return failReply(http.StatusBadRequest, "bad request")
	}
	b, err := bookingByID(id)
	switch {
	case err != nil:
		return unavailable()
	case b == nil:
		return failReply(http.StatusNotFound, "not found")
	case b.Status != "confirmed":
		return failReply(http.StatusConflict, "only a confirmed booking can be cancelled")
	}
	if !*in.Refund {
		return cancelWithoutRefund(id)
	}
	if b.PaidCents > 0 {
		paid, err := paidPayments(id)
		if err != nil {
			return unavailable()
		}
		if len(paid) == 0 {
			return failReply(http.StatusConflict, "paid at the desk: refund it there, then cancel without refund")
		}
	}
	res, _ := cancelBooking(id, "owner")
	switch res.Outcome {
	case cancelDone:
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "refunded_cents": res.Refunded})
	case cancelRefused:
		return failReply(http.StatusConflict, "outside the free cancellation period: cancel without refund, or refund in Stripe")
	case cancelBusy:
		return failReply(http.StatusConflict, "a cancellation is running")
	}
	return unavailable()
}

// cancelWithoutRefund cancels a confirmed booking, frees its nights and tells
// the guest, without calling Stripe.
func cancelWithoutRefund(id int64) sdk.HTTPResponse {
	claimed, err := claimCancel(id)
	switch {
	case err != nil:
		return unavailable()
	case !claimed:
		return failReply(http.StatusConflict, "a cancellation is running")
	}
	open, err := openBalanceSessions(id)
	if err != nil {
		releaseCancel(id)
		return unavailable()
	}
	var out struct {
		Done bool `json:"done"`
	}
	if err := dbJSON(cancelledSQL, &out, id, int64(0), "[]"); err != nil {
		releaseCancel(id)
		return unavailable()
	}
	if !out.Done {
		return failReply(http.StatusConflict, "only a confirmed booking can be cancelled")
	}
	if s, ok := readFlowSettings(); ok {
		expireBalanceSessions(s, open)
	}
	if err := enqueueMail(mailCancel, id, ""); err != nil {
		logLine("stay-booking cancel mail not queued")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "refunded_cents": 0})
}
