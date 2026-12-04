package main

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"hatamoto.dev/sdk"
)

func sampleBookingIn() bookingIn {
	q := stayQuery{CheckIn: "2027-05-10", CheckOut: "2027-05-13", Adults: 2, Children: 1}
	days := 14
	return bookingIn{
		Source: "direct", Q: q, RoomTypeID: "r1",
		Plan:   ratePlan{ID: 2, Code: "flex", Name: "Flexible", PayMode: "full", CancelDaysBefore: &days},
		HoldID: 7, UnitID: 11,
		Quote: quoteResult{OK: true, Total: 51600, Currency: "EUR", Nights: 3, CityTaxHotel: 900,
			Lines: []quoteLine{{Label: "3 nights", Cents: 46200, Kind: "room"}}},
		Pay: payPlan{Mode: "full", PayNow: 51600}, Origin: "https://hotel.example.com", Offer: "summer",
	}
}

// bookingHost answers the insert with id 9 (or the given cell) and any other
// statement with cell2.
func bookingHost(t *testing.T, insert, other string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "INSERT INTO stay_bookings") {
			return insert, nil
		}
		return other, nil
	}
	return h
}

func TestCreateBookingOneStatement(t *testing.T) {
	h := bookingHost(t, `{"id":9,"full":false}`, `null`)
	id, code, secret, full, err := createBooking(sampleBookingIn())
	if err != nil || id != 9 || full || !bookingCodeRe.MatchString(code) || !hex32.MatchString(secret) {
		t.Fatalf("%d %q %q %v %v", id, code, secret, full, err)
	}
	c := assertOneStatement(t, h, "INSERT INTO stay_bookings")
	for _, want := range []string{"FOR UPDATE", "xok", "'held'", "INSERT INTO stay_booking_extras"} {
		if !strings.Contains(c.sql, want) {
			t.Errorf("SQL lacks %q", want)
		}
	}
	for _, bad := range []string{"2027", "Flexible", "hotel.example.com", "summer"} {
		if strings.Contains(c.sql, bad) {
			t.Errorf("input %q is inlined in the SQL", bad)
		}
	}
	if len(c.args) != 26 || c.args[0] != "{}" || c.args[3] != code || c.args[16] != int64(51600) || c.args[21] != "2027-04-26" || c.args[25] != 0 {
		t.Errorf("args = %v", c.args)
	}
}

// A held booking has no guest yet (D36).
func TestCreateBookingHeldWithoutGuest(t *testing.T) {
	h := bookingHost(t, `{"id":9,"full":false}`, `null`)
	if _, _, _, _, err := createBooking(sampleBookingIn()); err != nil {
		t.Fatal(err)
	}
	for _, col := range []string{"guest_name", "guest_email", "guest_phone", "terms_accepted_at"} {
		if strings.Contains(h.dbCalls()[0].sql, col) {
			t.Errorf("the hold-time insert writes %s", col)
		}
	}
}

func TestCreateBookingNonRefundableHasNoDeadline(t *testing.T) {
	h := bookingHost(t, `{"id":9,"full":false}`, `null`)
	in := sampleBookingIn()
	in.Plan.CancelDaysBefore, in.Offer = nil, ""
	if _, _, _, _, err := createBooking(in); err != nil {
		t.Fatal(err)
	}
	c := h.dbCalls()[0]
	if c.args[21] != nil || c.args[23] != nil {
		t.Errorf("deadline %v, offer %v: want NULL", c.args[21], c.args[23])
	}
}

func TestCreateBookingExtraFull(t *testing.T) {
	h := bookingHost(t, `{"id":null,"full":true}`, `null`)
	in := sampleBookingIn()
	in.Extras = []extra{{ID: 3, Name: "Parking", Unit: "night", PriceCents: 1800}}
	id, _, _, full, err := createBooking(in)
	if err != nil || id != 0 || !full {
		t.Fatalf("%d %v %v", id, full, err)
	}
	if n := len(h.dbCalls()); n != 1 {
		t.Errorf("%d statements: nothing to recount when nothing was inserted", n)
	}
}

