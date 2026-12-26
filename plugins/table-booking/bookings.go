package main

import (
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// consentText is the wording stored with a guest who ticks the news box.
const consentText = "Send me news and offers from the venue by email. I can unsubscribe at any time."

// occasions are the choices of the occasion field; "" is none.
var occasions = []string{"", "birthday", "anniversary", "business", "other"}

// bookingView is a booking as the guest pages and mail need it.
type bookingView struct {
	ID          int64  `json:"id"`
	Status      string `json:"status"`
	Ref         string `json:"ref"`
	ServiceID   int64  `json:"service_id"`
	ServiceName string `json:"service_name"`
	AreaID      *int64 `json:"area_id"`
	AreaName    string `json:"area_name"`
	StartsUnix  int64  `json:"starts"`
	EndsUnix    int64  `json:"ends"`
	Party       int    `json:"party"`
	Name        string `json:"name"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	Occasion    string `json:"occasion"`
	Seq         int    `json:"seq"`
	TokenSealed string `json:"token_sealed"`
	ConfirmText string `json:"confirm_text"`
	HoldExpires int64  `json:"hold_expires"`
	// The payment plan agreed at hold time (pay_kind none = no payment).
	PayKind        string `json:"pay_kind"`
	PayCents       int64  `json:"pay_cents"`
	NoShowFee      int64  `json:"noshow_fee_cents"`
	PerGuest       int64  `json:"per_guest_cents"`
	Currency       string `json:"currency"`
	CancelByUnix   int64  `json:"cancel_by"` // 0 = none
	ExperienceID   *int64 `json:"experience_id"`
	ExperienceName string `json:"experience_name"`
	ExperienceCode string `json:"experience_code"` // "" when the experience row is gone
	PriceOption    string `json:"price_option"`
	DetailsSaved   bool   `json:"details_saved"`
	// The guests per price of the experience; empty when none were chosen.
	PartyOptions []optCount `json:"party_options"`
	// The experience entry's tick line, read live by the details step.
	ExpConfirmText string `json:"-"`
	// The gift card that paid part of the deposit or prepaid price, if any.
	GiftCents  int64  `json:"gift_cents"`
	GiftCardID *int64 `json:"gift_card_id"`
}

// Pays reports whether the booking owes a payment (deposit, guarantee or
// prepaid); an empty kind is none.
func (b bookingView) Pays() bool { return b.PayKind != "" && b.PayKind != "none" }

// ticked reports whether the guest had a line to tick (service or experience);
// the form required each one.
func (b bookingView) ticked() bool { return b.ConfirmText != "" || b.ExpConfirmText != "" }

func (b bookingView) Starts() time.Time { return time.Unix(b.StartsUnix, 0).UTC() }
func (b bookingView) Ends() time.Time   { return time.Unix(b.EndsUnix, 0).UTC() }

// bookingByTokenSQL ($1 the hash at rest, $2 manage or ics) is one booking or
// null. The service's tick text is read live: a booking made before it was
// set has no tick to give.
const bookingByTokenSQL = `SELECT COALESCE((SELECT to_jsonb(r) FROM (
  SELECT b.id, b.status, COALESCE(b.ref, '') AS ref, b.service_id, b.service_name, b.area_id, b.area_name,
    extract(epoch FROM b.starts_at)::bigint AS starts, extract(epoch FROM b.ends_at)::bigint AS ends, b.party,
    COALESCE(b.name, '') AS name, COALESCE(b.email, '') AS email, COALESCE(b.phone, '') AS phone, b.occasion, b.seq,
    COALESCE(b.token_sealed, '') AS token_sealed, COALESCE(s.confirm_text, '') AS confirm_text,
    COALESCE(extract(epoch FROM h.expires_at)::bigint, 0) AS hold_expires,
    b.pay_kind, b.pay_cents, b.noshow_fee_cents, b.per_guest_cents, b.currency,
    COALESCE(extract(epoch FROM b.cancel_by)::bigint, 0) AS cancel_by, b.experience_id, b.experience_name,
    COALESCE((SELECT x.code FROM tb_experiences x WHERE x.id = b.experience_id), '') AS experience_code, b.price_option,
    b.party_options,
    b.details_saved_at IS NOT NULL AS details_saved, b.gift_cents, b.gift_card_id
  FROM tb_bookings b LEFT JOIN tb_services s ON s.id = b.service_id LEFT JOIN tb_holds h ON h.id = b.hold_id
  WHERE ($2::text = 'manage' AND b.manage_hash = $1) OR ($2::text = 'ics' AND b.ics_hash = $1) LIMIT 1) r), 'null'::jsonb)`

// bookingByToken finds a booking by its manage secret or calendar token
// (kind "manage" or "ics"). A malformed, unknown or other-kind token all
// answer nil, false: they cannot be told apart.
func bookingByToken(tok, kind string) (*bookingView, bool) {
	if !tokenRe.MatchString(tok) || (kind != "manage" && kind != "ics") {
		return nil, false
	}
	key, err := hmacKey()
	if err != nil {
		return nil, false
	}
	var b *bookingView
	if err := dbJSON(bookingByTokenSQL, &b, atRest(key, kind, tok), kind); err != nil || b == nil {
		return nil, false
	}
	return b, true
}

// guestIn is the validated details of the guest.
type guestIn struct {
	Name, Email, Phone, Occasion, Notes string
	News                                bool
}

var phoneChars = func(r rune) bool { return strings.ContainsRune("0123456789 +()-", r) }

// fieldText is the fixed text of each field problem guestFrom reports.
var fieldText = map[string]string{
	"name":     "Please give a name.",
	"email":    "Please give a valid email address.",
	"phone":    "Please give a phone number with digits only.",
	"occasion": "Please choose an occasion from the list.",
	"notes":    "Please keep the note to 500 characters.",
	"tick":     "Please tick the box to continue.",
}

// guestFrom validates the details form. confirmText is the service's tick
// line: when set, the guest must have ticked it. It returns the fields, or
// the code of the first field that is wrong (a key of fieldText) and the zero
// value.
func guestFrom(v url.Values, confirmText string) (guestIn, string) {
	g := guestIn{
		Name:     strings.TrimSpace(v.Get("name")),
		Email:    strings.TrimSpace(v.Get("email")),
		Phone:    strings.TrimSpace(v.Get("phone")),
		Occasion: v.Get("occasion"),
		Notes:    strings.TrimSpace(v.Get("notes")),
		News:     v.Get("news") == "1",
	}
	if !validText(g.Name, 100) {
		return guestIn{}, "name"
	}
	if !validEmail(g.Email) {
		return guestIn{}, "email"
	}
	g.Email = strings.ToLower(g.Email)
	if !validPhone(g.Phone) {
		return guestIn{}, "phone"
	}
	if !slices.Contains(occasions, g.Occasion) {
		return guestIn{}, "occasion"
	}
	if !validNote(g.Notes, 500) {
		return guestIn{}, "notes"
	}
	if confirmText != "" && v.Get("confirm") != "1" {
		return guestIn{}, "tick"
	}
	return g, ""
}

// validEmail reports a plain address of at most 254 bytes with a dot after the @.
func validEmail(email string) bool {
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Address == email && len(email) <= 254 && strings.Contains(email[strings.LastIndex(email, "@"):], ".")
}

// validPhone reports a phone of at most 30 digits, spaces and + ( ) -; empty is fine.
func validPhone(phone string) bool {
	return len(phone) <= 30 && strings.IndexFunc(phone, func(r rune) bool { return !phoneChars(r) }) < 0
}

// validNote reports free text of at most max characters without control
// characters; empty is fine.
func validNote(note string, max int) bool {
	return utf8.RuneCountInString(note) <= max && utf8.ValidString(note) && strings.IndexFunc(note, unicode.IsControl) < 0
}

// refPrefix is the booking reference prefix: the initials (A to Z) of the
// first two words of the venue name, TB when there are none.
func refPrefix(venue string) string {
	var b strings.Builder
	for _, w := range strings.Fields(venue)[:min(2, len(strings.Fields(venue)))] {
		if r := unicode.ToUpper([]rune(w)[0]); r >= 'A' && r <= 'Z' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "TB"
	}
	return b.String()
}

// confirmSQL turns a held booking into a confirmed one in ONE statement. The
// hold row is locked first (the booking is then updated, never locked
// first, so a release of lapsed holds, which also goes hold then booking,
// cannot deadlock with it). It restamps the claims of the hold to the
// booking, deletes the hold, upserts the guest and queues the mails. The
// booking's claims_taken is the number of claims actually stamped: a lapsed
// hold whose cells a newer hold took over stamps fewer, and the named CHECK
// tb_bookings_taken_chk aborts the whole statement. Nothing is half
// confirmed. An existing guest (same email) keeps the stored name, phone and
// news consent, because the visitor does not prove they own the address: only
// empty name and phone are filled. When no hold row is found (another confirm or a release
// finished first) nothing changes and the outcome is "none"; the caller
// reads the booking then, because this statement's snapshot cannot tell.
// Arguments: $1 booking, $2 name, $3 email, $4 phone, $5 news, $6 consent
// text, $7 occasion, $8 sealed note (or null), $9 tick, $10 sealed manage
// secret (or null), $11 reference prefix, $12 reminder hours, $13 owner
// mail wanted.
const confirmSQL = `WITH h AS (SELECT id FROM tb_holds WHERE id = (SELECT hold_id FROM tb_bookings WHERE id = $1::bigint AND status = 'held') FOR UPDATE),
g AS (INSERT INTO tb_guests (email, name, phone, news_opt_in, news_consent_at, news_consent_text)
  SELECT lower($3::text), $2::text, NULLIF($4::text, ''), $5::bool, CASE WHEN $5::bool THEN now() END, CASE WHEN $5::bool THEN $6::text END FROM h
  ON CONFLICT (email) DO UPDATE SET updated_at = now(),
    name = COALESCE(NULLIF(tb_guests.name, ''), EXCLUDED.name),
    phone = COALESCE(NULLIF(tb_guests.phone, ''), EXCLUDED.phone)
  RETURNING id),
c AS (UPDATE tb_table_claims SET booking_id = $1::bigint, hold_id = NULL
  WHERE hold_id = (SELECT id FROM h) AND booking_id IS NULL RETURNING 1),
d AS (DELETE FROM tb_holds WHERE id IN (SELECT id FROM h) RETURNING 1),
u AS (UPDATE tb_bookings b SET status = 'confirmed', ref = $11::text || '-' || nextval('tb_booking_ref_seq')::text, hold_id = NULL,
    guest_id = (SELECT id FROM g), name = $2::text, email = lower($3::text), phone = NULLIF($4::text, ''), occasion = $7::text,
    diet_sealed = $8::text, confirm_ticked = $9::bool, token_sealed = $10::text,
    claims_taken = (SELECT count(*) FROM c), counts_taken = b.counts_expected,
    reminder_queued_at = CASE WHEN b.starts_at - make_interval(hours => $12::int) <= now() THEN now() END,
    confirmed_at = now(), updated_at = now()
  WHERE b.id = $1::bigint AND b.status = 'held' AND EXISTS (SELECT 1 FROM h) RETURNING b.id, b.ref),
q AS (INSERT INTO tb_mail_queue (kind, booking_id) SELECT 'confirm', id FROM u UNION ALL SELECT 'owner', id FROM u WHERE $13::bool RETURNING 1)
SELECT jsonb_build_object('outcome', CASE WHEN EXISTS (SELECT 1 FROM u) THEN 'confirmed' ELSE 'none' END, 'ref', (SELECT ref FROM u))`

// bookingStatusSQL ($1 booking) is the status of a booking, or null.
const bookingStatusSQL = `SELECT to_jsonb((SELECT status FROM tb_bookings WHERE id = $1::bigint))`

// maxBookingsPerEmailDay caps the bookings one address can confirm in 24
// hours, cancelled ones included, so confirm and cancel in a loop cannot mail
// an address without end.
const maxBookingsPerEmailDay = 5

// emailDayCountSQL ($1 booking, $2 email) counts the other bookings of the
// address confirmed in the last 24 hours.
const emailDayCountSQL = `SELECT to_jsonb(count(*)) FROM tb_bookings WHERE email = lower($2::text) AND id <> $1::bigint AND confirmed_at > now() - interval '24 hours'`

// sealDetails seals the manage secret (for later mail links) and the dietary
// note of a booking. A secret that cannot be sealed leaves later mail without
// links; a note that cannot be sealed is not kept (noteKept false).
func sealDetails(id int64, t, notes string) (tok, diet any, noteKept bool) {
	sid := strconv.FormatInt(id, 10)
	if sealed, err := seal(t, "tok:"+sid); err == nil && sealed != "" {
		tok = sealed
	}
	noteKept = true
	if notes != "" {
		if sealed, err := seal(notes, "diet:"+sid); err == nil && sealed != "" {
			diet = sealed
		} else {
			noteKept = false
		}
	}
	return tok, diet, noteKept
}

// emailLimitReached reports whether the address has confirmed too many
// bookings today (the per-email limit), not counting booking id.
func emailLimitReached(id int64, email string) (bool, error) {
	var today int
	if err := dbJSON(emailDayCountSQL, &today, id, email); err != nil {
		return false, err
	}
	return today >= maxBookingsPerEmailDay, nil
}

// confirm completes a held booking with the guest's details. The outcome is
// confirmed, confirmed_no_note (the dietary note could not be sealed and was
// not kept), duplicate (already confirmed), or lapsed (the hold is gone or
// its table was taken by another guest) or limit (the address has too many
// bookings today). t is the manage secret, sealed for
// later mail.
func confirm(b *bookingView, t string, g guestIn) (string, error) {
	tok, diet, noteKept := sealDetails(b.ID, t, g.Notes)
	return confirmRow(b, g, tok, diet, noteKept)
}

// confirmRow checks the per-email limit and runs confirmSQL with details that
// are already sealed, then reads the status when nothing changed.
func confirmRow(b *bookingView, g guestIn, tok, diet any, noteKept bool) (string, error) {
	s, err := readEngineSettings()
	if err != nil {
		return "", err
	}
	if limit, err := emailLimitReached(b.ID, g.Email); err != nil {
		return "", err
	} else if limit {
		return "limit", nil
	}
	var out struct {
		Outcome string `json:"outcome"`
	}
	err = dbJSON(confirmSQL, &out, b.ID, g.Name, g.Email, g.Phone, g.News, consentText, g.Occasion, diet,
		b.ticked(), tok, refPrefix(s.Venue), s.ReminderHours, s.Contact != "")
	if isLostRace(err) {
		return "lapsed", nil
	}
	if err != nil {
		return "", err
	}
	if out.Outcome == "confirmed" {
		if !noteKept {
			return "confirmed_no_note", nil
		}
		return "confirmed", nil
	}
	var status string
	if err := dbJSON(bookingStatusSQL, &status, b.ID); err != nil {
		return "", err
	}
	if status == "confirmed" {
		return "duplicate", nil
	}
	return "lapsed", nil
}

// saveDetailsSQL ($1 booking, $2 name, $3 email, $4 phone, $5 occasion, $6 news,
// $7 tick, $8 sealed secret, $9 sealed note, $10 guests per price as a json array,
// null = keep) stores the guest's details on a
// held booking that owes a payment, without confirming it. The booking is
// confirmed later, by the payment event, from these stored fields.
const saveDetailsSQL = `WITH u AS (UPDATE tb_bookings SET name = $2::text, email = lower($3::text), phone = NULLIF($4::text, ''), occasion = $5::text,
    news_wanted = $6::bool, confirm_ticked = $7::bool, token_sealed = $8::text, diet_sealed = $9::text,
    party_options = CASE WHEN $10::jsonb IS NULL OR gift_card_id IS NOT NULL
        OR EXISTS (SELECT 1 FROM tb_payments p WHERE p.booking_id = tb_bookings.id AND p.status = 'pending' AND p.session_expires_at > now())
        OR pay_started_at > now() - interval '3 minutes'
      THEN party_options ELSE $10::jsonb END,
    details_saved_at = now(), updated_at = now()
  WHERE id = $1::bigint AND status = 'held' AND pay_kind <> 'none' RETURNING id)
SELECT jsonb_build_object('saved', EXISTS (SELECT 1 FROM u))`

// saveDetails stores the details of a held, payable booking; false when the
// booking is not held any more or owes no payment.
func saveDetails(id int64, g guestIn, ticked bool, tok, diet any) (bool, error) {
	return saveDetailsQty(id, g, ticked, tok, diet, nil)
}

// saveDetailsQty is saveDetails that also stores the guests per price. nil
// counts keep the stored ones; stored counts also stay while a gift card is
// applied, a Checkout session is open or a payment started in the last minutes
// (its session is being made).
func saveDetailsQty(id int64, g guestIn, ticked bool, tok, diet any, counts []optCount) (bool, error) {
	var stored any
	if counts != nil {
		stored = jsonText(counts)
	}
	var out struct {
		Saved bool `json:"saved"`
	}
	err := dbJSON(saveDetailsSQL, &out, id, g.Name, g.Email, g.Phone, g.Occasion, g.News, ticked, tok, diet, stored)
	return out.Saved, err
}

// storedDetailsSQL ($1 booking) is the details stored by saveDetails, or null
// when the booking is not held or has none.
const storedDetailsSQL = `SELECT COALESCE((SELECT jsonb_build_object('name', COALESCE(name, ''), 'email', COALESCE(email, ''), 'phone', COALESCE(phone, ''),
    'occasion', occasion, 'news', news_wanted, 'ticked', confirm_ticked, 'token', token_sealed, 'diet', diet_sealed)
  FROM tb_bookings WHERE id = $1::bigint AND status = 'held' AND details_saved_at IS NOT NULL), 'null'::jsonb)`

// confirmStored confirms a held booking from the details saved before the
// payment (used by the payment event). The outcomes are those of confirm.
func confirmStored(id int64) (string, error) {
	var d *struct {
		Name     string  `json:"name"`
		Email    string  `json:"email"`
		Phone    string  `json:"phone"`
		Occasion string  `json:"occasion"`
		News     bool    `json:"news"`
		Ticked   bool    `json:"ticked"`
		Token    *string `json:"token"`
		Diet     *string `json:"diet"`
	}
	if err := dbJSON(storedDetailsSQL, &d, id); err != nil {
		return "", err
	}
	if d == nil {
		var status string
		if err := dbJSON(bookingStatusSQL, &status, id); err != nil {
			return "", err
		}
		if status == "confirmed" {
			return "duplicate", nil
		}
		return "lapsed", nil
	}
	// The tick was checked when the details were saved; confirmRow only needs
	// to know there was one, which a non-empty ConfirmText says.
	b := &bookingView{ID: id}
	if d.Ticked {
		b.ConfirmText = "ticked"
	}
	var tok, diet any
	if d.Token != nil {
		tok = *d.Token
	}
	if d.Diet != nil {
		diet = *d.Diet
	}
	g := guestIn{Name: d.Name, Email: d.Email, Phone: d.Phone, Occasion: d.Occasion, News: d.News}
	return confirmRow(b, g, tok, diet, true)
}
