package main

import (
	"strings"
	"testing"
	"time"
)

// TestPGCheckinRetention runs the retention statements against a real
// database: the guests and signature of a stay that ended 31 days ago are
// cleared, a stay that ends in the future is untouched, a second run changes
// nothing, and rows of a booking that is gone are deleted.
func TestPGCheckinRetention(t *testing.T) {
	e := openPG(t)
	old := now
	t.Cleanup(func() { now = old })
	now = func() time.Time { return time.Date(2027, 6, 10, 3, 0, 0, 0, time.UTC) }

	const booking = `INSERT INTO stay_bookings (id, code, secret, pay_code, status, room_type_id, check_in, check_out, adults)
VALUES ($1, $2, $3, $4, $5, 'double', $6::date, $7::date, 2)`
	seed(t, e, booking, 1, "OLD-0001", "00000000000000000000000000000001", "paycode-old-0001", "confirmed", "2027-04-27", "2027-05-10")
	seed(t, e, booking, 2, "NEW-0002", "00000000000000000000000000000002", "paycode-new-0002", "confirmed", "2027-06-20", "2027-06-23")
	seed(t, e, booking, 3, "EDG-0003", "00000000000000000000000000000003", "paycode-edg-0003", "confirmed", "2027-05-08", "2027-05-11")
	seed(t, e, `INSERT INTO stay_bookings (id, code, secret, pay_code, status, room_type_id, check_in, check_out, adults, cancelled_at)
VALUES (4, 'CAN-0004', '00000000000000000000000000000004', 'paycode-can-0004', 'cancelled', 'double', '2027-07-01', '2027-07-04', 2, '2027-04-01T10:00:00Z')`)
	for _, id := range []int{1, 2, 3, 4, 99} {
		seed(t, e, `INSERT INTO stay_checkin (booking_id, status, signed_name, signed_at) VALUES ($1, 'done', 'Marta Lindqvist', now())`, id)
		seed(t, e, `INSERT INTO stay_checkin_guests (booking_id, guest_no, first_name, surname, nationality, birth_date, fields_sealed, fields_masked, complete)
VALUES ($1, 1, 'Marta', 'Lindqvist', 'Sweden', '1988-03-04', 'fake-seal:abc', '{"document_no":"•••••4821"}', true)`, id)
	}

	run := func() {
		t.Helper()
		if err := checkinRetention(never); err != nil {
			t.Fatal(err)
		}
	}
	cleared := func(id int) bool {
		return count(t, e, `SELECT count(*) FROM stay_checkin_guests WHERE booking_id = $1 AND deleted_at IS NOT NULL AND fields_sealed = ''
AND first_name = '' AND surname = '' AND nationality = '' AND birth_date IS NULL AND fields_masked = '{}'::jsonb`, id) == 1 &&
			count(t, e, `SELECT count(*) FROM stay_checkin WHERE booking_id = $1 AND signed_name = '' AND signed_at IS NULL
AND id_deleted_at IS NOT NULL AND status = 'done'`, id) == 1
	}
	run()
	if !cleared(1) {
		t.Error("the stay that ended 31 days ago was not cleared")
	}
	if cleared(2) || count(t, e, `SELECT count(*) FROM stay_checkin_guests WHERE booking_id = 2 AND fields_sealed <> ''`) != 1 {
		t.Error("a future stay was touched")
	}
	if cleared(3) { // 2027-05-11 + 30 days = today: the data goes the day after
		t.Error("a stay that ended exactly 30 days ago was cleared a day early")
	}
	if !cleared(4) {
		t.Error("a booking cancelled long ago was not cleared")
	}
	if count(t, e, `SELECT count(*) FROM stay_checkin_guests WHERE booking_id = 99`) != 0 || count(t, e, `SELECT count(*) FROM stay_checkin WHERE booking_id = 99`) != 0 {
		t.Error("rows of a deleted booking stay")
	}
	before := count(t, e, `SELECT count(*) FROM stay_checkin_guests WHERE deleted_at IS NOT NULL`)
	run()
	if after := count(t, e, `SELECT count(*) FROM stay_checkin_guests WHERE deleted_at IS NOT NULL`); after != before {
		t.Errorf("a second run changed %d rows", after-before)
	}
	// One day later the edge stay goes too.
	now = func() time.Time { return time.Date(2027, 6, 11, 3, 0, 0, 0, time.UTC) }
	run()
	if !cleared(3) {
		t.Error("the stay was not cleared the day after the retention ended")
	}
}

