package main

import (
	"net/http"
	"testing"

	"hatamoto.dev/sdk"
)

// TestBalanceDueFilterPG runs the "Balance due" filter, the CSV query and the
// calendar banner sum on real Postgres: only a confirmed or arrived booking
// with a due date and an unpaid balance counts.
func TestBalanceDueFilterPG(t *testing.T) {
	e := openPG(t)
	const insert = `INSERT INTO stay_bookings (id, code, secret, pay_code, status, room_type_id, check_in, check_out, adults, balance_cents, balance_due, balance_paid_at)
VALUES ($1, $2, $3, $4, $5, 'home', '2027-03-10', '2027-03-14', 2, $6, $7::date, $8::timestamptz)`
	row := func(id int, status string, cents int, due, paid any) {
		seed(t, e, insert, id, "BAL-000"+string(rune('0'+id)), "0000000000000000000000000000000"+string(rune('0'+id)), "paycode-bal-000"+string(rune('0'+id)), status, cents, due, paid)
	}
	row(1, "confirmed", 30000, "2027-02-10", nil)
	row(2, "arrived", 20000, "2027-02-10", nil)
	row(3, "confirmed", 30000, "2027-02-10", "2027-02-01T10:00:00Z") // paid
	row(4, "cancelled", 30000, "2027-02-10", nil)
	row(5, "confirmed", 0, nil, nil) // paid in full at booking

	_, body := adminGet(t, "/admin/bookings", asOwner, map[string][]string{"balance": {"due"}})
	if rows := body["rows"].([]any); len(rows) != 2 {
		t.Errorf("balance=due lists %d rows, want 2", len(rows))
	}
	res, err := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/exports/bookings.csv", User: asOwner, Query: map[string][]string{"balance": {"due"}}})
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("%v %d", err, res.Status)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_bookings b WHERE `+balanceOwedSQL); n != 2 {
		t.Errorf("predicate matches %d, want 2", n)
	}
	var sum balanceSum
	if err := dbJSON(balanceDueSQL, &sum); err != nil || sum.Count != 2 || sum.Cents != 50000 {
		t.Errorf("sum = %+v %v", sum, err)
	}
}
