package main

import (
	"errors"
	"net/http"
	"testing"
)

func auditRows(t *testing.T, e *pgEnvT, id int64, action string) int64 {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM sbk_audit WHERE booking_id = $1 AND action = $2`, id, action)
}

func TestMarkArrivedAudits(t *testing.T) {
	e, ana, _ := deskDay(t)
	at(t, "2027-01-15T09:00:00Z")
	if code, body := deskPost(t, "arrived", itoa(ana), asEditor, `{}`); code != http.StatusOK {
		t.Fatalf("arrived = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'arrived'`, ana); n != 1 {
		t.Error("the booking is not arrived")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE booking_id = $1 AND action = 'arrived' AND actor_role = 'editor'
      AND client_id = (SELECT client_id FROM sbk_bookings WHERE id = $1) AND created_at IS NOT NULL`, ana); n != 1 {
		t.Error("no audit row with the role, action, booking and client")
	}
	// A repeat changes nothing.
	if code, _ := deskPost(t, "arrived", itoa(ana), asEditor, `{}`); code != http.StatusOK {
		t.Errorf("repeat = %d", code)
	}
	if n := auditRows(t, e, ana, "arrived"); n != 1 {
		t.Errorf("%d audit rows after a repeat, want 1", n)
	}
}

func TestMarkArrivedOnlyForToday(t *testing.T) {
	e, ana, _ := deskDay(t)
	at(t, "2027-01-14T09:00:00Z") // the visit is tomorrow
	if code, _ := deskPost(t, "arrived", itoa(ana), asOwner, `{}`); code != http.StatusConflict {
		t.Errorf("arrived a day early = %d, want 409", code)
	}
	if n := auditRows(t, e, ana, "arrived"); n != 0 {
		t.Error("a refused mark wrote an audit row")
	}
	at(t, "2027-01-15T00:30:00Z")
	if code, _ := deskPost(t, "arrived", itoa(ana), asOwner, `{}`); code != http.StatusOK {
		t.Errorf("arrived the same day = %d, want 200", code)
	}
}

func TestMarkDoneSetsLastVisit(t *testing.T) {
	e, ana, _ := deskDay(t)
	at(t, "2027-01-15T11:30:00Z")
	if code, body := deskPost(t, "done", itoa(ana), asOwner, `{}`); code != http.StatusOK {
		t.Fatalf("done = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_clients c JOIN sbk_bookings b ON b.client_id = c.id
      WHERE b.id = $1 AND b.status = 'done' AND c.last_visit_at = b.starts_at`, ana); n != 1 {
		t.Error("last_visit_at is not the visit start")
	}
	// A later last visit is kept.
	seed(t, e, `UPDATE sbk_clients SET last_visit_at = '2027-02-01T10:00:00Z' WHERE id = (SELECT client_id FROM sbk_bookings WHERE id = $1)`, ana)
	seed(t, e, `UPDATE sbk_bookings SET status = 'arrived' WHERE id = $1`, ana)
	deskPost(t, "done", itoa(ana), asOwner, `{}`)
	if n := count(t, e, `SELECT count(*) FROM sbk_clients WHERE last_visit_at = '2027-02-01T10:00:00Z'`); n != 1 {
		t.Error("an older visit moved last_visit_at back")
	}
}

func TestMarkNoShowCountsOnce(t *testing.T) {
	e, ana, _ := deskDay(t)
	at(t, "2027-01-15T11:30:00Z")
	for i := range 2 {
		if code, body := deskPost(t, "no-show", itoa(ana), asEditor, `{"charge":false}`); code != http.StatusOK {
			t.Fatalf("no-show #%d = %d %v", i+1, code, body)
		}
	}
	if n := count(t, e, `SELECT no_show_count FROM sbk_clients WHERE id = (SELECT client_id FROM sbk_bookings WHERE id = $1)`, ana); n != 1 {
		t.Errorf("no_show_count = %d, want 1", n)
	}
	if n := auditRows(t, e, ana, "no_show"); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
}