// TestPGCheckinPrearrival runs the pre-arrival claim against a real database:
// one queue row per due booking, none on a second run, none for a cancelled or
// checked-in booking or one outside the window.
func TestPGCheckinPrearrival(t *testing.T) {
	e := openPG(t)
	// The pre-arrival step does nothing while the preset is off.
	e.settings = `{"hold_minutes":30,"checkin_preset":"basic","checkin_days_before":3}`
	old := now
	t.Cleanup(func() { now = old })
	now = func() time.Time { return time.Date(2027, 6, 10, 3, 0, 0, 0, time.UTC) }

	const booking = `INSERT INTO stay_bookings (id, code, secret, pay_code, status, room_type_id, check_in, check_out, adults)
VALUES ($1, $2, $3, $4, $5, 'double', $6::date, $7::date, 2)`
	seed(t, e, booking, 1, "DUE-0001", "00000000000000000000000000000001", "paycode-due-0001", "confirmed", "2027-06-12", "2027-06-15")
	seed(t, e, booking, 2, "DUE-0002", "00000000000000000000000000000002", "paycode-due-0002", "confirmed", "2027-06-13", "2027-06-15")
	seed(t, e, booking, 3, "CAN-0003", "00000000000000000000000000000003", "paycode-can-0003", "cancelled", "2027-06-12", "2027-06-15")
	seed(t, e, booking, 4, "FAR-0004", "00000000000000000000000000000004", "paycode-far-0004", "confirmed", "2027-06-14", "2027-06-16")
	seed(t, e, booking, 5, "DON-0005", "00000000000000000000000000000005", "paycode-don-0005", "confirmed", "2027-06-12", "2027-06-15")
	seed(t, e, `INSERT INTO stay_checkin (booking_id, status) VALUES (5, 'done')`)
	if err := queuePrearrival(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'checkin_invite'`); n != 2 {
		t.Errorf("%d invites queued, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_checkin WHERE prearrival_sent_at IS NOT NULL`); n != 2 {
		t.Errorf("%d bookings claimed, want 2", n)
	}
	if err := queuePrearrival(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'checkin_invite'`); n != 2 {
		t.Errorf("%d invites after a second run, want 2", n)
	}
	// The window moves: booking 4 is inside it two days later.
	now = func() time.Time { return time.Date(2027, 6, 12, 3, 0, 0, 0, time.UTC) }
	if err := queuePrearrival(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_mail_queue WHERE kind = 'checkin_invite' AND ref_id = 4`); n != 1 {
		t.Errorf("booking 4 queued %d times", n)
	}
}

// TestPGCheckinStore runs the store statements against a real database: the
// view by token, the arrival and guest upserts, keeping a stored blob, and the
// idempotent signature.
func TestPGCheckinStore(t *testing.T) {
	e := openPG(t)
	old := now
	t.Cleanup(func() { now = old })
	now = func() time.Time { return time.Date(2027, 6, 10, 12, 0, 0, 0, time.UTC) }
	const secret = "0123456789abcdef0123456789abcdef"
	seed(t, e, `INSERT INTO stay_bookings (id, code, secret, pay_code, status, room_type_id, check_in, check_out, adults, guest_name, arrival_time)
VALUES (7, 'CA-4K7Q', $1, 'paycode-0007', 'confirmed', 'double', '2027-06-12', '2027-06-15', 2, 'Marta Lindqvist', 'after 6pm')`, secret)
	tok, err := checkinToken(secret)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := checkinBySecretToken(tok)
	if !ok || v.BookingID != 7 || v.C.Status != ckNone || len(v.Guests) != 0 {
		t.Fatalf("view %+v ok %v", v, ok)
	}
	if _, ok := checkinBySecretToken(tok[:len(tok)-1] + "0"); ok && tok[len(tok)-1] != '0' {
		t.Error("a tampered token opened the booking")
	}
	if ok, err := saveArrival(7, "es", "18:00", "ABC 123", "quiet room"); !ok || err != nil {
		t.Fatalf("arrival %v %v", ok, err)
	}
	basic := guestBasic{"Marta", "Lindqvist", "Sweden", "1988-03-04"}
	if err := saveCheckinGuest(7, 1, basic, "fake-seal:abc", false, map[string]string{"document_no": "•••••4821"}, true); err != nil {
		t.Fatal(err)
	}
	if err := saveCheckinGuest(7, 1, guestBasic{"Marta", "Lindqvist", "Sweden", ""}, "", true, map[string]string{}, true); err != nil {
		t.Fatal(err)
	}
	v, _ = checkinBySecretToken(tok)
	g := v.guest(1)
	if v.C.Status != ckPartial || v.C.CarPlate != "ABC 123" || !g.HasSealed || g.Masked["document_no"] != "•••••4821" || g.BirthDate != "" || !g.Complete {
		t.Errorf("view after saves: %+v guest %+v", v.C, g)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_checkin_guests WHERE booking_id = 7 AND fields_sealed = 'fake-seal:abc'`); n != 1 {
		t.Error("keeping the blob lost it")
	}
	if ok, err := signCheckin(7, "Marta Lindqvist", now()); !ok || err != nil {
		t.Fatalf("sign %v %v", ok, err)
	}
	if ok, err := signCheckin(7, "Someone Else", now()); ok || err != nil {
		t.Errorf("second sign %v %v", ok, err)
	}
	if ok, _ := saveArrival(7, "es", "19:00", "", ""); ok {
		t.Error("the arrival step changed a checked-in booking")
	}
	st, err := checkinStatusFor([]int64{7, 8})
	if err != nil || st[7] != ckDone || st[8] != ckNone {
		t.Errorf("status %v %v", st, err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_checkin WHERE booking_id = 7 AND signed_name = 'Marta Lindqvist'`); n != 1 {
		t.Error("the second sign replaced the name")
	}
}

