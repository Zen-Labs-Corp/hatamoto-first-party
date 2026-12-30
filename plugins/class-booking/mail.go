package main

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	// mailBudget is how long one run may start new work; checked between
	// mails, so the hook limit must leave room for the last send.
	mailBudget = 8 * time.Second
	// mailBatch is the most mails one run sends.
	mailBatch = 100
	// mailMaxAttempts is how often a mail that keeps failing is tried.
	mailMaxAttempts = 10
)

func init() {
	guest.OnCron("mail", func(sdk.CronEvent) error {
		mailCron(mailBudget)
		return nil
	})
}

// queueRemindersSQL marks the booked classes whose reminder is due (18:00 the
// day before, studio time; a booking made later is due at once) and queues one
// reminder for each. The marker is on the booking, so the queue row can be
// deleted after it was sent. $1 time zone.
const queueRemindersSQL = `WITH due AS (UPDATE cb_bookings b SET reminder_queued_at = now()
   WHERE b.id IN (SELECT id FROM cb_bookings WHERE status = 'booked' AND room_id IS NULL AND reminder_queued_at IS NULL AND starts_at > now()
     AND ((date_trunc('day', starts_at AT TIME ZONE $1::text) - interval '6 hours') AT TIME ZONE $1::text) <= now() ORDER BY id LIMIT 500)
   RETURNING b.id)
 INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'reminder', id FROM due ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING`

// queueRegisterSQL marks the sessions whose register link is due and queues one
// mail each: once per session and instructor, the marker holds the instructor
// mailed, so a cover gets a new mail. Only scheduled sessions that have not
// ended and whose instructor has an email. $1 now (the Go clock), $2 hours before.
const queueRegisterSQL = `WITH due AS (UPDATE cb_sessions s SET register_mailed_to = s.instructor_id, register_mailed_at = $1::timestamptz
   WHERE s.id IN (SELECT x.id FROM cb_sessions x JOIN cb_instructor_emails e ON e.instructor_id = x.instructor_id
     WHERE x.status = 'scheduled' AND x.register_mailed_to IS DISTINCT FROM x.instructor_id
       AND x.starts_at - make_interval(hours => $2::int) <= $1::timestamptz AND x.ends_at > $1::timestamptz ORDER BY x.id LIMIT 200)
   RETURNING s.id)
 INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'register_link', id FROM due ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING`

// claimSQL leases the next due mail of the kinds this cron sends: it is not
// offered again for two minutes, so a crash or a stopped run loses nothing.
// Other lanes' kinds stay in the queue.
const claimSQL = `WITH c AS (SELECT id FROM cb_mail_queue WHERE next_at <= now()
   AND kind IN ('booked', 'cancelled', 'late_cancel', 'waitlist_joined', 'waitlist_promoted', 'reminder', 'session_cancelled', 'purchase_receipt', 'membership_failed', 'register_link', 'booking_failed_refunded') ORDER BY next_at, id LIMIT 1 FOR UPDATE SKIP LOCKED),
 u AS (UPDATE cb_mail_queue q SET next_at = now() + interval '2 minutes' FROM c WHERE q.id = c.id RETURNING q.id, q.kind, q.ref_id, q.attempts)
SELECT (SELECT jsonb_build_object('id', id, 'kind', kind, 'ref_id', ref_id, 'attempts', attempts) FROM u)`

// creditsLeftExpr is the credits a customer can still use (alias c =
// cb_customers): lots with something left that did not expire.
const creditsLeftExpr = `(SELECT COALESCE(sum(g.bal), 0) FROM (SELECT sum(k.delta) AS bal FROM cb_credits k WHERE k.customer_id = c.id AND k.kind = 'session'
   GROUP BY k.purchase_id HAVING sum(k.delta) > 0 AND (min(k.expires_at) FILTER (WHERE k.delta > 0) IS NULL OR min(k.expires_at) FILTER (WHERE k.delta > 0) > now())) g)`

