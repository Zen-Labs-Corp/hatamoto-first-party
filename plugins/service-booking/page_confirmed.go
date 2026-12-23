package main

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// flowItem is one service line of a booking as the client pages show it.
type flowItem struct {
	Position   int    `json:"position"`
	ServiceID  string `json:"service_id"`
	Name       string `json:"name"`
	StaffID    int64  `json:"staff_id"`
	ResourceID int64  `json:"resource_id"` // 0 = none
	StartsAt   string `json:"starts_at"`
	EndsAt     string `json:"ends_at"`
	Minutes    int    `json:"minutes"`
	Buffer     int    `json:"buffer"`
	Room       string `json:"room"`
	PriceCents int64  `json:"price_cents"`
}

// flowTest is the test visit booked for a treatment.
type flowTest struct {
	ID       int64  `json:"id"`
	Status   string `json:"status"`
	Name     string `json:"name"`
	StartsAt string `json:"starts_at"`
	EndsAt   string `json:"ends_at"`
}

// flowBooking is a booking found by the secret of a token: what the confirmed
// and manage pages need. The client's email never leaves the database here.
type flowBooking struct {
	Secret     string     `json:"secret"`
	Ref        string     `json:"ref"`
	ID         int64      `json:"id"`
	Status     string     `json:"status"`
	StartsAt   string     `json:"starts_at"`
	EndsAt     string     `json:"ends_at"`
	Moves      int        `json:"moves"`
	StaffID    int64      `json:"staff_id"`
	StaffName  string     `json:"staff_name"`
	ClientName string     `json:"client_name"` // the name typed on this booking, never the stored client's
	Items      []flowItem `json:"items"`
	Tests      []flowTest `json:"tests"`
	// PaymentMode is none, deposit or card. Paying is true when a payment row is
	// pending, paid or saved: the webhook has not confirmed the booking yet.
	PaymentMode string `json:"payment_mode"`
	Paying      bool   `json:"paying"`
	// DepositCents and Currency are the booking's own. DepositState is the
	// status of the deposit row when one was paid, a kept one before a refunded
	// duplicate: paid, refund_due or refunded.
	DepositCents   int64  `json:"deposit_cents"`
	NoShowFeeCents int64  `json:"noshow_fee_cents"`
	Currency       string `json:"currency"`
	DepositState   string `json:"deposit_state"`
	// VoucherCents is what the booking's gift voucher was to cover. VoucherState
	// is redeemed once that was spent, credited once it went back, else "".
	VoucherCents int64  `json:"voucher_cents"`
	VoucherState string `json:"voucher_state"`
	// Location is at_business or at_customer. Address and Postcode are the
	// customer's, and WindowStart and WindowEnd the arrival window the
	// customer was promised (empty without one). The access notes are not read
	// here: they are for the owner's pages only.
	Location    string `json:"location"`
	Address     string `json:"address"`
	Postcode    string `json:"postcode"`
	WindowStart string `json:"window_starts_at"`
	WindowEnd   string `json:"window_ends_at"`
	// Mode is in_person or video ("" counts as in person).
	Mode string `json:"mode"`
	// IntakeForm and ServiceMode are the form slug and the mode of the first
	// service line ("" = no form; ServiceMode "" counts as in person).
	IntakeForm  string `json:"intake_form"`
	ServiceMode string `json:"service_mode"`
}

// atCustomer reports whether the booking is a visit at the customer's address.
func (b *flowBooking) atCustomer() bool { return b.Location == locCustomer }

// hasWindow reports whether the customer was promised an arrival window.
func (b *flowBooking) hasWindow() bool {
	return b.atCustomer() && b.WindowStart != "" && b.WindowEnd != ""
}

// whenText is the time as the customer is told: "Fri 15 Jan, arrival 8am to
// 12pm" for a visit with a window (never the assigned start), else the clock
// time.
func (b *flowBooking) whenText(loc *time.Location) string {
	if !b.hasWindow() {
		return whenText(b.start(), loc)
	}
	ws := parseUTC(b.WindowStart)
	return ws.In(loc).Format("Mon 2 Jan") + ", arrival " + windowText(ws, parseUTC(b.WindowEnd), loc)
}

// policyStart is the start the cancellation times shown to the customer are
// counted from: the start of the window for a visit with one (a time that
// never gives the assigned start away, and never later than it).
func (b *flowBooking) policyStart() time.Time {
	if b.hasWindow() {
		return parseUTC(b.WindowStart)
	}
	return b.start()
}