func TestMarkWrongStatus409(t *testing.T) {
	e, ana, _ := deskDay(t)
	at(t, "2027-01-15T11:30:00Z")
	seed(t, e, `UPDATE sbk_bookings SET status = 'cancelled' WHERE id = $1`, ana)
	for _, a := range []string{"arrived", "done", "no-show"} {
		if code, _ := deskPost(t, a, itoa(ana), asOwner, `{}`); code != http.StatusConflict {
			t.Errorf("%s on a cancelled booking = %d, want 409", a, code)
		}
	}
	if code, _ := deskPost(t, "done", "9999", asOwner, `{}`); code != http.StatusNotFound {
		t.Errorf("done on a missing booking = %d, want 404", code)
	}
	seed(t, e, `UPDATE sbk_bookings SET status = 'no_show' WHERE id = $1`, ana)
	if code, _ := deskPost(t, "done", itoa(ana), asOwner, `{}`); code != http.StatusConflict {
		t.Errorf("done on a no-show = %d, want 409", code)
	}
}

func TestMarkFutureDoneAndNoShow409(t *testing.T) {
	e, ana, _ := deskDay(t)
	at(t, "2027-01-15T09:00:00Z")
	for _, a := range []string{"done", "no-show"} {
		if code, _ := deskPost(t, a, itoa(ana), asOwner, `{}`); code != http.StatusConflict {
			t.Errorf("%s before the start = %d, want 409", a, code)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE booking_id = $1`, ana); n != 0 {
		t.Error("a refused mark wrote an audit row")
	}
}

func paidBody(method string, amount, seen int64) string {
	return `{"method":"` + method + `","amount_cents":` + itoa(amount) + `,"seen_paid_cents":` + itoa(seen) + `}`
}

func TestPaidRecordsDeskPayment(t *testing.T) {
	e, ana, _ := deskDay(t)
	code, body := deskPost(t, "paid", itoa(ana), asEditor, paidBody("cash", 4500, 0))
	if code != http.StatusOK || body["paid_cents"] != float64(4500) {
		t.Fatalf("paid = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'desk' AND method = 'cash'
      AND amount_cents = 4500 AND status = 'paid' AND currency = 'EUR' AND stripe_intent_id IS NULL`, ana); n != 1 {
		t.Error("no desk payment row")
	}
	if n := count(t, e, `SELECT paid_cents FROM sbk_bookings WHERE id = $1`, ana); n != 4500 {
		t.Errorf("paid_cents = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE booking_id = $1 AND action = 'paid_desk' AND actor_role = 'editor'`, ana); n != 1 {
		t.Error("no paid_desk audit row")
	}
	// A second payment on top of the first needs the new total.
	if code, _ := deskPost(t, "paid", itoa(ana), asEditor, paidBody("card", 500, 4500)); code != http.StatusOK {
		t.Errorf("second payment = %d", code)
	}
	if n := count(t, e, `SELECT paid_cents FROM sbk_bookings WHERE id = $1`, ana); n != 5000 {
		t.Errorf("paid_cents = %d, want 5000", n)
	}
}

func TestPaidDoubleClickRecordsOnce(t *testing.T) {
	e, ana, _ := deskDay(t)
	if code, _ := deskPost(t, "paid", itoa(ana), asOwner, paidBody("cash", 2000, 0)); code != http.StatusOK {
		t.Fatal(code)
	}
	if code, body := deskPost(t, "paid", itoa(ana), asOwner, paidBody("cash", 2000, 0)); code != http.StatusConflict || body["error"] != "already recorded" {
		t.Errorf("second post = %d %v, want 409 already recorded", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND kind = 'desk'`, ana); n != 1 {
		t.Errorf("%d desk rows, want 1", n)
	}
	if n := auditRows(t, e, ana, "paid_desk"); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
}

func TestPaidRefusedForCancelledBooking(t *testing.T) {
	e, ana, _ := deskDay(t)
	seed(t, e, `UPDATE sbk_bookings SET status = 'cancelled' WHERE id = $1`, ana)
	if code, _ := deskPost(t, "paid", itoa(ana), asOwner, paidBody("cash", 100, 0)); code != http.StatusConflict {
		t.Errorf("paid on a cancelled booking = %d, want 409", code)
	}
	if code, _ := deskPost(t, "paid", "9999", asOwner, paidBody("cash", 100, 0)); code != http.StatusNotFound {
		t.Errorf("paid on a missing booking = %d, want 404", code)
	}
}

func TestNoShowChargeCallsPayAfterMark(t *testing.T) {
	_, ana, _ := deskDay(t)
	at(t, "2027-01-15T11:30:00Z")
	var seenStatus string
	var seenRole string
	orig := chargeNoShowFn
	chargeNoShowFn = func(id int64, role string) (noShowResult, error) {
		seenRole = role
		var s struct{ S string }
		_ = dbJSON(`SELECT jsonb_build_object('s', status) FROM sbk_bookings WHERE id = $1`, &s, id)
		seenStatus = s.S
		return noShowResult{Outcome: feeCharged, Amount: 3000, Currency: "EUR"}, nil
	}
	defer func() { chargeNoShowFn = orig }()
	code, body := deskPost(t, "no-show", itoa(ana), asEditor, `{"charge":true}`)
	fee, _ := body["fee"].(map[string]any)
	if code != http.StatusOK || seenStatus != "no_show" || seenRole != "editor" || fee["outcome"] != "charged" || fee["amount_cents"] != float64(3000) {
		t.Errorf("answer = %d %v, status seen by pay = %q, role %q", code, body, seenStatus, seenRole)
	}
}

// pay can charge the card and still fail to record it; the answer must say
// what happened at the bank, not "unavailable".
func TestNoShowChargeKeepsOutcomeWhenPayAlsoErrors(t *testing.T) {
	_, ana, _ := deskDay(t)
	at(t, "2027-01-15T11:30:00Z")
	for _, c := range []struct {
		res  noShowResult
		want string
	}{
		{noShowResult{Outcome: feeCharged, Amount: 3000, Currency: "EUR"}, feeCharged},
		{noShowResult{}, feeUnavailable},
	} {
		orig := chargeNoShowFn
		chargeNoShowFn = func(int64, string) (noShowResult, error) { return c.res, errors.New("db blip") }
		code, body := deskPost(t, "no-show", itoa(ana), asOwner, `{"charge":true}`)
		chargeNoShowFn = orig
		fee, _ := body["fee"].(map[string]any)
		if code != http.StatusOK || fee["outcome"] != c.want {
			t.Errorf("pay %+v with an error = %d %v, want %s", c.res, code, body, c.want)
		}
	}
}

func TestNoShowWithoutChargeNeverCallsPay(t *testing.T) {
	_, ana, _ := deskDay(t)
	at(t, "2027-01-15T11:30:00Z")
	orig := chargeNoShowFn
	chargeNoShowFn = func(int64, string) (noShowResult, error) { t.Error("chargeNoShow called"); return noShowResult{}, nil }
	defer func() { chargeNoShowFn = orig }()
	if code, _ := deskPost(t, "no-show", itoa(ana), asOwner, `{"charge":false}`); code != http.StatusOK {
		t.Error(code)
	}
}

func TestDeskNoShowChargeTwice(t *testing.T) {
	_, ana, _ := deskDay(t)
	at(t, "2027-01-15T11:30:00Z")
	n := 0
	orig := chargeNoShowFn
	chargeNoShowFn = func(int64, string) (noShowResult, error) {
		n++
		if n == 1 {
			return noShowResult{Outcome: feeCharged, Amount: 3000, Currency: "EUR"}, nil
		}
		return noShowResult{Outcome: feeAlready}, nil
	}
	defer func() { chargeNoShowFn = orig }()
	for i, want := range []string{feeCharged, feeAlready} {
		code, body := deskPost(t, "no-show", itoa(ana), asOwner, `{"charge":true}`)
		fee, _ := body["fee"].(map[string]any)
		if code != http.StatusOK || fee["outcome"] != want {
			t.Errorf("post #%d = %d %v, want %s", i+1, code, body, want)
		}
	}
}
