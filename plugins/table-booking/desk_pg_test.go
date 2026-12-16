package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// deskFarDay is a day far ahead of the database clock, so statements that read
// now() (seating, leaving) see these bookings as still to come.
const deskFarDay = "2099-01-15"

var deskNow = time.Date(2099, 1, 10, 9, 0, 0, 0, time.UTC)

// deskPost runs POST /admin/desk/bookings through the handler and decodes the
// answer.
func deskPost(t *testing.T, in deskIn) (int, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	res := serveDeskBook(sdk.HTTPRequest{Method: http.MethodPost, Pattern: "/admin/desk/bookings", Body: string(raw), User: asEditor})
	var body map[string]any
	_ = json.Unmarshal([]byte(res.Body), &body)
	return res.Status, body
}

func phoneEntry(svc int64, clock string, party int) deskIn {
	return deskIn{Kind: "phone", Date: deskFarDay, Time: clock, Service: svc, Party: party, Name: "Ana"}
}

// deskMoveCall runs a status route and returns its status code.
func deskMoveCall(t *testing.T, fn func(sdk.HTTPRequest) sdk.HTTPResponse, id int64) int {
	t.Helper()
	return fn(sdk.HTTPRequest{Method: http.MethodPost, PathValues: map[string]string{"id": strconv.FormatInt(id, 10)}, User: asEditor}).Status
}

func bookedID(body map[string]any) int64 {
	f, _ := body["id"].(float64)
	return int64(f)
}

func setStatus(t *testing.T, e *pgEnvT, id int64, status string) {
	t.Helper()
	seed(t, e, `UPDATE tb_bookings SET status = $2 WHERE id = $1`, id, status)
}

// clearBookings empties the booking tables between the rounds of a race.
func clearBookings(t *testing.T, e *pgEnvT) {
	t.Helper()
	for _, sql := range []string{`DELETE FROM tb_table_claims`, `DELETE FROM tb_bookings`, `DELETE FROM tb_holds`, `DELETE FROM tb_slot_counts`} {
		seed(t, e, sql)
	}
}