// where is the customer's address, with the postcode added when the address
// does not carry it. "" for a visit at the business.
func (b *flowBooking) where() string {
	if !b.atCustomer() || b.Address == "" {
		return ""
	}
	if b.Postcode != "" && !strings.Contains(strings.ToLower(b.Address), strings.ToLower(b.Postcode)) {
		return b.Address + ", " + b.Postcode
	}
	return b.Address
}

// bookingSelectSQL reads a visit in ONE statement: the service lines, and the
// test visits that are still on (held or confirmed). It ends before the
// condition that picks the row; each condition asks for a row with no parent,
// so only a treatment is found, never a test visit.
const bookingSelectSQL = `SELECT (SELECT jsonb_build_object('id', b.id, 'ref', b.ref, 'secret', COALESCE(b.secret, ''), 'status', b.status, 'starts_at', b.starts_at, 'ends_at', b.ends_at,
   'moves', b.moves, 'staff_id', COALESCE(b.staff_id, 0),
   'staff_name', COALESCE((SELECT p.name FROM sbk_staff p WHERE p.id = b.staff_id), ''),
   'client_name', b.guest_name, 'intake_form', COALESCE(fs.intake_form, ''), 'service_mode', COALESCE(fs.mode, 'in_person'), 'payment_mode', b.payment_mode, 'deposit_cents', b.deposit_cents,
   'location', b.location, 'address', b.address, 'postcode', b.postcode, 'mode', b.mode,
   'window_starts_at', b.window_starts_at, 'window_ends_at', b.window_ends_at,
   'noshow_fee_cents', b.noshow_fee_cents, 'currency', b.currency,
   'voucher_cents', b.voucher_cents,
   'voucher_state', (SELECT CASE WHEN bool_or(lg.reason = 'refund') THEN 'credited' WHEN bool_or(lg.reason = 'redeem') THEN 'redeemed' END
     FROM sbk_voucher_ledger lg WHERE lg.booking_id = b.id),
   'deposit_state', (SELECT y.status FROM sbk_payments y WHERE y.booking_id = b.id AND y.kind = 'deposit'
     AND y.status IN ('paid', 'refund_due', 'refunded') ORDER BY (y.status = 'paid') DESC, y.id DESC LIMIT 1),
   'paying', EXISTS (SELECT 1 FROM sbk_payments y WHERE y.booking_id = b.id AND y.status IN ('pending', 'paid', 'saved')),
   'items', COALESCE((SELECT jsonb_agg(jsonb_build_object('position', i.position, 'service_id', i.service_id, 'name', sv.name,
       'staff_id', i.staff_id, 'resource_id', COALESCE(i.resource_id, 0), 'starts_at', i.starts_at, 'ends_at', i.ends_at,
       'minutes', i.duration_minutes, 'buffer', i.buffer_after_minutes, 'price_cents', i.price_cents,
       'room', COALESCE((SELECT r.name FROM sbk_resources r WHERE r.id = i.resource_id), '')) ORDER BY i.position)
     FROM sbk_booking_items i JOIN sbk_services sv ON sv.service_id = i.service_id
     WHERE i.booking_id = b.id AND i.kind = 'service'), '[]'::jsonb),
   'tests', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', t.id, 'status', t.status, 'name', sv.name,
       'starts_at', t.starts_at, 'ends_at', t.ends_at) ORDER BY t.id)
     FROM sbk_bookings t JOIN sbk_booking_items i ON i.booking_id = t.id AND i.kind = 'test'
       JOIN sbk_services sv ON sv.service_id = i.service_id
     WHERE t.parent_booking_id = b.id AND t.status IN ('held', 'confirmed')), '[]'::jsonb))
  FROM sbk_bookings b
  LEFT JOIN LATERAL (SELECT sv.intake_form, sv.mode FROM sbk_booking_items i JOIN sbk_services sv ON sv.service_id = i.service_id
    WHERE i.booking_id = b.id AND i.kind = 'service' ORDER BY i.position LIMIT 1) fs ON true
  WHERE `

// bookingBySecretSQL finds the visit by the secret of a token ($1).
const bookingBySecretSQL = bookingSelectSQL + `b.secret = $1::text AND b.parent_booking_id IS NULL)`

// bookingByIDSQL finds the visit by its id ($1): the mail queue names it so.
const bookingByIDSQL = bookingSelectSQL + `b.id = $1::bigint AND b.parent_booking_id IS NULL)`

