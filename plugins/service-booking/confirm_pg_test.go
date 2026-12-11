package main

import (
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"testing"
)

const ownerMail = "desk@salon.example.test"

// lapse ends every hold and the cells it keeps, a minute ago.
func lapse(t *testing.T, e *pgEnvT) {
	t.Helper()
	seed(t, e, `UPDATE sbk_holds SET expires_at = now() - interval '1 minute'`)
	seed(t, e, `UPDATE sbk_cells SET expires_at = now() - interval '1 minute' WHERE hold_id IS NOT NULL AND booking_id IS NULL`)
}

// heldBooking holds the slot and saves the details without confirming, and
// returns the booking id.
func heldBooking(t *testing.T, e *pgEnvT, services []string, staff, start string, n int) int64 {
	t.Helper()
	u := postHold(t, holdForm(services, staff, "2027-01-15", start, raceFormToken(t)))
	if u.Path != pathDetails {
		t.Fatalf("hold %d = %s", n, u)
	}
	key, _ := hmacSecret()
	secret, ok := verifyToken(key, kindHold, u.Query().Get("t"))
	if !ok {
		t.Fatalf("hold %d: bad token", n)
	}
	lk, err := lookupHold(secret)
	if err != nil || lk.Hold == nil {
		t.Fatalf("lookup %d: %+v %v", n, lk, err)
	}
	ref, _ := newBookingRef()
	g := guestIn{Name: "Guest " + strconv.Itoa(n), Email: "guest" + strconv.Itoa(n) + "@example.test"}
	out, err := saveDetails(lk.Hold.ID, ref, secret, "SB-UNUSED1", g, "EUR", payPlan{Mode: "none"})
	if err != nil || out.ID == nil || out.Repeat {
		t.Fatalf("details %d: %+v %v", n, out, err)
	}
	return *out.ID
}

// TestPGConfirmRace50: fifty clients each hold the same time one after the
// other, every hold lapsing before the next, and their fifty held bookings
// are confirmed at once. One wins the time; the other forty-nine lose the
// race cleanly and stay held, with one confirmation mail queued.
func TestPGConfirmRace50(t *testing.T) {
	e := holdSalon(t)
	const clients = 50
	ids := make([]int64, clients)
	for i := range ids {
		ids[i] = heldBooking(t, e, []string{"cut"}, "1", holdSlot, i)
		lapse(t, e)
	}
	type result struct {
		out string
		err error
	}
	results := make([]result, clients)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			out, err := confirmBooking(ids[i], ownerMail)
			results[i] = result{out, err}
		}()
	}
	close(start)
	wg.Wait()
	confirmed, lost := 0, 0
	var winner int64
	for i, r := range results {
		switch {
		case r.err == nil && r.out == outConfirmed:
			confirmed++
			winner = ids[i]
		case isLostRace(r.err):
			lost++
		default:
			t.Errorf("confirm %d = %q, %v", i, r.out, r.err)
		}
	}
	t.Logf("%d confirmed, %d taken among %d confirms", confirmed, lost, clients)
	if confirmed != 1 || lost != clients-1 {
		t.Fatalf("%d confirmed and %d taken, want 1 and %d", confirmed, lost, clients-1)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE status = 'confirmed'`); n != 1 {
		t.Errorf("%d confirmed bookings, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE status = 'held' AND cells_wanted = 0 AND cells_taken = 0`); n != clients-1 {
		t.Errorf("%d untouched held bookings, want %d", n, clients-1)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells`); n != 24 {
		t.Errorf("%d cells, want 24 (an hour of Priya and of Room 1)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id = $1 AND hold_id IS NULL AND expires_at IS NULL`, winner); n != 24 {
		t.Errorf("%d cells carry the winner, want 24", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND cells_wanted = 24 AND cells_taken = 24`, winner); n != 1 {
		t.Error("the winner's counts are not 24 and 24")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'confirmation' AND ref = $1::text`, strconv.FormatInt(winner, 10)); n != 1 {
		t.Errorf("%d confirmation rows, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue`); n != 2 {
		t.Errorf("%d mail rows, want 2 (confirmation and owner notice)", n)
	}
}

// TestPGConfirmSame50: fifty posts of one booking confirm it once; the rest
// find it confirmed.
func TestPGConfirmSame50(t *testing.T) {
	e := holdSalon(t)
	id := heldBooking(t, e, []string{"cut"}, "1", holdSlot, 1)
	const posts = 50
	outs := make([]string, posts)
	errs := make([]error, posts)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range outs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			outs[i], errs[i] = confirmBooking(id, ownerMail)
		}()
	}
	close(start)
	wg.Wait()
	confirmed, dup := 0, 0
	for i := range outs {
		switch {
		case errs[i] != nil:
			t.Errorf("confirm %d: %v", i, errs[i])
		case outs[i] == outConfirmed:
			confirmed++
		case outs[i] == outDuplicate:
			dup++
		default:
			t.Errorf("confirm %d = %q", i, outs[i])
		}
	}
	t.Logf("%d confirmed, %d duplicate among %d confirms", confirmed, dup, posts)
	if confirmed != 1 || dup != posts-1 {
		t.Fatalf("%d confirmed and %d duplicate, want 1 and %d", confirmed, dup, posts-1)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'confirmation'`); n != 1 {
		t.Errorf("%d confirmation rows, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds`); n != 0 {
		t.Errorf("%d holds left, want 0", n)
	}
}