// One table, one online guest and one desk entry for it at the same moment:
// exactly one booking exists after each round and the counters match.
func TestDeskAndOnlineRaceLastTablePG(t *testing.T) {
	e := openPG(t)
	setNow(t, raceNow)
	seedVenue(t, e, 1)
	svc := serviceID(t, e, "Dinner")
	for round := range 20 {
		clearBookings(t, e)
		var onlineWon, deskWon bool
		var deskCode int
		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			res, err := hold(dinnerReq("19:00", 2, svc))
			if err != nil {
				t.Errorf("round %d online hold: %v", round, err)
				return
			}
			if res.Status == "held" {
				onlineWon = confirmHeld(t, res.Secret) == "confirmed"
			}
		}()
		go func() {
			defer wg.Done()
			<-start
			in := phoneEntry(svc, "19:00", 2)
			in.Date = "2027-01-15"
			deskCode, _ = deskPost(t, in)
			deskWon = deskCode == http.StatusOK
		}()
		close(start)
		wg.Wait()
		if onlineWon == deskWon || (!deskWon && deskCode != http.StatusConflict) {
			t.Fatalf("round %d: online won %v, desk won %v (%d)", round, onlineWon, deskWon, deskCode)
		}
		if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE status IN ('confirmed', 'seated')`); n != 1 {
			t.Fatalf("round %d: %d live bookings", round, n)
		}
		countsMatch(t, e)
	}
}

// The walk-in reserve is for the desk: online guests stop at the online cap,
// the desk fills to the full capacity and pacing does not limit it.
func TestDeskWalkinUsesReservePG(t *testing.T) {
	e := openPG(t)
	setNow(t, raceNow)
	svc := seedCoversService(t, e, 20)
	seed(t, e, `UPDATE tb_services SET walkin_pct = 25`)
	for range 3 {
		if res, err := hold(holdRequest{Date: "2027-01-15", Time: "12:00", Party: 5, ServiceID: svc}); err != nil || res.Status != "held" {
			t.Fatalf("online fill: %+v %v", res, err)
		}
	}
	if res, _ := hold(holdRequest{Date: "2027-01-15", Time: "12:00", Party: 1, ServiceID: svc}); res.Status != "unavailable" {
		t.Fatalf("online past the cap: %+v", res)
	}
	seed(t, e, `UPDATE tb_services SET pacing_covers = 1`)
	setNow(t, time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC))
	code, body := deskPost(t, deskIn{Kind: "walk_in", Service: svc, Party: 3})
	if code != http.StatusOK || body["status"] != "seated" {
		t.Fatalf("walk-in: %d %v", code, body)
	}
	if code, _ := deskPost(t, deskIn{Kind: "walk_in", Service: svc, Party: 3}); code != http.StatusConflict {
		t.Errorf("past the full capacity: %d", code)
	}
	countsMatch(t, e)
}

func TestDeskStatusTransitionsPG(t *testing.T) {
	e := openPG(t)
	setNow(t, deskNow)
	seedVenue(t, e, 3)
	svc := serviceID(t, e, "Dinner")
	book := func(clock string) int64 {
		code, body := deskPost(t, phoneEntry(svc, clock, 2))
		if code != http.StatusOK {
			t.Fatalf("book %s: %d %v", clock, code, body)
		}
		id := bookedID(body)
		// the visit is on now, as far as the database clock goes
		seed(t, e, `UPDATE tb_bookings SET starts_at = now() - interval '30 minutes', ends_at = now() + interval '60 minutes' WHERE id = $1`, id)
		return id
	}
	a := book("19:00")
	if c := deskMoveCall(t, serveSeated, a); c != http.StatusOK {
		t.Fatalf("seated: %d", c)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'seated' AND seated_at IS NOT NULL`, a); n != 1 {
		t.Error("not seated")
	}
	res := serveSeated(sdk.HTTPRequest{PathValues: map[string]string{"id": strconv.FormatInt(a, 10)}})
	if res.Status != http.StatusOK || !strings.Contains(res.Body, `"moved":false`) {
		t.Errorf("repeat seated: %d %s", res.Status, res.Body)
	}
	if c := deskMoveCall(t, serveLeft, a); c != http.StatusOK {
		t.Fatalf("left: %d", c)
	}
	if c := deskMoveCall(t, serveSeated, a); c != http.StatusConflict {
		t.Errorf("left -> seated: %d", c)
	}
	b := book("19:15")
	if c := deskMoveCall(t, serveLeft, b); c != http.StatusConflict {
		t.Errorf("confirmed -> left: %d", c)
	}
	setStatus(t, e, b, "no_show")
	if c := deskMoveCall(t, serveSeated, b); c != http.StatusOK {
		t.Errorf("no_show without a fee -> seated: %d", c)
	}
	c := book("19:30")
	setStatus(t, e, c, "no_show")
	seed(t, e, `INSERT INTO tb_payments (booking_id, kind, amount_cents, currency, status) VALUES ($1, 'fee', 4000, 'EUR', 'paid')`, c)
	if code := deskMoveCall(t, serveSeated, c); code != http.StatusConflict {
		t.Errorf("no_show with a charged fee -> seated: %d", code)
	}
	d := book("19:45")
	setStatus(t, e, d, "no_show")
	seed(t, e, `INSERT INTO tb_payments (booking_id, kind, amount_cents, currency, status) VALUES ($1, 'fee', 4000, 'EUR', 'unsettled')`, d)
	if code := deskMoveCall(t, serveSeated, d); code != http.StatusConflict {
		t.Errorf("no_show with an unsettled fee -> seated: %d", code)
	}
	if code := deskMoveCall(t, serveSeated, 999999); code != http.StatusNotFound {
		t.Errorf("unknown booking: %d", code)
	}
	countsMatch(t, e)
}