// testVisitByIDSQL finds a test visit by its id ($1), in the shape of
// bookingByIDSQL: the visit is its one line and it is greeted with the name
// typed on its treatment. It has no secret, so a mail built from it has no
// manage or calendar link (those are the treatment's).
const testVisitByIDSQL = `SELECT (SELECT jsonb_build_object('id', t.id, 'ref', t.ref, 'secret', '', 'status', t.status, 'starts_at', t.starts_at,
   'ends_at', t.ends_at, 'moves', 0, 'staff_id', COALESCE(t.staff_id, 0),
   'staff_name', COALESCE((SELECT p.name FROM sbk_staff p WHERE p.id = t.staff_id), ''), 'client_name', b.guest_name, 'mode', 'in_person', 'intake_form', '', 'service_mode', 'in_person',
   'items', COALESCE((SELECT jsonb_agg(jsonb_build_object('position', i.position, 'service_id', i.service_id, 'name', sv.name,
       'staff_id', i.staff_id, 'resource_id', COALESCE(i.resource_id, 0), 'starts_at', i.starts_at, 'ends_at', i.ends_at,
       'minutes', i.duration_minutes, 'buffer', i.buffer_after_minutes,
       'room', COALESCE((SELECT r.name FROM sbk_resources r WHERE r.id = i.resource_id), '')) ORDER BY i.position)
     FROM sbk_booking_items i JOIN sbk_services sv ON sv.service_id = i.service_id
     WHERE i.booking_id = t.id AND i.kind = 'test'), '[]'::jsonb), 'tests', '[]'::jsonb)
  FROM sbk_bookings t JOIN sbk_bookings b ON b.id = t.parent_booking_id WHERE t.id = $1::bigint AND b.status = 'confirmed')`

// bookingByToken is the booking a token of this kind opens. ok is false for
// a bad, tampered or other-kind token and for an unknown booking, all alike.
func bookingByToken(key []byte, kind, tok string) (b *flowBooking, ok bool, err error) {
	secret, valid := verifyToken(key, kind, tok)
	if !valid {
		return nil, false, nil
	}
	var out *flowBooking
	if err := dbJSON(bookingBySecretSQL, &out, secret); err != nil || out == nil {
		return nil, false, err
	}
	out.Secret = secret
	return out, true, nil
}

func (b *flowBooking) start() time.Time { return parseUTC(b.StartsAt) }
func (b *flowBooking) end() time.Time   { return parseUTC(b.EndsAt) }

func parseUTC(v string) time.Time {
	t, _ := time.Parse(time.RFC3339, v)
	return t
}

// serviceNames is "Root colour + Cut".
func (b *flowBooking) serviceNames() string {
	names := make([]string, 0, len(b.Items))
	for _, it := range b.Items {
		names = append(names, it.Name)
	}
	return strings.Join(names, " + ")
}

// discreetTitle is the neutral name of a booking: "Appointment with Priya", or
// "Appointment" when no team member is assigned.
func discreetTitle(b *flowBooking) string {
	if n := strings.TrimSpace(b.StaffName); n != "" {
		return "Appointment with " + n
	}
	return "Appointment"
}

// serviceLabel is what pages, mails and the calendar file call the booking:
// the neutral title when the owner chose discreet messages, else the services.
func serviceLabel(set settings, b *flowBooking) string {
	if set.DiscreetMessages {
		return discreetTitle(b)
	}
	return b.serviceNames()
}

// testLabel is the name of a test visit where the service name is hidden.
func testLabel(set settings, b *flowBooking, t flowTest) string {
	if set.DiscreetMessages {
		return discreetTitle(b)
	}
	return t.Name
}

// formLinkOf is the address of the client's form for a booking, built now and
// never stored. It is "" for a booking without a form, without a link key, a
// site address, or a client email. The name and email are read here and go
// into the sealed link only; they are never put on a page.
func formLinkOf(set settings, origin string, b *flowBooking) string {
	if b == nil || b.IntakeForm == "" || set.IntakeLinkKey == "" || origin == "" || b.ID < 1 {
		return ""
	}
	var c struct {
		ID    int64  `json:"id"`
		Name  string `json:"n"`
		Email string `json:"e"`
		Birth string `json:"bd"` // sealed
	}
	if err := dbJSON(formClientSQL, &c, b.ID); err != nil || c.Email == "" {
		return ""
	}
	// The name is the one typed on this booking; a phone booking has none, so
	// the stored client's name stands in. The stored birth date goes in only
	// when the stored client carries that same name: a client found by email
	// alone may be someone else.
	name := b.ClientName
	if strings.TrimSpace(name) == "" {
		name = c.Name
	}
	birth := ""
	if c.Birth != "" && strings.EqualFold(strings.TrimSpace(c.Name), strings.TrimSpace(name)) { // an unopened value is left out of the link
		birth, _ = openClient(c.ID, sealBirth, c.Birth)
	}
	return intakeLink(origin, set.IntakeLinkKey, b.IntakeForm, b.Ref, b.start(), name, c.Email, b.StaffName, birth)
}