// allowanceLeftExpr is what is left of the limited membership a booking was
// made with, in the period of the class (aliases b = cb_bookings, s =
// cb_sessions; $3 time zone), as {left, period}; null for any other booking.
const allowanceLeftExpr = `(SELECT jsonb_build_object('left', p.allowance_count - (SELECT COALESCE(sum(u.attendee_count), 0) FROM cb_bookings u WHERE u.membership_id = m.id
     AND u.status IN ('held', 'booked', 'attended', 'no_show', 'late_cancelled')
     AND u.starts_at >= (date_trunc(p.allowance_period, s.starts_at AT TIME ZONE $3::text) AT TIME ZONE $3::text)
     AND u.starts_at < ((date_trunc(p.allowance_period, s.starts_at AT TIME ZONE $3::text) + ('1 ' || p.allowance_period)::interval) AT TIME ZONE $3::text)),
   'period', p.allowance_period)
  FROM cb_memberships m JOIN cb_products p ON p.id = m.product_id WHERE m.id = b.membership_id AND p.allowance_count IS NOT NULL)`

// mailFactsSQL is what a queued mail says, or null when there is nothing to
// send any more: the customer is anonymised, the booking is not in the state
// the kind needs, or the waitlist entry is gone. $1 kind, $2 ref id, $3 time
// zone, $4 currency (what a desk room booking owes is in it).
const mailFactsSQL = `SELECT COALESCE(
 (SELECT jsonb_build_object('to', c.email, 'name', c.name, 'class', COALESCE(s.class_name, ''), 'instructor', COALESCE(s.instructor_name, ''), 'room', r.name,
    'starts_at', COALESCE(s.starts_at, b.starts_at), 'ends_at', b.ends_at, 'room_booking', b.room_id IS NOT NULL, 'cancel_hours', rh.cancel_window_hours,
    'booking_id', b.id, 'source', b.source, 'position', 0, 'credits', ` + creditsLeftExpr + `, 'allowance', ` + allowanceLeftExpr + `,
    'day', COALESCE(s.kind = 'day', false), 'refund_cents', COALESCE(b.refund_cents, 0),
    'refund_currency', (SELECT pu.currency FROM cb_purchases pu WHERE pu.id = b.purchase_id),
    'dates', CASE WHEN s.kind = 'day' AND $1::text = 'booked' THEN (SELECT jsonb_agg(x.starts_at ORDER BY x.starts_at) FROM cb_bookings x
       WHERE x.hold_id = b.hold_id AND x.customer_id = b.customer_id AND x.status = 'booked') END,
    'arrival', CASE WHEN (s.kind = 'day' OR b.room_id IS NOT NULL) AND $1::text = 'booked' THEN COALESCE(r.arrival_text, '') END,
    'credit_back', EXISTS (SELECT 1 FROM cb_credits k WHERE k.booking_id = b.id AND k.reason = 'session_cancelled'),
    'owing', CASE WHEN b.room_id IS NOT NULL THEN CASE WHEN b.source = 'desk' AND b.purchase_id IS NULL THEN
         jsonb_build_object('cents', b.price_cents, 'currency', COALESCE((SELECT pu.currency FROM cb_purchases pu WHERE pu.id = b.hold_id), $4::text)) END
       WHEN b.source = 'desk' AND b.purchase_id IS NULL THEN (SELECT jsonb_build_object('cents', p.price_cents * GREATEST(1, (SELECT count(*) FROM cb_bookings x WHERE x.hold_id = b.hold_id AND x.status = 'booked')), 'currency', p.currency)
       FROM cb_products p WHERE p.id = b.desk_product_id OR (p.kind = 'drop-in' AND p.active AND p.applies_to NOT LIKE 'room:%' AND p.applies_to <> 'kind:day')
       ORDER BY (p.id IS NOT DISTINCT FROM b.desk_product_id) DESC, p.price_cents, p.id LIMIT 1) END)
  FROM cb_bookings b LEFT JOIN cb_sessions s ON s.id = b.session_id JOIN cb_rooms r ON r.id = COALESCE(s.room_id, b.room_id)
  LEFT JOIN cb_room_hours rh ON rh.room_id = b.room_id JOIN cb_customers c ON c.id = b.customer_id
  WHERE $1::text <> 'waitlist_joined' AND b.id = $2::bigint AND c.anonymised_at IS NULL
    AND (($1::text IN ('booked', 'waitlist_promoted', 'reminder') AND b.status = 'booked' AND COALESCE(s.starts_at, b.starts_at) > now()
          AND NOT ($1::text IN ('waitlist_promoted', 'reminder') AND b.room_id IS NOT NULL))
      OR ($1::text = 'cancelled' AND b.status = 'cancelled') OR ($1::text = 'late_cancel' AND b.status = 'late_cancelled')
      OR ($1::text = 'session_cancelled' AND b.status = 'cancelled_by_studio')
      OR ($1::text = 'booking_failed_refunded' AND b.status = 'cancelled' AND b.refund_state IS NOT NULL))),
 (SELECT jsonb_build_object('to', c.email, 'name', c.name, 'class', s.class_name, 'instructor', s.instructor_name, 'room', r.name,
    'starts_at', s.starts_at, 'booking_id', 0, 'source', '', 'credits', ` + creditsLeftExpr + `, 'allowance', NULL::jsonb,
    'position', (SELECT count(*) FROM cb_waitlist p WHERE p.session_id = w.session_id AND (p.created_at, p.id) <= (w.created_at, w.id)))
  FROM cb_waitlist w JOIN cb_sessions s ON s.id = w.session_id JOIN cb_rooms r ON r.id = s.room_id JOIN cb_customers c ON c.id = w.customer_id
  WHERE $1::text = 'waitlist_joined' AND w.id = $2::bigint AND c.anonymised_at IS NULL AND s.status = 'scheduled' AND s.starts_at > now()),
 (SELECT jsonb_build_object('to', c.email, 'name', c.name, 'class', COALESCE(bs.class_name, ''), 'instructor', COALESCE(bs.instructor_name, ''), 'room', br.name,
    'starts_at', COALESCE(bs.starts_at, bk.starts_at), 'ends_at', bk.ends_at, 'room_booking', bk.room_id IS NOT NULL,
    'booking_id', 0, 'source', '', 'position', 0, 'credits', ` + creditsLeftExpr + `, 'allowance', NULL::jsonb,
    'product', (SELECT ` + productJSON + ` FROM cb_products p WHERE p.id = pu.product_id),
    'amount_cents', pu.amount_cents, 'currency', pu.currency, 'paid_at', pu.paid_at)
  FROM cb_purchases pu JOIN cb_customers c ON c.id = pu.customer_id
  LEFT JOIN cb_bookings bk ON bk.purchase_id = pu.id AND bk.status IN ('booked', 'attended', 'no_show', 'cancelled', 'late_cancelled', 'cancelled_by_studio')
  LEFT JOIN cb_sessions bs ON bs.id = bk.session_id LEFT JOIN cb_rooms br ON br.id = COALESCE(bs.room_id, bk.room_id)
  WHERE $1::text = 'purchase_receipt' AND pu.id = $2::bigint AND pu.status = 'paid' AND c.anonymised_at IS NULL ORDER BY (bk.status = 'booked') DESC NULLS LAST, bk.id LIMIT 1),
 (SELECT jsonb_build_object('to', c.email, 'name', c.name, 'class', '', 'instructor', '', 'room', '', 'booking_id', 0, 'source', '', 'position', 0,
    'credits', 0, 'allowance', NULL::jsonb, 'product', (SELECT ` + productJSON + ` FROM cb_products p WHERE p.id = m.product_id))
  FROM cb_memberships m JOIN cb_customers c ON c.id = m.customer_id
  WHERE $1::text = 'membership_failed' AND m.id = $2::bigint AND m.status = 'past_due' AND c.anonymised_at IS NULL),
 (SELECT jsonb_build_object('to', e.email, 'name', s.instructor_name, 'class', s.class_name, 'instructor', '', 'room', r.name,
    'starts_at', s.starts_at, 'booking_id', 0, 'source', '', 'position', 0, 'credits', 0, 'allowance', NULL::jsonb,
    'session_id', s.id, 'instructor_id', s.instructor_id,
    'booked', (SELECT COALESCE(sum(b.attendee_count), 0) FROM cb_bookings b WHERE b.session_id = s.id AND b.status IN ('booked', 'attended', 'no_show')))
  FROM cb_sessions s JOIN cb_rooms r ON r.id = s.room_id JOIN cb_instructor_emails e ON e.instructor_id = s.instructor_id
  WHERE $1::text = 'register_link' AND s.id = $2::bigint AND s.status = 'scheduled' AND s.ends_at > now() AND s.register_mailed_to = s.instructor_id))`

