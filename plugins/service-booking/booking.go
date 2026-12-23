package main

// heldVisit is a hold read back by its token.
type heldVisit struct {
	ID        int64      `json:"id"`
	Items     []holdItem `json:"items"`
	StaffID   *int64     `json:"staff_id"`
	StartsAt  string     `json:"starts_at"`
	ExpiresAt string     `json:"expires_at"`
	Live      bool       `json:"live"`
	StaffName string     `json:"staff_name"`
	// Visit is the address data of a visit at the customer's address, nil
	// otherwise.
	Visit *holdVisitData `json:"visit"`
}

// bookingRef is the booking found by the secret of a token.
type bookingRef struct {
	ID          int64  `json:"id"`
	Status      string `json:"status"`
	PaymentMode string `json:"payment_mode"` // none, deposit or card

	DepositCents int64 `json:"deposit_cents"`
	VoucherCents int64 `json:"voucher_cents"` // what the booking's gift voucher is to cover
	PaidCents    int64 `json:"paid_cents"`    // what the card has paid of the deposit
}

// holdLookup is what a hold token stands for: the hold while its row exists
// (live or lapsed), and the booking made from it. The booking keeps the secret
// of the hold, so a repeated post after the confirmation still finds it.
type holdLookup struct {
	Hold    *heldVisit  `json:"hold"`
	Booking *bookingRef `json:"booking"`
}

const lookupHoldSQL = `SELECT jsonb_build_object(
 'hold', (SELECT jsonb_build_object('id', h.id, 'items', h.items, 'staff_id', h.staff_id, 'starts_at', h.starts_at,
    'expires_at', h.expires_at, 'live', h.expires_at > now(),
    'staff_name', COALESCE((SELECT p.name FROM sbk_staff p WHERE p.id = h.staff_id), ''), 'visit', h.visit) FROM sbk_holds h WHERE h.token_hash = $1::text),
 'booking', (SELECT jsonb_build_object('id', b.id, 'status', b.status, 'payment_mode', b.payment_mode,
    'deposit_cents', b.deposit_cents, 'voucher_cents', b.voucher_cents, 'paid_cents', b.paid_cents) FROM sbk_bookings b WHERE b.secret = $2::text))`

func lookupHold(secret string) (holdLookup, error) {
	var out holdLookup
	err := dbJSON(lookupHoldSQL, &out, hashSecret(secret), secret)
	return out, err
}

// guestIn is what the client typed on the details step.
type guestIn struct {
	Name, Email, Phone string
	OptIn              bool
	BirthDate          string // YYYY-MM-DD or ""; sealed after the booking is written, never an SQL argument
}