// pageFormLink is formLinkOf with the site address read only when the booking
// has a form and the key is set.
func pageFormLink(set settings, b *flowBooking) string {
	if b == nil || b.IntakeForm == "" || set.IntakeLinkKey == "" {
		return ""
	}
	return formLinkOf(set, siteOrigin(), b)
}

// formClientSQL reads the client of a booking ($1) for the form link.
const formClientSQL = `SELECT jsonb_build_object('id', c.id, 'n', c.name, 'e', c.email, 'bd', COALESCE(c.birth_date, ''))
 FROM sbk_bookings b JOIN sbk_clients c ON c.id = b.client_id WHERE b.id = $1::bigint`

// firstName is the first word of the client's name, capped.
func firstName(name string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(name), " ")
	return capRunes(first, 40)
}

// reminderText says when the reminder comes.
func reminderText(hours int64) string {
	if hours == 24 {
		return "A reminder comes the day before."
	}
	return "A reminder comes " + strconv.FormatInt(hours, 10) + " hours before."
}

// pageConfirmed is /appointments/confirmed?t=<token>. It shows a confirmed
// booking, from the database, and nothing for any other token or state. The
// client's email is not shown back (screens are shared): the first name only.
func pageConfirmed(p sdk.PageContext, set settings) sdk.PageContext {
	key, err := hmacSecret()
	if err != nil {
		return notice(p, set, "error", "", "")
	}
	b, ok, err := bookingByToken(key, kindBooking, p.Query[qToken])
	switch {
	case err != nil:
		return notice(p, set, "error", "", "")
	case ok && b.Status == "held" && b.PaymentMode != "none" && b.Paying:
		// The webhook is the only confirmer: the page never asks Stripe.
		return placeBlock(p, "sbk_confirmed", map[string]any{
			"steps": flowSteps(0, true), "heading": "Confirming your booking",
			"confirming":   "We are confirming your payment. Refresh this page in a moment.",
			"refresh_href": pathConfirmed + "?" + url.Values{qToken: {p.Query[qToken]}}.Encode(),
		})
	case !ok || b.Status != "confirmed":
		return notice(p, set, "not_found", "", "")
	}
	return placeBlock(p, "sbk_confirmed", confirmedContent(set, b, key))
}

// confirmedContent is the confirmation screen.
func confirmedContent(set settings, b *flowBooking, key []byte) map[string]any {
	start := b.start()
	heading := "See you " + start.In(set.Loc).Format("Monday")
	if name := firstName(b.ClientName); name != "" {
		heading += ", " + name
	}
	steps := flowSteps(3, false)
	if b.PaymentMode != "none" {
		steps = flowSteps(0, true) // a paid visit's last step was the payment
	}
	c := map[string]any{
		"steps": steps, "heading": heading + ".", "services": serviceLabel(set, b), "when": b.whenText(set.Loc),
		"reminder":    reminderText(set.ReminderHours),
		"manage_href": manageHref(key, b.Secret), "ics_href": icsHref(key, b.Secret),
	}
	if b.StaffName != "" {
		c["with"] = b.StaffName
	}
	if where := b.where(); where != "" {
		c["where"] = where
	}
	if link := videoLinkOf(b); link != "" && b.Status == "confirmed" {
		c["video_link"] = link
	}
	if link := pageFormLink(set, b); link != "" && b.Status == "confirmed" {
		c["form_link"] = link
	}
	cur := b.Currency
	if cur == "" {
		cur = set.Currency
	}
	total := int64(0)
	for _, it := range b.Items {
		total += it.PriceCents
	}
	if total > 0 {
		c["price"] = moneyLabel(total, cur)
	}
	if b.atCustomer() && set.CancelWindowHours > 0 {
		c["free_cancel"] = "Free to cancel up to " + strconv.FormatInt(set.CancelWindowHours, 10) + " hours before."
	}
	var tests []map[string]any
	for _, t := range b.Tests {
		tests = append(tests, map[string]any{"name": testLabel(set, b, t), "when": whenText(parseUTC(t.StartsAt), set.Loc)})
	}
	if len(tests) > 0 {
		c["tests"] = tests
	}
	return c
}

// manageHref and icsHref are the links the confirmed page and the mails carry,
// signed with the booking's secret.
func manageHref(key []byte, secret string) string {
	return pathManage + "?" + url.Values{qToken: {signCode(key, kindBooking, secret)}}.Encode()
}

func icsHref(key []byte, secret string) string {
	return routePrefix + "/ics/" + url.PathEscape(signCode(key, kindICS, secret))
}