const (
	deleteMailSQL  = `DELETE FROM cb_mail_queue WHERE id = $1::bigint`
	backoffMailSQL = `UPDATE cb_mail_queue SET attempts = attempts + 1, next_at = now() + make_interval(secs => $2::int) WHERE id = $1::bigint`
)

// queuedMail is a row of cb_mail_queue.
type queuedMail struct {
	ID       int64  `json:"id"`
	Kind     string `json:"kind"`
	RefID    int64  `json:"ref_id"`
	Attempts int    `json:"attempts"`
}

// mailRow is what mailFactsSQL answers.
type mailRow struct {
	To         string    `json:"to"`
	Name       string    `json:"name"`
	Class      string    `json:"class"`
	Instructor string    `json:"instructor"`
	Room       string    `json:"room"`
	StartsAt   time.Time `json:"starts_at"`
	BookingID  int64     `json:"booking_id"`
	Source     string    `json:"source"`
	Position   int       `json:"position"`
	Credits    int       `json:"credits"`
	Allowance  *struct {
		Left   int    `json:"left"`
		Period string `json:"period"`
	} `json:"allowance"`
	CreditBack bool       `json:"credit_back"`
	Owing      *deskMoney `json:"owing"`
	Product    *product   `json:"product"`
	// Day is a desk-day booking; Dates are all the booked dates of its
	// purchase and Arrival the room's own arrival text ("" = use the default),
	// both only for the booked mail. RefundCents and RefundCurrency are what a
	// booking_failed_refunded mail says.
	Day bool `json:"day"`
	// RoomBooking is an hourly room booking: no class or instructor, its start
	// and end are the booking's, and CancelHours is the room's own cancel window.
	RoomBooking    bool        `json:"room_booking"`
	EndsAt         time.Time   `json:"ends_at"`
	CancelHours    *int        `json:"cancel_hours"`
	Dates          []time.Time `json:"dates"`
	Arrival        string      `json:"arrival"`
	RefundCents    int64       `json:"refund_cents"`
	RefundCurrency string      `json:"refund_currency"`
	AmountCents    int64       `json:"amount_cents"`
	Currency       string      `json:"currency"`
	PaidAt         time.Time   `json:"paid_at"`
	// SessionID, InstructorID and Booked are the register_link facts.
	SessionID    int64  `json:"session_id"`
	InstructorID string `json:"instructor_id"`
	Booked       int    `json:"booked"`
}