// detailsSQL writes the client and the held booking (with the test as its own
// held booking when the hold carries one) in ONE statement, from the lines of
// a live hold: times, prices, people and rooms are the hold's, never the
// form's. $1 the hold id, $2 the booking ref, $3 the secret, $4 the test
// booking ref, $5 name, $6 email, $7 phone, $8 opt-in, $9 currency. A hold
// that already has its booking returns that booking and writes nothing (a
// repeated post). A returning client is found by lower(email) (the oldest id)
// and is never changed by this form (name, phone and opt-in stay as stored:
// the email is not verified); the name typed here is kept on the booking, and
// the opt-in only counts for a client created by this statement. $10 the
// payment mode, $11 the deposit and $12 the no-show fee of the server's plan
// (planPayment); a paid plan leaves policy_accepted_at (and fee_agreed_at) to
// the pay step, which carries the tick. The hold's visit data (a visit at the
// customer's address) is copied to the booking: location, address, postcode,
// access notes and the arrival window. The booking's mode is video when a
// line of the hold says so (the hold's items carry it, never the form).
const detailsSQL = `WITH h AS (SELECT id, items, visit FROM sbk_holds WHERE id = $1::bigint AND expires_at > now() FOR UPDATE),
 old AS (SELECT id FROM sbk_bookings WHERE hold_id = $1::bigint),
 fresh AS (SELECT h.id, h.items, h.visit FROM h WHERE NOT EXISTS (SELECT 1 FROM old)),
 li AS (SELECT x.* FROM fresh, jsonb_to_recordset(fresh.items) AS x(kind text, service_id text, name text, staff_id bigint,
   resource_id bigint, starts_at timestamptz, ends_at timestamptz, minutes int, buffer int, price_cents bigint, travel int, mode text)),
 svc AS (SELECT * FROM li WHERE kind = 'service'),
 tst AS (SELECT * FROM li WHERE kind = 'test'),
 ex AS (SELECT id FROM sbk_clients WHERE $6::text <> '' AND lower(email) = lower($6::text) ORDER BY id LIMIT 1),
 cl AS (INSERT INTO sbk_clients (name, email, phone, marketing_opt_in) SELECT $5::text, $6::text, $7::text, $8::boolean
   FROM fresh WHERE NOT EXISTS (SELECT 1 FROM ex) RETURNING id),
 bid AS (SELECT nextval('sbk_bookings_id_seq') AS id FROM fresh WHERE EXISTS (SELECT 1 FROM svc)),
 tid AS (SELECT nextval('sbk_bookings_id_seq') AS id FROM bid WHERE EXISTS (SELECT 1 FROM tst)),
 b AS (INSERT INTO sbk_bookings (id, ref, client_id, staff_id, status, starts_at, ends_at, source, payment_mode, deposit_cents,
     paid_cents, cells_wanted, cells_taken, total_cents, currency, created_by, secret, hold_id, policy_accepted_at, guest_name, noshow_fee_cents,
     location, address, postcode, access_notes, window_starts_at, window_ends_at, mode)
   SELECT bid.id, $2::text, COALESCE((SELECT id FROM ex), (SELECT id FROM cl)), (SELECT min(staff_id) FROM svc), 'held',
     (SELECT min(starts_at) FROM svc), (SELECT max(ends_at) FROM svc), 'online', $10::text, $11::bigint, 0, 0, 0,
     (SELECT COALESCE(sum(price_cents), 0) FROM svc), $9::text, 'online', $3::text, $1::bigint,
     CASE WHEN $10::text = 'none' THEN now() END, $5::text, $12::bigint,
     CASE WHEN (SELECT visit FROM fresh) IS NULL THEN 'at_business' ELSE 'at_customer' END,
     COALESCE((SELECT visit->>'address' FROM fresh), ''), COALESCE((SELECT visit->>'postcode' FROM fresh), ''),
     COALESCE((SELECT visit->>'access_notes' FROM fresh), ''),
     (SELECT (visit->>'window_start')::timestamptz FROM fresh), (SELECT (visit->>'window_end')::timestamptz FROM fresh),
     CASE WHEN EXISTS (SELECT 1 FROM svc WHERE mode = 'video') THEN 'video' ELSE 'in_person' END
   FROM bid RETURNING id),
 t AS (INSERT INTO sbk_bookings (id, ref, client_id, staff_id, status, starts_at, ends_at, source, payment_mode, deposit_cents,
     paid_cents, cells_wanted, cells_taken, total_cents, currency, created_by, parent_booking_id)
   SELECT tid.id, $4::text, COALESCE((SELECT id FROM ex), (SELECT id FROM cl)), tst.staff_id, 'held', tst.starts_at, tst.ends_at,
     'online', 'none', 0, 0, 0, 0, tst.price_cents, $9::text, 'online', (SELECT id FROM b)
   FROM tid, tst RETURNING id),
 i AS (INSERT INTO sbk_booking_items (booking_id, position, kind, service_id, staff_id, resource_id, starts_at, ends_at,
     duration_minutes, buffer_after_minutes, price_cents, travel_minutes)
   SELECT (SELECT id FROM b), (row_number() OVER (ORDER BY s.starts_at, s.service_id))::smallint, 'service', s.service_id, s.staff_id,
     NULLIF(s.resource_id, 0), s.starts_at, s.ends_at, s.minutes, s.buffer, s.price_cents, COALESCE(s.travel, 0) FROM svc s
   UNION ALL SELECT (SELECT id FROM t), 1, 'test', s.service_id, s.staff_id, NULLIF(s.resource_id, 0), s.starts_at, s.ends_at,
     s.minutes, s.buffer, s.price_cents, COALESCE(s.travel, 0) FROM tst s
   RETURNING 1)
SELECT jsonb_build_object('id', COALESCE((SELECT id FROM b), (SELECT id FROM old)), 'repeat', EXISTS (SELECT 1 FROM old),
  'items', (SELECT count(*) FROM i), 'client_id', COALESCE((SELECT id FROM ex), (SELECT id FROM cl), 0))`

type detailsOut struct {
	ID       *int64 `json:"id"`
	Repeat   bool   `json:"repeat"`
	ClientID int64  `json:"client_id"`
}

// saveDetails writes the held booking of a hold. The two constraint errors
// the caller handles are sbk_bookings_ref_key (new ref) and
// sbk_bookings_hold_key or sbk_bookings_secret_key (a concurrent post of the
// same hold won: run it again to read its booking).
func saveDetails(holdID int64, ref, secret, testRef string, g guestIn, currency string, plan payPlan) (detailsOut, error) {
	var out detailsOut
	err := dbJSON(detailsSQL, &out, holdID, ref, secret, testRef, g.Name, g.Email, g.Phone, g.OptIn, currency,
		plan.Mode, plan.DepositCents, plan.FeeCents)
	return out, err
}