func TestPGConfirmAfterLapse(t *testing.T) {
	e := holdSalon(t)
	id := heldBooking(t, e, []string{"cut"}, "1", holdSlot, 1)
	lapse(t, e)
	if out, err := confirmBooking(id, ""); err != nil || out != outConfirmed {
		t.Fatalf("confirm after the hold lapsed = %q, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue`); n != 1 {
		t.Errorf("%d mail rows without an owner address, want 1", n)
	}
	// Another client took the time of a lapsed hold: nothing is half done.
	e2 := holdSalon(t)
	id = heldBooking(t, e2, []string{"cut"}, "1", holdSlot, 2)
	lapse(t, e2)
	other := heldBooking(t, e2, []string{"cut"}, "1", holdSlot, 3) // takes over the lapsed cells
	if out, err := confirmBooking(id, ""); !isLostRace(err) {
		t.Fatalf("confirm over a live hold of another = %q, %v, want a lost race", out, err)
	}
	if n := count(t, e2, `SELECT count(*) FROM sbk_bookings WHERE status = 'held' AND cells_taken = 0`); n != 2 {
		t.Error("a refused confirm changed a booking")
	}
	if out, err := confirmBooking(other, ""); err != nil || out != outConfirmed {
		t.Errorf("the holder's own confirm = %q, %v", out, err)
	}
	if out, _ := confirmBooking(999, ""); out != outGone {
		t.Errorf("an unknown booking = %q, want gone", out)
	}
}

func detailsForm(token string, extra url.Values) url.Values {
	v := url.Values{"t": {token}, "name": {"Ana Lopez"}, "email": {"Ana@Example.test"}, "phone": {"+44 7700 900000"}, "policy": {"1"}}
	for k, vs := range extra {
		v[k] = vs
	}
	return v
}

func postDetails(t *testing.T, v url.Values) *url.URL {
	t.Helper()
	res, err := serve(formPost(routeDetails, routeDetails, v))
	if err != nil || res.Status != http.StatusSeeOther {
		t.Fatalf("details route: %d %q %v", res.Status, res.Body, err)
	}
	u, err := url.Parse(res.Headers["Location"])
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestPGDetailsFlow(t *testing.T) {
	e := holdSalon(t)
	e.settings = `{"contact_email":"` + ownerMail + `"}`
	seed(t, e, `UPDATE sbk_services SET price_from_cents = 4500 WHERE service_id = 'cut'`)
	hold := postHold(t, holdForm([]string{"cut"}, "", "2027-01-15", holdSlot, raceFormToken(t)))
	tok := hold.Query().Get("t")

	bad := postDetails(t, detailsForm(tok, url.Values{"policy": {""}}))
	if bad.Path != pathDetails || bad.Query().Get("step") != stepFix || bad.Query().Get("t") != tok {
		t.Fatalf("no policy = %s", bad)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings`); n != 0 {
		t.Error("a refused post wrote a booking")
	}
	for name, v := range map[string]url.Values{
		"no email": {"email": {""}}, "bad email": {"email": {"x"}}, "no name": {"name": {" "}},
		"long phone": {"phone": {"1234567890123456789012345678901234567890123"}},
	} {
		if u := postDetails(t, detailsForm(tok, v)); u.Query().Get("step") != stepFix {
			t.Errorf("%s = %s", name, u)
		}
	}

	done := postDetails(t, detailsForm(tok, url.Values{"optin": {"1"}}))
	key, _ := hmacSecret()
	secret, ok := verifyToken(key, kindBooking, done.Query().Get("t"))
	if done.Path != pathConfirmed || !ok {
		t.Fatalf("details = %s", done)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE status = 'confirmed' AND source = 'online' AND secret = $1
      AND payment_mode = 'none' AND cells_wanted = 24 AND cells_taken = 24 AND total_cents = 4500 AND policy_accepted_at IS NOT NULL
      AND hold_id IS NOT NULL AND staff_id = 2`, secret); n != 1 {
		t.Error("the booking row is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_booking_items WHERE kind = 'service' AND service_id = 'cut' AND resource_id = 1 AND position = 1`); n != 1 {
		t.Error("the item row is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_clients WHERE lower(email) = 'ana@example.test' AND marketing_opt_in AND name = 'Ana Lopez'`); n != 1 {
		t.Error("the client row is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE (kind = 'confirmation' AND to_email = 'Ana@Example.test')
      OR (kind = 'owner_notice' AND to_email = $1 AND ref LIKE '%:new')`, ownerMail); n != 2 {
		t.Errorf("%d queued mails, want the confirmation and the owner notice", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds`); n != 0 {
		t.Error("the hold is still there")
	}
	// A second post (a double click) lands on the confirmed page again.
	if again := postDetails(t, detailsForm(tok, nil)); again.Path != pathConfirmed || again.Query().Get("t") != done.Query().Get("t") {
		t.Errorf("repeated post = %s", again)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings`) + count(t, e, `SELECT count(*) FROM sbk_clients`); n != 2 {
		t.Errorf("a repeated post wrote more rows (%d)", n)
	}
	// A returning client keeps the stored name; the opt-in stays on.
	hold2 := postHold(t, holdForm([]string{"cut"}, "1", "2027-01-15", "2027-01-15T14:00:00Z", raceFormToken(t)))
	if u := postDetails(t, detailsForm(hold2.Query().Get("t"), url.Values{"name": {"Someone Else"}, "email": {"ana@example.test"}})); u.Path != pathConfirmed {
		t.Fatalf("second booking = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_clients WHERE name = 'Ana Lopez' AND marketing_opt_in`); n != 1 {
		t.Error("the returning client was not matched by email")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_clients`); n != 1 {
		t.Error("a returning client got a second row")
	}
	// Tokens: another kind and a tampered token open nothing.
	for _, tk := range []string{done.Query().Get("t"), tamper(tok), "", "nonsense"} {
		if u := postDetails(t, detailsForm(tk, nil)); u.Path != pathSlots || u.Query().Get("step") != stepGone {
			t.Errorf("token %.12q = %s", tk, u)
		}
	}
}

func TestPGDetailsWithTest(t *testing.T) {
	e := prereqSalon(t)
	testStart := "2027-01-12T09:00:00Z"
	hold := func(start string) string {
		return postHold(t, holdForm([]string{"colour"}, "1", "2027-01-15", start, raceFormToken(t))).Query().Get("t")
	}
	tok := hold(holdSlot)

	// No record and no time picked: back to the test step, nothing written.
	if u := postDetails(t, detailsForm(tok, nil)); u.Path != pathDetails || u.Query().Get("step") != stepTest {
		t.Fatalf("no test time = %s", u)
	}
	// A time that ends after the deadline, or off the grid, is refused.
	for _, bad := range []string{"2027-01-14T09:00:00Z", "2027-01-12T09:07:00Z", "nonsense"} {
		if u := postDetails(t, detailsForm(tok, url.Values{"test_start": {bad}})); u.Query().Get("step") != stepTest {
			t.Errorf("test_start %q = %s", bad, u)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings`); n != 0 {
		t.Fatal("a refused post wrote a booking")
	}
	done := postDetails(t, detailsForm(tok, url.Values{"test_start": {testStart}}))
	if done.Path != pathConfirmed {
		t.Fatalf("with a test time = %s", done)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings`); n != 2 {
		t.Errorf("%d bookings, want treatment and test", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings t JOIN sbk_bookings b ON b.id = t.parent_booking_id
      WHERE t.status = 'confirmed' AND b.status = 'confirmed' AND t.starts_at = $1::timestamptz AND t.cells_wanted = 6 AND t.cells_taken = 6
        AND t.secret IS NULL AND b.secret IS NOT NULL`, testStart); n != 1 {
		t.Error("the test booking is not its own confirmed row under the treatment")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_booking_items i JOIN sbk_bookings t ON t.id = i.booking_id
      WHERE t.parent_booking_id IS NOT NULL AND i.kind = 'test' AND i.service_id = 'patch'`); n != 1 {
		t.Error("the test item is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_booking_items i WHERE i.kind = 'service' AND i.service_id = 'colour' AND i.position = 1`); n != 1 {
		t.Error("the treatment item is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'confirmation'`); n != 1 {
		t.Error("the test booking got its own confirmation")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE booking_id IS NOT NULL AND hold_id IS NULL`); n != 21+6 {
		t.Errorf("%d booking cells, want 27", n)
	}

	// A valid record skips the test even when a time was picked.
	seed(t, e, `INSERT INTO sbk_clients (name, email) VALUES ('Bo', 'bo@example.test')`)
	seed(t, e, `INSERT INTO sbk_test_records (client_id, service_id, tested_on, result) VALUES
      ((SELECT id FROM sbk_clients WHERE email = 'bo@example.test'), 'patch', '2026-12-01', 'pass')`)
	tok2 := hold("2027-01-15T14:00:00Z")
	if u := postDetails(t, detailsForm(tok2, url.Values{"email": {"bo@example.test"}, "test_start": {"2027-01-12T11:00:00Z"}})); u.Path != pathConfirmed {
		t.Fatalf("with a record = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings`); n != 3 {
		t.Errorf("%d bookings, want 3 (no test for a valid record)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_cells WHERE cell_start = '2027-01-12T11:00:00Z'`); n != 0 {
		t.Error("a test time was held for a client with a record")
	}
	// A test time taken by another client: the hold stays and the client picks again.
	tok3 := hold("2027-01-16T10:00:00Z")
	seed(t, e, `INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, block_id) VALUES ('staff', 1, '2027-01-12T13:00:00Z', 1), ('staff', 2, '2027-01-12T13:00:00Z', 1)`)
	if u := postDetails(t, detailsForm(tok3, url.Values{"email": {"cy@example.test"}, "test_start": {"2027-01-12T13:00:00Z"}})); u.Path != pathDetails || u.Query().Get("step") != stepTest {
		t.Errorf("a taken test time = %s", u)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_holds WHERE jsonb_array_length(items) = 1`); n != 1 {
		t.Error("a taken test time changed the hold")
	}
}

func TestPGExpireHeld(t *testing.T) {
	e := prereqSalon(t)
	live := heldBooking(t, e, []string{"cut"}, "1", holdSlot, 1)
	gone := heldBooking(t, e, []string{"cut"}, "2", "2027-01-15T12:00:00Z", 2)
	// A treatment with a held test on a lapsed hold.
	withTest := heldBooking(t, e, []string{"colour"}, "1", "2027-01-16T10:00:00Z", 3)
	seed(t, e, `INSERT INTO sbk_bookings (id, ref, parent_booking_id, status, starts_at, ends_at, source) VALUES (500, 'SB-TESTAAA', $1, 'held', now(), now() + interval '1 hour', 'online')`, withTest)
	seed(t, e, `INSERT INTO sbk_bookings (id, ref, status, starts_at, ends_at, source) VALUES (501, 'SB-PHONEAA', 'held', now(), now() + interval '1 hour', 'phone')`)
	seed(t, e, `UPDATE sbk_holds SET expires_at = now() - interval '1 minute' WHERE id IN (SELECT hold_id FROM sbk_bookings WHERE id IN ($1, $2))`, gone, withTest)
	if err := expireHeld(func() bool { return false }); err != nil {
		t.Fatal(err)
	}
	status := func(id int64) string {
		var s string
		var out struct {
			S string `json:"s"`
		}
		if err := dbJSON(`SELECT jsonb_build_object('s', status) FROM sbk_bookings WHERE id = $1`, &out, id); err != nil {
			t.Fatal(err)
		}
		s = out.S
		return s
	}
	for id, want := range map[int64]string{live: "held", gone: "expired", withTest: "expired", 500: "expired", 501: "held"} {
		if got := status(id); got != want {
			t.Errorf("booking %d = %s, want %s", id, got, want)
		}
	}
	// Run again: nothing new, and a confirmed booking is never touched.
	if _, err := confirmBooking(live, ""); err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE sbk_holds SET expires_at = now() - interval '1 minute'`)
	if err := expireHeld(func() bool { return false }); err != nil || status(live) != "confirmed" {
		t.Errorf("a confirmed booking was touched: %s, %v", status(live), err)
	}
	assertGuardWords(t, expireHeldSQL)
	assertGuardWords(t, confirmSQL)
	assertGuardWords(t, detailsSQL)
	assertGuardWords(t, lookupHoldSQL)
}

// TestPGDetailsKeepsStoredClient: a booking made with the email of a stored
// client is greeted with the name typed on it, and the form changes nothing
// on the stored client (the email is not verified).
func TestPGDetailsKeepsStoredClient(t *testing.T) {
	e := holdSalon(t)
	seed(t, e, `INSERT INTO sbk_clients (name, email, phone, marketing_opt_in) VALUES ('Hannah Stored', 'hannah@example.test', '+44 1', false)`)
	hold := postHold(t, holdForm([]string{"cut"}, "", "2027-01-15", holdSlot, raceFormToken(t)))
	done := postDetails(t, detailsForm(hold.Query().Get("t"), url.Values{
		"name": {"Mallory Typed"}, "email": {"Hannah@Example.test"}, "phone": {"+44 2"}, "optin": {"1"}}))
	key, _ := hmacSecret()
	b, ok, err := bookingByToken(key, kindBooking, done.Query().Get("t"))
	if err != nil || !ok {
		t.Fatalf("booking: %v %v", ok, err)
	}
	if b.ClientName != "Mallory Typed" {
		t.Errorf("greeted with %q, want the name typed on the booking", b.ClientName)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_clients WHERE name = 'Hannah Stored' AND phone = '+44 1' AND NOT marketing_opt_in`); n != 1 {
		t.Error("the form changed the stored client")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_clients`); n != 1 {
		t.Error("a second client row was made")
	}
}

// TestConfirmPaidRevivesExpired: a booking the cron expired while its payment
// was in flight is confirmed by confirmPaid when its time is still free;
// confirmBooking leaves it expired.
func TestConfirmPaidRevivesExpired(t *testing.T) {
	e := holdSalon(t)
	id := heldBooking(t, e, []string{"cut"}, "1", holdSlot, 1)
	lapse(t, e)
	seed(t, e, `UPDATE sbk_bookings SET status = 'expired'`)
	if out, err := confirmBooking(id, ownerMail); err != nil || out != outGone {
		t.Fatalf("confirmBooking of an expired booking = %q, %v", out, err)
	}
	out, err := confirmPaid(id, ownerMail)
	if err != nil || out != outConfirmed {
		t.Fatalf("confirmPaid = %q, %v", out, err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed' AND cells_wanted = 24 AND cells_taken = 24`, id); n != 1 {
		t.Error("the revived booking is not confirmed with its cells")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'confirmation'`); n != 1 {
		t.Errorf("%d confirmation mails, want 1", n)
	}
	if out, err := confirmPaid(id, ownerMail); err != nil || out != outDuplicate {
		t.Errorf("second confirmPaid = %q, %v", out, err)
	}
}

// TestConfirmPaidLostRace: the time was taken after the booking expired, so
// the revive loses the race and the booking stays expired.
func TestConfirmPaidLostRace(t *testing.T) {
	e := holdSalon(t)
	first := heldBooking(t, e, []string{"cut"}, "1", holdSlot, 1)
	lapse(t, e)
	seed(t, e, `UPDATE sbk_bookings SET status = 'expired'`)
	second := heldBooking(t, e, []string{"cut"}, "1", holdSlot, 2)
	lapse(t, e)
	if out, err := confirmBooking(second, ownerMail); err != nil || out != outConfirmed {
		t.Fatalf("second client = %q, %v", out, err)
	}
	if _, err := confirmPaid(first, ownerMail); !isLostRace(err) {
		t.Fatalf("confirmPaid on a taken time: %v, want a lost race", err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'expired'`, first); n != 1 {
		t.Error("the loser changed state")
	}
}

// A cancelled booking is never revived.
func TestConfirmPaidKeepsCancelledCancelled(t *testing.T) {
	e := holdSalon(t)
	id := heldBooking(t, e, []string{"cut"}, "1", holdSlot, 1)
	seed(t, e, `UPDATE sbk_bookings SET status = 'cancelled'`)
	if out, err := confirmPaid(id, ownerMail); err != nil || out != outGone {
		t.Errorf("confirmPaid of a cancelled booking = %q, %v", out, err)
	}
}