func TestCreateBookingExtrasArgs(t *testing.T) {
	h := bookingHost(t, `{"id":9,"full":false}`, `{"withdrawn":false}`)
	in := sampleBookingIn()
	in.Extras = []extra{{ID: 8, Name: "Breakfast", Unit: "guest_night", PriceCents: 1000}, {ID: 3, Name: "Parking", Unit: "night", PriceCents: 1800}}
	if _, _, _, full, err := createBooking(in); err != nil || full {
		t.Fatal(full, err)
	}
	c := h.dbCalls()[0]
	// Ids sorted, rows priced for the stay (3 nights, 3 guests).
	if c.args[0] != "{3,8}" || c.args[25] != 2 {
		t.Errorf("ids %v count %v", c.args[0], c.args[25])
	}
	rows := c.args[24].(string)
	for _, want := range []string{`"extra_id":8`, `"unit_cents":1000`, `"total_cents":9000`, `"extra_id":3`, `"total_cents":5400`} {
		if !strings.Contains(rows, want) {
			t.Errorf("extras JSON %s lacks %s", rows, want)
		}
	}
}

// The insert counts on its snapshot, so the booking recounts and withdraws.
func TestCreateBookingRecountsAndWithdraws(t *testing.T) {
	h := bookingHost(t, `{"id":9,"full":false}`, `{"withdrawn":true}`)
	in := sampleBookingIn()
	in.Extras = []extra{{ID: 3, Name: "Parking", Unit: "night", PriceCents: 1800}}
	id, _, _, full, err := createBooking(in)
	if err != nil || id != 0 || !full {
		t.Fatalf("%d %v %v", id, full, err)
	}
	calls := h.dbCalls()
	if len(calls) != 2 || calls[1].args[0] != int64(9) {
		t.Fatalf("calls = %+v", calls)
	}
	for _, want := range []string{"status = 'failed'", "DELETE FROM stay_booking_extras", "cap_per_night", "'held', 'confirmed'"} {
		if !strings.Contains(calls[1].sql, want) {
			t.Errorf("recount SQL lacks %q", want)
		}
	}
	assertGuardWords(t, calls[1].sql)
}

func TestCodeCollisionRetries(t *testing.T) {
	collide := &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: duplicate key value violates unique constraint "stay_bookings_code_key"`}
	var codes []string
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		codes = append(codes, c.args[3].(string))
		if len(codes) < 3 {
			return "", collide
		}
		return `{"id":4,"full":false}`, nil
	}
	id, code, secret, _, err := createBooking(sampleBookingIn())
	if err != nil || id != 4 || len(codes) != 3 || code != codes[2] {
		t.Fatalf("%d %q %v codes %v", id, code, err, codes)
	}
	// The secret and pay code stay the same across tries; the code is drawn again.
	if !hex32.MatchString(secret) || codes[0] == codes[1] && codes[1] == codes[2] {
		t.Errorf("secret %q codes %v", secret, codes)
	}

	// Five collisions in a row give up with a fixed error.
	n := 0
	h.answer = func(call) (string, error) { n++; return "", collide }
	if _, _, _, _, err := createBooking(sampleBookingIn()); err == nil || n != maxCodeTries {
		t.Errorf("err %v after %d tries", err, n)
	}
	// Another database error is not retried.
	n = 0
	h.answer = func(call) (string, error) { n++; return "", errors.New("db down") }
	if _, _, _, _, err := createBooking(sampleBookingIn()); err == nil || n != 1 {
		t.Errorf("err %v after %d tries", err, n)
	}
}

func TestConfirmOutcomes(t *testing.T) {
	for _, want := range []string{outConfirmed, outDuplicate, outMismatch, outLapsed} {
		h := newFakeHost(t)
		h.answer = func(call) (string, error) { return `{"outcome":"` + want + `"}`, nil }
		got, err := confirmBooking(5, 51600, "EUR")
		if err != nil || got != want {
			t.Errorf("%s: %q %v", want, got, err)
		}
		c := h.dbCalls()[0]
		if len(c.args) != 3 || c.args[0] != int64(5) || c.args[1] != int64(51600) || c.args[2] != "EUR" {
			t.Errorf("args = %v", c.args)
		}
	}
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("down") }
	if _, err := confirmBooking(5, 1, "EUR"); err == nil {
		t.Error("a database error must come back")
	}
}

// The nights get the booking id before the hold row goes, in one statement.
func TestConfirmDeletesHoldKeepsNights(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"outcome":"confirmed"}`, nil }
	if _, err := confirmBooking(5, 100, "EUR"); err != nil {
		t.Fatal(err)
	}
	c := assertOneStatement(t, h, "UPDATE stay_nights SET booking_id")
	set, del := strings.Index(c.sql, "UPDATE stay_nights SET booking_id"), strings.Index(c.sql, "DELETE FROM stay_holds")
	if set < 0 || del < 0 || set > del {
		t.Errorf("nights at %d, hold delete at %d", set, del)
	}
	for _, want := range []string{"booking_id IS NULL", "expires_at > now()", "FOR UPDATE", "status = 'held'", "'amount_mismatch'"} {
		if !strings.Contains(c.sql, want) {
			t.Errorf("SQL lacks %q", want)
		}
	}
	if strings.Contains(c.sql, "infinity") || strings.Contains(c.sql, "DELETE FROM stay_nights") {
		t.Error("confirm must not free or fake-extend nights")
	}
}

