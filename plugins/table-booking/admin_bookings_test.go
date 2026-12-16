package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const (
	noShowPattern = "/admin/bookings/{id}/no-show"
	refundPattern = "/admin/bookings/{id}/refund"
)

var bookingOne = map[string]string{"id": "7"}

func TestRefundOwnerOnly(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"found":true,"refund_due":0,"waiting":0}`, nil }
	for _, u := range []*sdk.HTTPUser{asEditor, {ID: "u", Role: "viewer"}, nil} {
		if code, _ := adminPost(t, refundPattern, bookingOne, u, `{}`); code != http.StatusForbidden {
			t.Errorf("%v got %d", u, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for refused requests", len(h.calls))
	}
	if code, body := adminPost(t, refundPattern, bookingOne, asOwner, `{}`); code != http.StatusOK || body["status"] != "nothing" {
		t.Errorf("owner got %d %v", code, body)
	}
	if code, _ := adminPost(t, refundPattern, bookingOne, asOwner, `{"amount":5}`); code != http.StatusBadRequest {
		t.Errorf("a body field got %d", code)
	}
}

// An editor passes the role check of the no-show route, with or without the
// charge; a viewer does not.
func TestNoShowEditorMayCharge(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `{"found":true,"moved":1,"was":false}`, nil
	}
	if code, body := adminPost(t, noShowPattern, bookingOne, asEditor, `{"charge":false}`); code != http.StatusOK || body["status"] != "marked" {
		t.Errorf("mark: %d %v", code, body)
	}
	// No Stripe keys: the charge is reached and says so, it is not forbidden.
	if code, body := adminPost(t, noShowPattern, bookingOne, asEditor, `{"charge":true}`); code != http.StatusOK || body["status"] != feeNotConfigured {
		t.Errorf("charge: %d %v", code, body)
	}
	if code, _ := adminPost(t, noShowPattern, bookingOne, &sdk.HTTPUser{ID: "u", Role: "viewer"}, `{"charge":true}`); code != http.StatusForbidden {
		t.Errorf("viewer got %d", code)
	}
	if code, _ := adminPost(t, noShowPattern, map[string]string{"id": "0"}, asEditor, `{"charge":true}`); code != http.StatusNotFound {
		t.Errorf("bad id got %d", code)
	}
	if code, _ := adminPost(t, noShowPattern, bookingOne, asEditor, `{"charge":true,"amount":1}`); code != http.StatusBadRequest {
		t.Errorf("an amount in the body got %d", code)
	}
}

func TestBookingsDayBadDate(t *testing.T) {
	h := newFakeHost(t)
	for _, d := range []string{"x", "2027-02-30", "2027-1-5", "2027-01-15 ", "20270115"} {
		if code, _ := adminGet(t, "/admin/bookings", asOwner, map[string][]string{"date": {d}}); code != http.StatusBadRequest {
			t.Errorf("date %q got %d", d, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls", len(h.calls))
	}
}

func TestBookingsDayLocalTime(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Paris"}`
	var args []any
	h.answer = func(c call) (string, error) {
		args = c.args
		return `{"rows":[{"id":7,"starts":` + strconv.FormatInt(time.Date(2027, 1, 15, 19, 0, 0, 0, time.UTC).Unix(), 10) + `,"name":"Ana"}],"truncated":false}`, nil
	}
	code, body := adminGet(t, "/admin/bookings", asEditor, map[string][]string{"date": {"2027-01-15"}})
	rows, _ := body["rows"].([]any)
	if code != http.StatusOK || len(rows) != 1 || rows[0].(map[string]any)["time"] != "20:00" || body["currency_exp"] != float64(2) {
		t.Fatalf("%d %v", code, body)
	}
	if len(args) != 2 || args[0] != "2027-01-14T23:00:00Z" || args[1] != "2027-01-15T23:00:00Z" {
		t.Errorf("window = %v", args)
	}
}

// The day list carries the money line and nothing a desk screen could leak:
// no email, phone, diet note, Stripe id or checkout URL (real database).
func TestBookingsDayHasNoContactOrStripeIDs(t *testing.T) {
	e := openPG(t)
	b, _ := savedGuarantee(t, e)
	seed(t, e, `UPDATE tb_bookings SET stripe_payment_method_id = 'pm_test_1' WHERE id = $1`, b.ID)
	seed(t, e, `INSERT INTO tb_payments (booking_id, kind, stripe_intent_id, checkout_url, amount_cents, currency, status)
		VALUES ($1, 'deposit', 'pi_secret_one', 'https://checkout.stripe.com/c/pay/cs_test_x', 3000, 'EUR', 'paid')`, b.ID)
	code, body := adminGet(t, "/admin/bookings", asEditor, map[string][]string{"date": {b.Starts().In(time.UTC).Format("2006-01-02")}})
	if code != http.StatusOK {
		t.Fatalf("code %d", code)
	}
	rows, _ := body["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("rows = %v", body)
	}
	row := rows[0].(map[string]any)
	for _, k := range []string{"email", "phone", "occasion", "diet_sealed", "token_sealed", "stripe_customer_id", "stripe_payment_method_id", "checkout_url", "stripe_intent_id"} {
		if _, ok := row[k]; ok {
			t.Errorf("row has %q", k)
		}
	}
	raw, _ := json.Marshal(body)
	for _, leak := range []string{"ana@example.com", "912 345", "pi_secret_one", "pm_test_1", "cus_test_1", "checkout.stripe.com", "no tree nuts"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("the answer leaks %q", leak)
		}
	}
	if row["status"] != "confirmed" || row["pay_kind"] != "guarantee" || row["noshow_fee_cents"] != float64(4000) || row["refundable"] != true || row["time"] == "" {
		t.Errorf("row = %v", row)
	}
}
