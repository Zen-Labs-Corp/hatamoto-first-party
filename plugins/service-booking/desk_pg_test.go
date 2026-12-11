package main

import (
	"net/http"
	"testing"
)

// deskDay books Ana at 10:00 and Bo at 12:00 on Fri 15 Jan 2027 by phone and
// returns the environment and the two booking ids. Both are confirmed.
func deskDay(t *testing.T) (e *pgEnvT, ana, bo int64) {
	t.Helper()
	e = openPG(t)
	seedSalon(t, e)
	seed(t, e, `INSERT INTO sbk_hours (staff_id, weekday, start_minute, end_minute)
      SELECT s, d, 540, 1020 FROM generate_series(1, 2) s, generate_series(1, 7) d`)
	book := func(start, name, email string) int64 {
		code, body := adminPost(t, "/admin/bookings", nil, asOwner, phoneJSON("cut", 1, 1, start, name, email))
		if code != http.StatusOK {
			t.Fatalf("phone booking %s = %d %v", start, code, body)
		}
		return int64(body["id"].(float64))
	}
	return e, book("10:00", "Ana", "ana@example.test"), book("12:00", "Bo", "bo@example.test")
}

func deskRows(t *testing.T, date string) []map[string]any {
	t.Helper()
	code, body := adminGet(t, "/admin/desk", asEditor, map[string][]string{"date": {date}})
	if code != http.StatusOK {
		t.Fatalf("desk = %d %v", code, body)
	}
	var out []map[string]any
	for _, r := range body["rows"].([]any) {
		out = append(out, r.(map[string]any))
	}
	return out
}

func TestDeskListFeeOnlyWithCardAndAgreedFee(t *testing.T) {
	e, ana, _ := deskDay(t)
	fee := func() any { return deskRows(t, "2027-01-15")[0]["fee"] }
	if fee() != nil {
		t.Fatalf("fee with no card mode = %v", fee())
	}
	seed(t, e, `UPDATE sbk_bookings SET payment_mode = 'card', noshow_fee_cents = 3000, stripe_customer_id = 'cus_a',
      stripe_payment_method_id = 'pm_a', fee_agreed_at = now() WHERE id = $1`, ana)
	if fee() != float64(3000) {
		t.Fatalf("fee with everything = %v, want 3000", fee())
	}
	for name, set := range map[string]string{
		"no payment method": `stripe_payment_method_id = NULL`,
		"no customer":       `stripe_customer_id = NULL`,
		"not agreed":        `fee_agreed_at = NULL`,
		"fee zero":          `noshow_fee_cents = 0`,
		"deposit mode":      `payment_mode = 'deposit'`,
	} {
		seed(t, e, `UPDATE sbk_bookings SET payment_mode = 'card', noshow_fee_cents = 3000, stripe_customer_id = 'cus_a',
      stripe_payment_method_id = 'pm_a', fee_agreed_at = now() WHERE id = $1`, ana)
		seed(t, e, `UPDATE sbk_bookings SET `+set+` WHERE id = $1`, ana)
		if f := fee(); f != nil {
			t.Errorf("%s: fee = %v, want null", name, f)
		}
	}
}

func TestDeskListFeeState(t *testing.T) {
	e, ana, _ := deskDay(t)
	seed(t, e, `INSERT INTO sbk_payments (booking_id, kind, amount_cents, currency, status) VALUES ($1, 'fee', 3000, 'EUR', 'paid')`, ana)
	if got := deskRows(t, "2027-01-15")[0]["fee_state"]; got != "paid" {
		t.Errorf("fee_state = %v, want paid", got)
	}
}

func TestDeskListPaidSummary(t *testing.T) {
	e, ana, _ := deskDay(t)
	seed(t, e, `INSERT INTO sbk_payments (booking_id, kind, method, amount_cents, currency, status) VALUES
      ($1, 'desk', 'cash', 1500, 'EUR', 'paid'), ($1, 'deposit', NULL, 2000, 'EUR', 'refunded'),
      ($1, 'deposit', NULL, 500, 'EUR', 'pending')`, ana)
	seed(t, e, `UPDATE sbk_payments SET stripe_intent_id = 'pi_x', status = 'paid' WHERE kind = 'deposit' AND status = 'refunded'`)
	row := deskRows(t, "2027-01-15")[0]
	paid := row["paid"].([]any)
	if len(paid) != 2 {
		t.Fatalf("paid = %v, want the pending row left out", paid)
	}
	first := paid[0].(map[string]any)
	if first["kind"] != "desk" || first["method"] != "cash" || first["amount_cents"] != float64(1500) {
		t.Errorf("desk row = %v", first)
	}
	if row["refundable"] != true {
		t.Error("a paid deposit with an intent is refundable")
	}
	if deskRows(t, "2027-01-15")[1]["refundable"] != false {
		t.Error("a booking with no payment is not refundable")
	}
}

func TestDeskListFirstVisit(t *testing.T) {
	e, ana, _ := deskDay(t)
	rows := deskRows(t, "2027-01-15")
	if client := rows[0]["client"].(map[string]any); client["first_visit"] != true || client["name"] != "Ana" {
		t.Errorf("client = %v", client)
	}
	// An earlier done visit makes it a return visit.
	seed(t, e, `INSERT INTO sbk_bookings (ref, client_id, staff_id, status, starts_at, ends_at, source, created_by)
      SELECT 'REF00001', client_id, 1, 'done', '2026-12-01T10:00:00Z', '2026-12-01T11:00:00Z', 'phone', 'x' FROM sbk_bookings WHERE id = $1`, ana)
	if client := deskRows(t, "2027-01-15")[0]["client"].(map[string]any); client["first_visit"] != false {
		t.Errorf("client after a done visit = %v", client)
	}
}

func TestDeskListDayBounds(t *testing.T) {
	_, _, _ = deskDay(t)
	if n := len(deskRows(t, "2027-01-15")); n != 2 {
		t.Errorf("%d rows on the day, want 2", n)
	}
	if n := len(deskRows(t, "2027-01-14")) + len(deskRows(t, "2027-01-16")); n != 0 {
		t.Errorf("%d rows on the days around, want 0", n)
	}
}

func TestDeskListHidesCancelledAndShowsLastTest(t *testing.T) {
	e, ana, bo := deskDay(t)
	seed(t, e, `UPDATE sbk_bookings SET status = 'cancelled' WHERE id = $1`, bo)
	seed(t, e, `INSERT INTO sbk_test_records (client_id, service_id, tested_on, result, notes_sealed)
      SELECT client_id, 'cut', '2026-12-08', 'pass', 'fake-seal:secret' FROM sbk_bookings WHERE id = $1`, ana)
	rows := deskRows(t, "2027-01-15")
	if len(rows) != 1 {
		t.Fatalf("%d rows, want the cancelled one hidden", len(rows))
	}
	lt, _ := rows[0]["last_test"].(map[string]any)
	if lt["result"] != "pass" || lt["tested_on"] != "2026-12-08" || lt["service"] != "Cut" {
		t.Errorf("last_test = %v", rows[0]["last_test"])
	}
	for k := range lt {
		if k == "notes" || k == "notes_sealed" {
			t.Errorf("last_test carries %s", k)
		}
	}
	if rows[0]["start"] != "10:00" || rows[0]["end"] != "11:00" || rows[0]["staff"] != "Priya" {
		t.Errorf("row = %v", rows[0])
	}
}