// Outcomes of confirmBooking.
const (
	outConfirmed = "confirmed" // the booking is confirmed now
	outDuplicate = "duplicate" // it already was: nothing changed
	outGone      = "gone"      // cancelled, expired or missing
	outVoucher   = "voucher"   // the booking's gift voucher could not be spent: nothing changed
)

// confirmSQL confirms a held booking (and its held test) in ONE statement.
// It locks the held rows, re-inserts every cell of the booking and of its
// test, taking over a free cell or a cell of the booking's own hold, and sets
// each booking's counts to what was wanted and what was taken: a short count
// fails sbk_bookings_all_cells and the whole statement rolls back, so a time
// taken meanwhile is never half confirmed. It also deletes the hold and
// queues the confirmation (and the owner notice when $2 is an address), once.
// A confirm after the hold lapsed still succeeds when nobody took the time.
// The row b is read first in the answer: its lock must be taken before u
// changes the row, since a row this statement changed is skipped by a later
// lock. $1 the booking id, $2 the owner's address ("" = none), $3 revive: a
// booking the cron expired while its payment was in flight is confirmed too
// (only confirmPaid sets it).
//
// A booking with a gift voucher also spends it here: bv is what the voucher
// still owes the booking, LEAST(voucher_cents, deposit_cents - paid_cents),
// read from the locked rows of fam, so a deposit the card already paid in
// full leaves nothing to spend. vs takes it off the balance in ONE conditional
// update (status, balance, expiry and currency in its WHERE) and vl writes
// the ledger row. Nothing is confirmed unless the spend happened: w, and so
// the cells, and u wait for vs, and a refused spend answers outVoucher with
// nothing changed. A cell conflict still rolls back the spend with the rest.
// $4 the site-local day (YYYY-MM-DD), $5 records the policy tick of a booking
// confirmed by its voucher alone (the pay step's tick, taken here).
const confirmSQL = `WITH fam AS (SELECT id, voucher_id, voucher_cents, deposit_cents, paid_cents, currency FROM sbk_bookings
   WHERE (id = $1::bigint OR parent_booking_id = $1::bigint) AND (status = 'held' OR ($3::boolean AND status = 'expired'))
   ORDER BY id FOR UPDATE),
 bv AS (SELECT fam.voucher_id, LEAST(fam.voucher_cents, fam.deposit_cents - fam.paid_cents) AS cents, fam.currency FROM fam
   WHERE fam.id = $1::bigint AND fam.voucher_id IS NOT NULL AND LEAST(fam.voucher_cents, fam.deposit_cents - fam.paid_cents) > 0),
 vs AS (UPDATE sbk_vouchers v SET balance_cents = v.balance_cents - bv.cents, updated_at = now() FROM bv
   WHERE v.id = bv.voucher_id AND v.status = 'active' AND v.balance_cents >= bv.cents AND v.expires_on >= $4::date AND v.currency = bv.currency
   RETURNING v.id, bv.cents),
 vl AS (INSERT INTO sbk_voucher_ledger (voucher_id, booking_id, delta_cents, reason, by_role)
   SELECT id, $1::bigint, -cents, 'redeem', 'client' FROM vs RETURNING 1),
 b AS (SELECT status, hold_id, client_id FROM sbk_bookings WHERE id = $1::bigint FOR UPDATE),
 w AS (SELECT DISTINCT bi.booking_id, o.k, o.id, g AS c
   FROM sbk_booking_items bi JOIN fam ON fam.id = bi.booking_id,
   LATERAL (SELECT 'staff'::text AS k, bi.staff_id AS id, bi.travel_minutes AS tr
            UNION ALL SELECT 'resource', bi.resource_id, 0 WHERE bi.resource_id IS NOT NULL) o,
   generate_series(bi.starts_at - make_interval(mins => o.tr),
     bi.ends_at + make_interval(mins => bi.buffer_after_minutes + o.tr) - interval '5 minutes', interval '5 minutes') g
   WHERE NOT EXISTS (SELECT 1 FROM bv) OR EXISTS (SELECT 1 FROM vs)),
 c AS (INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, booking_id)
   SELECT w.k, w.id, w.c, w.booking_id FROM w ORDER BY w.k, w.id, w.c
   ON CONFLICT ON CONSTRAINT sbk_cells_owner_cell DO UPDATE SET booking_id = EXCLUDED.booking_id, hold_id = NULL,
     expires_at = NULL, block_id = NULL, time_off_id = NULL
     WHERE (` + freeCellCond + `) OR sbk_cells.hold_id = (SELECT hold_id FROM b)
   RETURNING booking_id),
 u AS (UPDATE sbk_bookings SET status = 'confirmed', updated_at = now(),
     policy_accepted_at = CASE WHEN $5::boolean AND sbk_bookings.id = $1::bigint THEN COALESCE(policy_accepted_at, now()) ELSE policy_accepted_at END,
     cells_wanted = (SELECT count(*) FROM w WHERE w.booking_id = sbk_bookings.id),
     cells_taken = (SELECT count(*) FROM c WHERE c.booking_id = sbk_bookings.id)
   FROM fam WHERE sbk_bookings.id = fam.id AND (NOT EXISTS (SELECT 1 FROM bv) OR EXISTS (SELECT 1 FROM vs)) RETURNING sbk_bookings.id),
 d AS (DELETE FROM sbk_holds WHERE id = (SELECT hold_id FROM b) AND EXISTS (SELECT 1 FROM u) RETURNING 1),
 m AS (INSERT INTO sbk_mail_queue (kind, ref, to_email)
   SELECT '` + mailConfirmation + `', $1::text, cl.email FROM sbk_clients cl, b, u WHERE cl.id = b.client_id AND cl.email <> '' AND u.id = $1::bigint
   UNION ALL SELECT '` + mailOwner + `', $1::text || ':new', $2::text FROM u WHERE $2::text <> '' AND u.id = $1::bigint
   ON CONFLICT ON CONSTRAINT sbk_mail_queue_kind_ref_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('booking', (SELECT count(*) FROM b), 'outcome', CASE
  WHEN (SELECT count(*) FROM u) > 0 THEN '` + outConfirmed + `'
  WHEN (SELECT status FROM b) = 'confirmed' THEN '` + outDuplicate + `'
  WHEN EXISTS (SELECT 1 FROM bv) AND NOT EXISTS (SELECT 1 FROM vs) THEN '` + outVoucher + `'
  ELSE '` + outGone + `' END, 'cells', (SELECT count(*) FROM c),
  'mail', (SELECT count(*) FROM m), 'held', (SELECT count(*) FROM d), 'spent', (SELECT count(*) FROM vl))`