// factsError is a failure to read what a mail says, as opposed to a failure of
// the mail service.
type factsError struct{ err error }

func (e factsError) Error() string { return "mail facts: " + e.err.Error() }
func (e factsError) Unwrap() error { return e.err }

// mailBackoff is how long a failed mail waits: 5 minutes, doubled for each
// attempt already made, at most a day.
func mailBackoff(attempts int) int {
	if attempts > 8 {
		return 86400
	}
	return min(300<<attempts, 86400)
}

// mailCron queues the reminders that are due, then sends the queue. A mail is
// deleted after the host accepted it, never on an error: a run that stops
// between the send and the delete sends that mail twice, which is accepted.
func mailCron(budget time.Duration) {
	deadline := now().Add(budget)
	over := func() bool { return !now().Before(deadline) }
	s, err := loadSettings()
	if err != nil {
		logStep("mail settings", err) // every mail states a time in the studio's zone: wait for the next run
		return
	}
	if err := dbExec(queueRemindersSQL, s.Loc.String()); err != nil {
		logStep("mail reminders", err)
	}
	origin := siteOrigin()
	if origin == "" {
		logStep("mail site url", errNoOrigin) // the rows stay for the next run
		return
	}
	if registerPageExists() { // the link needs the site's /register page
		if err := dbExec(queueRegisterSQL, now().UTC().Format(time.RFC3339Nano), s.RegisterLinkHoursBefore); err != nil {
			logStep("mail register", err)
		}
	}
	tpl := loadTemplates()
	for range mailBatch {
		if over() {
			return
		}
		var m *queuedMail
		if err := dbJSON(claimSQL, &m); err != nil {
			logStep("mail claim", err)
			return
		}
		if m == nil {
			return
		}
		if !settle(*m, s, origin, tpl) {
			return
		}
	}
}