// bookingTokenHost serves a stay_meta key and the booking rows by secret.
func bookingTokenHost(t *testing.T, rows map[string]string) (*fakeHost, string) {
	key := strings.Repeat("ab", 32)
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM stay_meta"):
			return `"` + key + `"`, nil
		case strings.Contains(c.sql, "FROM stay_bookings b"):
			if row, ok := rows[c.args[0].(string)]; ok {
				return row, nil
			}
			return `null`, nil
		}
		return "null", nil
	}
	return h, key
}

func TestBookingByTokenTamperAndOtherBooking(t *testing.T) {
	secretA, secretB := strings.Repeat("1", 32), strings.Repeat("2", 32)
	h, _ := bookingTokenHost(t, map[string]string{
		secretA: `{"id":1,"code":"AB-2345","secret":"` + secretA + `","status":"held","check_in":"2027-05-10","cancel_deadline":"2027-04-26","hold_live":true,"hold_until":"2027-05-01T10:00:00Z","quote":{"total":100}}`,
		secretB: `{"id":2,"code":"AB-9999","secret":"` + secretB + `","status":"confirmed"}`,
	})
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	tokA := signCode(key, kindBooking, secretA)
	v, ok := bookingByToken(tokA, kindBooking)
	if !ok || v.ID != 1 || v.Code != "AB-2345" || !v.HoldLive || v.CancelDeadline != "2027-04-26" || v.Quote.Total != 100 {
		t.Fatalf("v = %+v ok %v", v, ok)
	}
	if r := v.refund(); r.CheckIn != "2027-05-10" || r.CancelDeadline != "2027-04-26" {
		t.Errorf("refund input = %+v", r)
	}
	// B's secret signed for B finds B, never A.
	if v, ok := bookingByToken(signCode(key, kindBooking, secretB), kindBooking); !ok || v.ID != 2 {
		t.Errorf("B = %+v %v", v, ok)
	}
	mac := tokA[strings.IndexByte(tokA, '.')+1:]
	for name, tok := range map[string]string{
		"A's code with B's signature": secretA + "." + signCode(key, kindBooking, secretB)[33:],
		"tampered signature":          secretA + "." + strings.Repeat("0", 32),
		"swapped halves":              mac + "." + secretA,
		"wrong kind":                  signCode(key, kindICS, secretA),
		"unknown secret":              signCode(key, kindBooking, strings.Repeat("3", 32)),
		"garbage":                     "nope",
		"empty":                       "",
	} {
		if v, ok := bookingByToken(tok, kindBooking); ok || v != nil {
			t.Errorf("%s: found %+v", name, v)
		}
	}
	// A bad signature never reaches the bookings table.
	before := len(h.dbCalls())
	bookingByToken(secretA+"."+strings.Repeat("0", 32), kindBooking)
	for _, c := range h.dbCalls()[before:] {
		if strings.Contains(c.sql, "FROM stay_bookings") {
			t.Error("a bad token queried the bookings")
		}
	}
	// A host error is the same answer as a missing booking.
	h.answer = func(call) (string, error) { return "", errors.New("down") }
	if v, ok := bookingByToken(tokA, kindBooking); ok || v != nil {
		t.Error("host error must read as not found")
	}
}