// TestPGCheckinDeskQueries runs the desk's card and list queries against a
// real database.
func TestPGCheckinDeskQueries(t *testing.T) {
	e := openPG(t)
	old := now
	t.Cleanup(func() { now = old })
	now = func() time.Time { return time.Date(2027, 6, 10, 12, 0, 0, 0, time.UTC) }
	seed(t, e, `INSERT INTO stay_bookings (id, code, secret, pay_code, status, room_type_id, check_in, check_out, adults, guest_name)
VALUES (7, 'CA-4K7Q', '0123456789abcdef0123456789abcdef', 'paycode-0007', 'confirmed', 'double', '2027-06-12', '2027-06-15', 2, 'Marta Lindqvist')`)
	seed(t, e, `INSERT INTO stay_checkin (booking_id, status, preset) VALUES (7, 'partial', 'es')`)
	seed(t, e, `INSERT INTO stay_checkin_guests (booking_id, guest_no, first_name, surname, fields_sealed, fields_masked)
VALUES (7, 1, 'Marta', 'Lindqvist', 'fake-seal:abc', '{"document_no":"•••••4821"}')`)
	d, err := loadCard(7)
	if err != nil || d == nil || d.B.Code != "CA-4K7Q" || d.C == nil || d.C.Preset != "es" || len(d.G) != 1 || d.G[0].Sealed != "fake-seal:abc" {
		t.Fatalf("card %+v err %v", d, err)
	}
	if d, err := loadCard(8); err != nil || d != nil {
		t.Errorf("unknown booking: %+v %v", d, err)
	}
	res := serveCheckinList(adminReq("GET", routeAdminCheckinList, "owner", "", map[string][]string{"date": {"2027-06-12"}}))
	if res.Status != 200 || !strings.Contains(res.Body, `"code":"CA-4K7Q"`) || !strings.Contains(res.Body, `"status":"partial"`) {
		t.Errorf("list %d %s", res.Status, res.Body)
	}
}

// TestPGCheckinExportBatch runs the export's guest query against a real
// database: only guests of bookings arriving on the date, none of a cancelled
// booking, in keyset order.
func TestPGCheckinExportBatch(t *testing.T) {
	e := openPG(t)
	const booking = `INSERT INTO stay_bookings (id, code, secret, pay_code, status, room_type_id, check_in, check_out, adults)
VALUES ($1, $2, $3, $4, $5, 'double', $6::date, '2027-06-20', 2)`
	seed(t, e, booking, 1, "ARR-0001", "00000000000000000000000000000001", "paycode-arr-0001", "confirmed", "2027-06-12")
	seed(t, e, booking, 2, "CAN-0002", "00000000000000000000000000000002", "paycode-can-0002", "cancelled", "2027-06-12")
	seed(t, e, booking, 3, "LAT-0003", "00000000000000000000000000000003", "paycode-lat-0003", "confirmed", "2027-06-13")
	for _, b := range []int{1, 2, 3} {
		for g := 1; g <= 2; g++ {
			seed(t, e, `INSERT INTO stay_checkin_guests (booking_id, guest_no, first_name, fields_sealed) VALUES ($1, $2, 'Marta', 'fake-seal:abc')`, b, g)
		}
	}
	rows, err := regBatch("2027-06-12", 0)
	if err != nil || len(rows) != 2 || rows[0].Code != "ARR-0001" || rows[0].No != 1 || rows[1].No != 2 || rows[0].Sealed != "fake-seal:abc" {
		t.Fatalf("rows %+v err %v", rows, err)
	}
	if rows, err := regBatch("2027-06-12", rows[0].ID); err != nil || len(rows) != 1 {
		t.Errorf("after the first row: %+v %v", rows, err)
	}
}