// settle sends one leased mail and updates the queue. It returns false when
// the run must stop: the mail service is out of quota or down, or the
// database failed; the lease then runs out and the mail is offered again.
func settle(m queuedMail, s settings, origin string, tpl map[string]mailTemplate) bool {
	_, err := deliver(m, s, origin, tpl) // nothing to send counts as sent: the row goes
	var fe factsError
	switch {
	case errors.As(err, &fe):
		logStep("mail facts", fe.err)
		return false
	case err != nil && mailRetryable(err):
		logStep("mail send", err)
		return false
	case err != nil:
		logStep("mail send", err)
		if m.Attempts+1 >= mailMaxAttempts {
			return forget(m)
		}
		if err := dbExec(backoffMailSQL, m.ID, mailBackoff(m.Attempts)); err != nil {
			logStep("mail backoff", err)
			return false
		}
		return true
	}
	return forget(m)
}

func forget(m queuedMail) bool {
	if err := dbExec(deleteMailSQL, m.ID); err != nil {
		logStep("mail delete", err)
		return false
	}
	return true
}

// deliver composes and sends one mail. sendable is false when there was
// nothing to send any more. A facts failure is a factsError.
func deliver(m queuedMail, s settings, origin string, tpl map[string]mailTemplate) (sendable bool, err error) {
	var row *mailRow
	if err := dbJSON(mailFactsSQL, &row, m.Kind, m.RefID, s.Loc.String(), s.Currency); err != nil {
		return false, factsError{err}
	}
	if row == nil {
		return false, nil
	}
	f := mailFacts{
		Name: row.Name, Class: row.Class, Room: row.Room, Instructor: row.Instructor, Day: row.Day,
		Studio: s.StudioName, Sign: s.signName(),
	}
	if !row.StartsAt.IsZero() {
		f.When = whenText(row.StartsAt, s.Loc)
	}
	if row.RoomBooking {
		// The room takes the place of the class: "Canal Room, Tue 9 Dec, 10:00 to 12:00".
		f.RoomBooking, f.Class, f.Room = true, row.Room, ""
		if !row.EndsAt.IsZero() {
			f.When += " to " + row.EndsAt.In(s.Loc).Format("15:04")
		}
	}
	if row.Product != nil {
		f.Product = row.Product.Name
	} else if row.RoomBooking {
		f.Product = "Room booking, " + row.Room
	}
	switch m.Kind {
	case "booked", "waitlist_promoted", "reminder":
		if row.RoomBooking {
			window := time.Duration(s.RoomCancelWindowHours) * time.Hour
			if row.CancelHours != nil {
				window = time.Duration(*row.CancelHours) * time.Hour
			}
			if dl := row.StartsAt.Add(-window); dl.After(now()) {
				f.Lines = append(f.Lines, "Cancel free until: "+dl.In(s.Loc).Format("Mon 2 Jan, 15:04"))
			}
		} else if dl := cancelDeadline(row.StartsAt, s); !row.Day && s.LateCancelRule != "free" && dl.After(now()) {
			f.Lines = append(f.Lines, "Cancel free until: "+dl.In(s.Loc).Format("Mon 2 Jan, 15:04"))
		}
		if row.Owing != nil {
			f.Lines = append(f.Lines, "You pay "+shortMoney(row.Owing.Cents, row.Owing.Currency)+" at the desk.")
		}
	case "waitlist_joined":
		f.Lines = append(f.Lines, "Waitlist position: "+strconv.Itoa(row.Position))
	case "session_cancelled":
		switch {
		case row.CreditBack:
			f.Lines = append(f.Lines, "A class credit is back in your account.")
		case row.Source == "desk" || row.Source == "included":
			f.Lines = append(f.Lines, "Nothing was charged for this booking.")
		}
	case "purchase_receipt":
		f.Lines = append(f.Lines, receiptLines(row, s)...)
	case "register_link":
		f.Lines = append(f.Lines, "Booked: "+strconv.Itoa(row.Booked))
	case "booking_failed_refunded":
		if row.RefundCents > 0 {
			f.Lines = append(f.Lines, "Refunded: "+formatMoney(row.RefundCents, row.RefundCurrency))
		} else {
			f.Lines = append(f.Lines, "Nothing was charged for this booking.")
		}
	}
	if m.Kind == "booked" && (row.Day || row.RoomBooking) {
		for _, d := range row.Dates {
			f.Dates = append(f.Dates, d.In(s.Loc).Format("Mon 2 Jan"))
		}
		f.Arrival = arrivalText(row.Arrival, s)
	}
	if m.Kind != "booking_failed_refunded" && (row.Source == "credit" || row.Credits > 0) {
		f.Lines = append(f.Lines, "Credits left: "+strconv.Itoa(row.Credits))
	}
	if row.Allowance != nil {
		f.Lines = append(f.Lines, "Classes left this "+row.Allowance.Period+": "+strconv.Itoa(max(row.Allowance.Left, 0)))
	}
	switch m.Kind {
	case "booked", "waitlist_promoted", "reminder":
		key, err := signingKey()
		if err != nil {
			return false, factsError{err}
		}
		f.Links = append(f.Links, [2]string{"Add to calendar", origin + "/p/class-booking/ics/" + signID(key, "ics", row.BookingID)})
	}
	if m.Kind == "membership_failed" {
		f.Links = append(f.Links, [2]string{"Manage membership", origin + "/p/class-booking/portal"})
	}
	if m.Kind == "register_link" {
		key, err := signingKey()
		if err != nil {
			return false, factsError{err}
		}
		tok := signRegister(key, row.SessionID, registerExpiry(row.StartsAt, s.Loc), row.InstructorID)
		f.Links = append(f.Links, [2]string{"Open the register", origin + "/p/class-booking/register/" + tok})
	} else {
		f.Links = append(f.Links, [2]string{"My account", origin + "/account"})
	}
	subject, text := composeMail(m.Kind, f, tpl[m.Kind])
	if m.Kind == "reminder" && sameLocalDay(row.StartsAt, now(), s.Loc) {
		if rest, ok := strings.CutPrefix(subject, "Tomorrow: "); ok {
			subject = "Today: " + rest
		}
	}
	return true, sendMail(row.To, subject, text)
}