func TestBookingStatementsAreGuarded(t *testing.T) {
	h := newFakeHost(t)
	if _, err := saveGuest(5, guestIn{Name: "Ada", Email: "ada@example.com", Phone: "1", Arrival: "15:00", OptIn: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := setBookingHold(5, 8, 12); err != nil {
		t.Fatal(err)
	}
	if err := enqueueMail("confirm", 5, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := bookingByPayRef("cs_test_1", "sbabc"); err != nil {
		t.Logf("pay ref on a fake host: %v", err)
	}
	calls := h.dbCalls()
	if !strings.Contains(calls[0].sql, "status = 'held'") || !strings.Contains(calls[0].sql, "terms_accepted_at = now()") {
		t.Errorf("saveGuest SQL: %s", calls[0].sql)
	}
	if !strings.Contains(calls[1].sql, "status IN ('held', 'attention')") {
		t.Errorf("setBookingHold SQL: %s", calls[1].sql)
	}
	if !strings.Contains(calls[2].sql, "WHERE NOT EXISTS (SELECT 1 FROM stay_mail_queue") {
		t.Errorf("enqueueMail SQL: %s", calls[2].sql)
	}
	if last := calls[len(calls)-1]; !strings.Contains(last.sql, "p.session_id = $1") || !strings.Contains(last.sql, "b.pay_code = $2") {
		t.Errorf("pay ref SQL: %s", last.sql)
	}
	for _, c := range calls {
		assertGuardWords(t, c.sql)
	}
}

func TestFailBookingRejectsOtherStatus(t *testing.T) {
	newFakeHost(t)
	if _, err := failBooking(5, "confirmed"); err == nil {
		t.Error("only failed and expired are accepted")
	}
}

// ---- real Postgres ----

// pgBooking holds a room and creates a held booking for the fixture's room
// type. cap-limited extras are passed in.
func pgBooking(t *testing.T, e *pgEnvT, rt string, plan int64, in, out string, extras []extra) (id int64, secret string, full bool) {
	t.Helper()
	q := stayQuery{CheckIn: in, CheckOut: out, Adults: 2}
	quote, err := quoteStay(q, rt, plan) // before the hold: a held last unit is not offered
	if err != nil || !quote.OK {
		t.Fatalf("quote: %+v %v", quote, err)
	}
	r, err := holdRoom(q, rt, plan)
	if err != nil || r.Status != "held" {
		t.Fatalf("hold: %+v %v", r, err)
	}
	lines, _ := priceExtras(extras, q)
	quote = withExtras(quote, lines, defaultSettings())
	id, _, secret, full, err = createBooking(bookingIn{Source: "direct", Q: q, RoomTypeID: rt,
		Plan: ratePlan{ID: plan, Code: "std", Name: "Standard", PayMode: "full"}, HoldID: r.HoldID, UnitID: r.UnitID,
		Extras: extras, Quote: quote, Pay: planPayment(quote, ratePlan{PayMode: "full"}, false)})
	if err != nil {
		t.Fatal(err)
	}
	if full {
		_ = releaseRoomHold(r.HoldID)
	}
	return id, secret, full
}

func TestPGBookingConfirmLifecycle(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 2)
	id, secret, full := pgBooking(t, e, rt, plan, "2027-06-01", "2027-06-04", nil)
	if full || id == 0 {
		t.Fatalf("id %d full %v", id, full)
	}
	key, err := hmacSecret()
	if err != nil {
		t.Fatal(err)
	}
	v, ok := bookingByToken(signCode(key, kindBooking, secret), kindBooking)
	if !ok || v.Status != "held" || !v.HoldLive || v.HoldUntil == "" || v.GuestName != "" || v.TotalCents != 30000 ||
		v.PayNowCents != 30000 || v.Quote.Total != 30000 || v.CancelDeadline != "" || v.CheckIn != "2027-06-01" {
		t.Fatalf("held view = %+v ok %v", v, ok)
	}
	// saveGuest only while held.
	if ok, err := saveGuest(id, guestIn{Name: "Ada", Email: "ada@example.com", Phone: "1", Arrival: "15:00", OptIn: true}); err != nil || !ok {
		t.Fatalf("saveGuest: %v %v", ok, err)
	}
	// A wrong amount flags attention and keeps the hold.
	if got, err := confirmBooking(id, 100, "EUR"); err != nil || got != outMismatch {
		t.Fatalf("mismatch: %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_bookings WHERE id = $1 AND status = 'attention' AND problem = 'amount_mismatch'`, id); n != 1 {
		t.Fatalf("booking not flagged")
	}
	if ok, _ := saveGuest(id, guestIn{Name: "Eve"}); ok {
		t.Error("saveGuest changed a booking that is not held")
	}
	// Back to held (the way the late-payment path does) and confirm.
	seed(t, e, `UPDATE stay_bookings SET status = 'held', problem = '' WHERE id = $1`, id)
	if got, err := confirmBooking(id, 30000, "USD"); err != nil || got != outMismatch {
		t.Fatalf("currency: %q %v", got, err)
	}
	seed(t, e, `UPDATE stay_bookings SET status = 'held', problem = '' WHERE id = $1`, id)
	if got, err := confirmBooking(id, 30000, "EUR"); err != nil || got != outConfirmed {
		t.Fatalf("confirm: %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_nights WHERE booking_id = $1 AND hold_id IS NOT NULL`, id); n != 3 {
		t.Errorf("%d nights carry the booking id", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_holds`); n != 0 {
		t.Errorf("%d hold rows left", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_bookings WHERE id = $1 AND status = 'confirmed' AND paid_cents = 30000 AND confirmed_at IS NOT NULL`, id); n != 1 {
		t.Error("booking is not confirmed with its payment")
	}
	// Once only.
	if got, err := confirmBooking(id, 30000, "EUR"); err != nil || got != outDuplicate {
		t.Errorf("duplicate: %q %v", got, err)
	}
	// The confirmed nights are live: the room cannot be held again for them.
	rooms, err := availRooms(stayQuery{CheckIn: "2027-06-02", CheckOut: "2027-06-03", Adults: 2}, nil)
	if err != nil || len(rooms) != 1 || !rooms[0].Available || rooms[0].UnitsLeft != 1 {
		t.Errorf("rooms = %+v %v", rooms, err)
	}
	// Not held any more: the guarded statements refuse.
	if ok, _ := setBookingHold(id, 99, 1); ok {
		t.Error("setBookingHold changed a confirmed booking")
	}
	if ok, err := failBooking(id, "failed"); ok || err != nil {
		t.Errorf("failBooking on a confirmed booking: %v %v", ok, err)
	}
}

func TestPGConfirmLapsedHold(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 1)
	id, _, _ := pgBooking(t, e, rt, plan, "2027-06-01", "2027-06-03", nil)
	seed(t, e, `UPDATE stay_holds SET expires_at = now() - interval '1 minute'`)
	if got, err := confirmBooking(id, 20000, "EUR"); err != nil || got != outLapsed {
		t.Fatalf("lapsed hold: %q %v", got, err)
	}
	// A hold row the expiry already deleted reads as lapsed too.
	seed(t, e, `DELETE FROM stay_holds`)
	if got, err := confirmBooking(id, 20000, "EUR"); err != nil || got != outLapsed {
		t.Fatalf("deleted hold: %q %v", got, err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_bookings WHERE id = $1 AND status = 'held'`, id); n != 1 {
		t.Error("a lapsed confirm must leave the booking alone")
	}
	key, _ := hmacSecret()
	var secret string
	if err := dbJSON(`SELECT to_jsonb(secret) FROM stay_bookings WHERE id = $1`, &secret, id); err != nil {
		t.Fatal(err)
	}
	if v, ok := bookingByToken(signCode(key, kindBooking, secret), kindBooking); !ok || v.HoldLive {
		t.Errorf("view of a booking without a hold row: %+v %v", v, ok)
	}
}

func TestPGFailBookingReleasesHold(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 1)
	id, _, _ := pgBooking(t, e, rt, plan, "2027-06-01", "2027-06-03", nil)
	if ok, err := failBooking(id, "expired"); !ok || err != nil {
		t.Fatalf("failBooking = %v %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_nights`) + count(t, e, `SELECT count(*) FROM stay_holds`); n != 0 {
		t.Errorf("%d nights and holds left", n)
	}
	if ok, _ := failBooking(id, "expired"); ok {
		t.Error("a second failBooking must change nothing")
	}
}

func TestPGSetBookingHoldAndPayRef(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 1)
	id, _, _ := pgBooking(t, e, rt, plan, "2027-06-01", "2027-06-03", nil)
	if ok, err := setBookingHold(id, 77, 88); !ok || err != nil {
		t.Fatalf("setBookingHold = %v %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_bookings WHERE id = $1 AND hold_id = 77 AND unit_id = 88`, id); n != 1 {
		t.Error("hold not changed")
	}
	var payCode string
	if err := dbJSON(`SELECT to_jsonb(pay_code) FROM stay_bookings WHERE id = $1`, &payCode, id); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `INSERT INTO stay_payments (booking_id, session_id, amount_cents, currency) VALUES ($1, 'cs_test_abc', 20000, 'EUR')`, id)
	if v, err := bookingByPayRef("cs_test_abc", payCode); err != nil || v == nil || v.ID != id {
		t.Errorf("by pay ref = %+v %v", v, err)
	}
	for name, args := range map[string][2]string{"other session": {"cs_test_zzz", payCode}, "other pay code": {"cs_test_abc", "sbother"}} {
		if v, err := bookingByPayRef(args[0], args[1]); err != nil || v != nil {
			t.Errorf("%s: %+v %v", name, v, err)
		}
	}
}

func TestPGEnqueueMailNoDuplicatePending(t *testing.T) {
	e := openPG(t)
	for range 3 {
		if err := enqueueMail("confirm", 5, `{"a":1}`); err != nil {
			t.Fatal(err)
		}
	}
	if err := enqueueMail("cancel", 5, ""); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_mail_queue`); n != 2 {
		t.Errorf("%d queue rows, want one per (kind, ref)", n)
	}
}

func pgExtra(t *testing.T, e *pgEnvT, code string, capPerNight any) extra {
	t.Helper()
	seed(t, e, `INSERT INTO stay_extras (code, name, price_cents, unit, cap_per_night) VALUES ($1, $1, 1800, 'night', $2)`, code, capPerNight)
	id := count(t, e, `SELECT id FROM stay_extras WHERE code = $1`, code)
	var c *int
	if n, ok := capPerNight.(int); ok {
		c = &n
	}
	return extra{ID: id, Code: code, Name: code, Unit: "night", PriceCents: 1800, CapPerNight: c}
}

func TestPGCreateBookingExtraCap(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 3)
	parking := pgExtra(t, e, "parking", 1)
	free := pgExtra(t, e, "late-checkout", nil)

	id, _, full := pgBooking(t, e, rt, plan, "2027-06-01", "2027-06-04", []extra{parking, free})
	if full || id == 0 {
		t.Fatalf("first booking: %d %v", id, full)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_booking_extras WHERE booking_id = $1 AND total_cents IN (5400)`, id); n != 2 {
		t.Errorf("%d extra rows priced 3 nights x 1800", n)
	}
	// Another stay on one shared night finds the parking taken.
	if _, _, full := pgBooking(t, e, rt, plan, "2027-06-03", "2027-06-05", []extra{parking}); !full {
		t.Error("the capped extra sold out but the booking went through")
	}
	// A stay that avoids the night is fine, and an uncapped extra never blocks.
	if _, _, full := pgBooking(t, e, rt, plan, "2027-06-04", "2027-06-06", []extra{parking}); full {
		t.Error("a free night was refused")
	}
	if _, _, full := pgBooking(t, e, rt, plan, "2027-06-01", "2027-06-04", []extra{free}); full {
		t.Error("an uncapped extra was refused")
	}
	// An unknown or inactive extra is refused like a sold-out one.
	if _, _, full := pgBooking(t, e, rt, plan, "2027-07-01", "2027-07-03", []extra{{ID: 9999, Name: "Ghost", Unit: "stay", PriceCents: 1}}); !full {
		t.Error("an extra that does not exist was accepted")
	}
}

// The recount withdraws a booking that is over a cap and keeps one that is not.
func TestPGWithdrawOverCap(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 3)
	parking := pgExtra(t, e, "parking", 1)
	a, _, _ := pgBooking(t, e, rt, plan, "2027-06-01", "2027-06-04", []extra{parking})
	// Two bookings that both passed the gate on stale snapshots: b shares a night.
	b, _, _ := pgBooking(t, e, rt, plan, "2027-06-10", "2027-06-12", nil)
	seed(t, e, `UPDATE stay_bookings SET check_in = '2027-06-03', check_out = '2027-06-05' WHERE id = $1`, b)
	seed(t, e, `INSERT INTO stay_booking_extras (booking_id, extra_id, qty, unit_cents, total_cents) VALUES ($1, $2, 1, 1800, 3600)`, b, parking.ID)

	var w struct {
		Withdrawn bool `json:"withdrawn"`
	}
	if err := dbJSON(withdrawOverCapSQL, &w, b); err != nil || !w.Withdrawn {
		t.Fatalf("withdraw b: %+v %v", w, err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_bookings WHERE id = $1 AND status = 'failed' AND problem = 'extras_full'`, b); n != 1 {
		t.Error("b is not failed")
	}
	if n := count(t, e, `SELECT count(*) FROM stay_booking_extras WHERE booking_id = $1`, b); n != 0 {
		t.Error("b keeps its extras")
	}
	// With b gone, a is within the cap.
	if err := dbJSON(withdrawOverCapSQL, &w, a); err != nil || w.Withdrawn {
		t.Errorf("withdraw a: %+v %v", w, err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_bookings WHERE id = $1 AND status = 'held'`, a); n != 1 {
		t.Error("a was touched")
	}
}

// Concurrent holds for the last unit of an extra: never more than the cap.
func TestPGExtraCapRace(t *testing.T) {
	e := openPG(t)
	rt, plan := pgFixture(t, e, 12)
	parking := pgExtra(t, e, "parking", 1)
	const racers = 12
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	start := make(chan struct{})
	for range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			q := stayQuery{CheckIn: "2027-06-01", CheckOut: "2027-06-04", Adults: 2}
			quote, _ := quoteStay(q, rt, plan)
			r, err := holdRoom(q, rt, plan)
			if err != nil || r.Status != "held" {
				return
			}
			_, _, _, full, err := createBooking(bookingIn{Source: "direct", Q: q, RoomTypeID: rt,
				Plan: ratePlan{ID: plan, Code: "std", Name: "Standard", PayMode: "full"}, HoldID: r.HoldID, UnitID: r.UnitID,
				Extras: []extra{parking}, Quote: quote, Pay: planPayment(quote, ratePlan{PayMode: "full"}, false)})
			if err == nil && !full {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	close(start)
	wg.Wait()
	held := count(t, e, `SELECT count(*) FROM stay_booking_extras be JOIN stay_bookings b ON b.id = be.booking_id WHERE b.status = 'held'`)
	if held > 1 || int64(ok) != held {
		t.Errorf("%d bookings went through, %d hold the extra, cap 1", ok, held)
	}
}