// A party that left gives its table back from the next cell on: later claims
// go, counters come down, and the table can be sat again at once.
func TestLeftFreesCellsPG(t *testing.T) {
	e := openPG(t)
	setNow(t, deskNow)
	seedVenue(t, e, 1)
	svc := serviceID(t, e, "Dinner")
	code, body := deskPost(t, phoneEntry(svc, "19:00", 4))
	if code != http.StatusOK {
		t.Fatalf("book: %d %v", code, body)
	}
	id := bookedID(body)
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims WHERE booking_id = $1`, id); n != 6 {
		t.Fatalf("%d claims before, want 6 cells", n)
	}
	seed(t, e, `UPDATE tb_bookings SET status = 'seated', seated_at = now() WHERE id = $1`, id)
	if c := deskMoveCall(t, serveLeft, id); c != http.StatusOK {
		t.Fatalf("left: %d", c)
	}
	// the database clock is long before the day, so only the arrival cell is kept
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims WHERE booking_id = $1`, id); n != 1 {
		t.Errorf("%d claims after leaving, want the arrival cell", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'left' AND cardinality(slots) = 1 AND claims_expected = 1 AND counts_expected = 1`, id); n != 1 {
		t.Error("the booking did not shrink to the cell it kept")
	}
	if n := count(t, e, `SELECT coalesce(sum(covers), 0) FROM tb_slot_counts`); n != 4 {
		t.Errorf("%d covers counted, want the 4 of the arrival cell", n)
	}
	countsMatch(t, e)
	setNow(t, time.Date(2099, 1, 15, 19, 15, 0, 0, time.UTC))
	code, body = deskPost(t, deskIn{Kind: "walk_in", Service: svc, Party: 2})
	if code != http.StatusOK || body["status"] != "seated" {
		t.Fatalf("walk-in on the freed table: %d %v", code, body)
	}
	countsMatch(t, e)
}

// Only a no_show guarantee booking with a card and an agreed fee is charged.
func TestDeskNotChargeablePG(t *testing.T) {
	e := openPG(t)
	g, f := savedGuarantee(t, e)
	setNow(t, deskNow)
	svc := serviceID(t, e, "Dinner")
	code, body := deskPost(t, phoneEntry(svc, "19:00", 2))
	if code != http.StatusOK {
		t.Fatalf("book: %d %v", code, body)
	}
	phone := bookedID(body)
	setStatus(t, e, phone, "no_show")
	if res, err := chargeNoShow(phone, "editor"); err != nil || res.Outcome != feeNotAllowed {
		t.Errorf("phone booking without a card: %+v %v", res, err)
	}
	for _, status := range []string{"confirmed", "seated", "left"} {
		setStatus(t, e, g.ID, status)
		if res, err := chargeNoShow(g.ID, "editor"); err != nil || res.Outcome != feeNotAllowed {
			t.Errorf("%s guarantee booking: %+v %v", status, res, err)
		}
	}
	if n := len(f.calls(paymentIntents)); n != 0 {
		t.Errorf("%d charges", n)
	}
	// a no_show guarantee booking is charged: TestNoShowChargedOncePG
}

// The export has no sealed value, hash or payment id, and carries the opt-in
// date and wording.
func TestDeskCSVNoSealedPG(t *testing.T) {
	e := openPG(t)
	setNow(t, deskNow)
	seedVenue(t, e, 2)
	svc := serviceID(t, e, "Dinner")
	in := phoneEntry(svc, "19:00", 2)
	in.Email, in.News, in.Notes, in.Staff, in.Phone = "ana@example.com", true, "coeliac", "window seat", "+351 912 345 678"
	code, body := deskPost(t, in)
	if code != http.StatusOK {
		t.Fatalf("book: %d %v", code, body)
	}
	plain := phoneEntry(svc, "19:00", 2)
	plain.Name = "Rui"
	if code, _ := deskPost(t, plain); code != http.StatusOK {
		t.Fatal("second booking")
	}
	seed(t, e, `UPDATE tb_bookings SET stripe_customer_id = 'cus_secret1', stripe_payment_method_id = 'pm_secret1'`)
	var hashes []string
	for _, col := range []string{"manage_hash", "ics_hash", "token_sealed", "diet_sealed"} {
		var vals []string
		if err := dbJSON(`SELECT COALESCE(jsonb_agg(`+col+`), '[]'::jsonb) FROM tb_bookings`, &vals); err != nil || len(vals) == 0 {
			t.Fatalf("%s: %v %v", col, vals, err)
		}
		hashes = append(hashes, vals...)
	}
	res := serveDeskCSV(sdk.HTTPRequest{Method: http.MethodGet, User: asOwner, Query: map[string][]string{"from": {"2099-01-01"}, "to": {"2099-01-31"}}})
	if res.Status != http.StatusOK || res.Headers["Content-Type"] != "text/csv; charset=utf-8" {
		t.Fatalf("csv: %d %s", res.Status, res.Body)
	}
	for _, secret := range append(hashes, "coeliac", "window seat", "cus_secret1", "pm_secret1", "S(") {
		if secret != "" && strings.Contains(res.Body, secret) {
			t.Errorf("the export holds %q", secret)
		}
	}
	var day string
	if err := dbJSON(`SELECT to_jsonb(to_char(news_consent_at AT TIME ZONE 'UTC', 'YYYY-MM-DD')) FROM tb_guests`, &day); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Body, ",yes,"+day+","+deskConsentText+",") {
		t.Errorf("no opt-in date and wording in %q", res.Body)
	}
	if strings.Count(res.Body, ",no,,,") != 1 || !strings.HasPrefix(res.Body, deskCSVBOM+strings.Join(deskCSVHead, ",")) {
		t.Errorf("rows: %q", res.Body)
	}
	if res := serveDeskCSV(sdk.HTTPRequest{Method: http.MethodGet, User: asEditor}); res.Status != http.StatusForbidden {
		t.Errorf("editor: %d", res.Status)
	}
}

// The desk never sells a table of an area held for a private booking.
func TestDeskRespectsAreaHoldPG(t *testing.T) {
	e := openPG(t)
	enquiry := seedHoldVenue(t, e, "terrace", false)
	setNow(t, time.Date(2027, 1, 15, 19, 0, 0, 0, time.UTC))
	svc := serviceID(t, e, "Dinner")
	if ok, err := placeHold(enquiry); err != nil || !ok {
		t.Fatalf("placeHold = %v %v", ok, err)
	}
	terrace := count(t, e, `SELECT id FROM tb_tables WHERE label = 'R1'`)
	if code, body := deskPost(t, deskIn{Kind: "walk_in", Service: svc, Party: 2, Tables: []int64{terrace}}); code != http.StatusConflict || body["error"] != "area_held" {
		t.Fatalf("held terrace table: %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE service_id = $1`, svc) + count(t, e, `SELECT count(*) FROM tb_table_claims`); n != 0 {
		t.Errorf("%d rows left by a refused entry", n)
	}
	for i := range 3 {
		code, _ := deskPost(t, deskIn{Kind: "walk_in", Service: svc, Party: 2})
		if want := map[bool]int{true: http.StatusOK, false: http.StatusConflict}[i < 2]; code != want {
			t.Errorf("entry %d without tables: %d, want %d", i, code, want)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims c JOIN tb_tables t ON t.id = c.table_id WHERE t.label LIKE 'R%'`); n != 0 {
		t.Errorf("%d claims on held tables", n)
	}
	countsMatch(t, e)
	if ok, err := releaseHold(enquiry); err != nil || !ok {
		t.Fatalf("releaseHold = %v %v", ok, err)
	}
	if code, body := deskPost(t, deskIn{Kind: "walk_in", Service: svc, Party: 2, Tables: []int64{terrace}}); code != http.StatusOK {
		t.Errorf("after the release: %d %v", code, body)
	}
	countsMatch(t, e)
}

func blockJSON(date, from, to string, ids ...int64) string {
	raw, _ := json.Marshal(map[string]any{"table_ids": ids, "date": date, "from": from, "to": to, "reason": "Repair"})
	return string(raw)
}

func TestBlockedTableNotOfferedPG(t *testing.T) {
	e := openPG(t)
	setNow(t, raceNow)
	seedVenue(t, e, 2)
	svc := serviceID(t, e, "Dinner")
	t1 := count(t, e, `SELECT min(id) FROM tb_tables`)
	t2 := count(t, e, `SELECT max(id) FROM tb_tables`)
	res := serveBlockCreate(sdk.HTTPRequest{Method: http.MethodPost, Body: blockJSON("2027-01-15", "19:00", "21:00", t1)})
	if res.Status != http.StatusOK {
		t.Fatalf("block: %d %s", res.Status, res.Body)
	}
	first, err := hold(dinnerReq("19:00", 2, svc))
	if err != nil || first.Status != "held" {
		t.Fatalf("hold: %+v %v", first, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_claims WHERE table_id = $1`, t1); n != 0 {
		t.Errorf("%d claims on the blocked table", n)
	}
	if second, _ := hold(dinnerReq("19:00", 2, svc)); second.Status != "unavailable" {
		t.Errorf("second hold: %+v", second)
	}
	if code, _ := deskPost(t, deskIn{Kind: "phone", Date: "2027-01-15", Time: "19:00", Service: svc, Party: 2, Name: "Ana", Tables: []int64{t1}}); code != http.StatusConflict {
		t.Errorf("desk entry on the blocked table: %d", code)
	}
	// a block over a live hold is refused
	res = serveBlockCreate(sdk.HTTPRequest{Method: http.MethodPost, Body: blockJSON("2027-01-15", "19:00", "21:00", t2)})
	if res.Status != http.StatusConflict || !strings.Contains(res.Body, `"booked"`) {
		t.Errorf("block over a live claim: %d %s", res.Status, res.Body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_table_blocks WHERE table_id = $1`, t2); n != 0 {
		t.Error("a refused block was created")
	}
	countsMatch(t, e)
}

// The desk seats at tables and in areas that are not bookable online; the
// online view still does not offer them.
func TestDeskSeatsOfflineTablesPG(t *testing.T) {
	e := openPG(t)
	setNow(t, raceNow)
	seedVenue(t, e, 1)
	seed(t, e, `UPDATE tb_tables SET online = false`)
	svc := serviceID(t, e, "Dinner")
	if r, _ := hold(dinnerReq("19:00", 2, svc)); r.Status != "unavailable" {
		t.Errorf("online hold on an offline table: %+v", r)
	}
	if code, body := deskPost(t, phoneEntry(svc, "19:00", 2)); code != http.StatusOK {
		t.Fatalf("desk entry on an offline table: %d %v", code, body)
	}
	seed(t, e, `UPDATE tb_tables SET online = true; UPDATE tb_areas SET online = false`)
	if code, body := deskPost(t, phoneEntry(svc, "21:00", 2)); code != http.StatusOK {
		t.Fatalf("desk entry in an offline area: %d %v", code, body)
	}
	countsMatch(t, e)
}