// sameLocalDay reports that two moments fall on the same date in loc.
func sameLocalDay(a, b time.Time, loc *time.Location) bool {
	ay, am, ad := a.In(loc).Date()
	by, bm, bd := b.In(loc).Date()
	return ay == by && am == bm && ad == bd
}

// receiptLines are the facts of a receipt: what was bought, what it cost and
// when, and for a membership the plain terms of the renewal and how to cancel.
func receiptLines(row *mailRow, s settings) []string {
	if row.Product == nil && row.RoomBooking {
		lines := []string{"Amount: " + formatMoney(row.AmountCents, row.Currency)}
		if !row.PaidAt.IsZero() {
			lines = append(lines, "Date: "+row.PaidAt.In(s.Loc).Format("Mon 2 Jan 2006"))
		}
		return lines
	}
	if row.Product == nil {
		return nil
	}
	lines := []string{"Product: " + row.Product.Name, "Amount: " + formatMoney(row.AmountCents, row.Currency)}
	if !row.PaidAt.IsZero() {
		lines = append(lines, "Date: "+row.PaidAt.In(s.Loc).Format("Mon 2 Jan 2006"))
	}
	lines = append(lines, "Includes: "+planTerms(*row.Product))
	if r := renewalTerms(*row.Product, s); r != "" {
		lines = append(lines, r)
	}
	return lines
}