// confirmBooking confirms a held booking once. A time that was taken is the
// error for which isLostRace is true.
func confirmBooking(id int64, contact string) (string, error) {
	return confirm(id, contact, false)
}

// confirmPaid is confirmBooking for a booking that has been paid: it also
// revives a booking that expired meanwhile, when its time is still free.
func confirmPaid(id int64, contact string) (string, error) {
	return confirm(id, contact, true)
}

func confirm(id int64, contact string, revive bool) (string, error) {
	return confirmWith(id, contact, revive, false)
}

// confirmByVoucher confirms a held booking whose deposit its gift voucher
// covers in full: the spend and the confirmation are one statement, and the
// policy tick the client gave is recorded in it. The caller has checked the
// mode and the amounts; the statement guards the money. outVoucher means the
// voucher could not pay and nothing changed.
func confirmByVoucher(id int64, contact string) (string, error) {
	return confirmWith(id, contact, false, true)
}

// confirmWith runs confirmSQL. policy records the policy tick on the booking.
func confirmWith(id int64, contact string, revive, policy bool) (string, error) {
	var out struct {
		Outcome string `json:"outcome"`
	}
	if err := dbJSON(confirmSQL, &out, id, contact, revive, voucherToday(), policy); err != nil {
		return "", err
	}
	return out.Outcome, nil
}

// voucherToday is the site-local day the voucher expiry is judged by.
func voucherToday() string {
	return now().In(loadSettings().Loc).Format(dateLayout)
}

// expireHeldSQL ends held online bookings whose hold is gone or lapsed, with
// their held test, in ONE statement: $1 is the batch size. A test is never
// picked on its own (it has no hold of its own): it follows its treatment.
const expireHeldSQL = `WITH e AS (UPDATE sbk_bookings SET status = 'expired', updated_at = now() WHERE id IN (
   SELECT b.id FROM sbk_bookings b WHERE b.status = 'held' AND b.source = 'online' AND b.parent_booking_id IS NULL
     AND NOT EXISTS (SELECT 1 FROM sbk_holds h WHERE h.id = b.hold_id AND h.expires_at > now())
   ORDER BY b.id LIMIT $1::int FOR UPDATE SKIP LOCKED) RETURNING id),
 k AS (UPDATE sbk_bookings SET status = 'expired', updated_at = now()
   WHERE parent_booking_id IN (SELECT id FROM e) AND status = 'held' RETURNING id)
SELECT jsonb_build_object('expired', (SELECT count(*) FROM e), 'tests', (SELECT count(*) FROM k))`

// expireHeld ends lapsed held bookings in batches while over() is false. A
// host error ends it and is returned; so does a short batch.
func expireHeld(over func() bool) error {
	for range expireBatches {
		if over() {
			return nil
		}
		var out struct {
			Expired int64 `json:"expired"`
		}
		if err := dbJSON(expireHeldSQL, &out, expireBatch); err != nil || out.Expired < expireBatch {
			return err
		}
	}
	return nil
}
