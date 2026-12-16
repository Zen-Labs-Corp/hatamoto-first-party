package main

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// enquiryDone is a checkout.session.completed or .expired body of an enquiry
// deposit session.
type enquiryDone struct {
	Event, Type, Session, Intent, Currency string
	Enquiry, Total                         int64
}

func (d enquiryDone) body(t *testing.T) string {
	if d.Type == "" {
		d.Type = "checkout.session.completed"
	}
	if d.Currency == "" {
		d.Currency = "eur"
	}
	return fmt.Sprintf(`{"id":%q,"type":%q,"data":{"object":{"id":%q,"client_reference_id":"enquiry-%d","mode":"payment","payment_status":"paid",
 "amount_subtotal":%d,"amount_total":%d,"currency":%q,"payment_intent":%q,"metadata":{"tb_kind":"enquiry","tb_enquiry":"%d","tb_site":%q}}}}`,
		d.Event, d.Type, d.Session, d.Enquiry, d.Total, d.Total, d.Currency, d.Intent, d.Enquiry, mustSite(t))
}

// depositRequested seeds an enquiry, asks for a 200.00 deposit through the
// route and returns the enquiry, its payment row and the Checkout session.
func depositRequested(t *testing.T, e *pgEnvT, status, area string, exclusive bool) (id, row int64, session string) {
	t.Helper()
	id = seedEnquiry(t, e, status, "2099-01-15", area, exclusive)
	if code, body := adminPost(t, depositPattern, idPath(id), asOwner, `{"amount_cents":20000}`); code != http.StatusOK {
		t.Fatalf("deposit: %d %v", code, body)
	}
	rows := enquiryPayRows(t, id)
	row, session = rows[len(rows)-1].ID, *rows[len(rows)-1].Session
	return id, row, session
}

func (d enquiryDone) post(t *testing.T) (int, string) {
	t.Helper()
	return post(t, d.body(t))
}

func TestEnquiryPaidBookedPG(t *testing.T) {
	e, _ := depositEnv(t)
	setNow(t, time.Date(2099, 1, 10, 9, 0, 0, 0, time.UTC))
	id, row, session := depositRequested(t, e, "replied", "terrace", false)
	s := engSettings()
	day := civilDate{2099, 1, 15}
	before, err := loadDay(day, s, 0)
	if err != nil || len(before.Areas) != 2 {
		t.Fatalf("before: %v, %d areas", err, len(before.Areas))
	}
	code, body := enquiryDone{Event: "evt_enq1", Session: session, Intent: "pi_test_enq", Enquiry: id, Total: 20000}.post(t)
	if code != http.StatusOK || body != `{"status":"enquiry_booked"}` {
		t.Fatalf("%d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE id = $1 AND status = 'paid' AND stripe_intent_id = 'pi_test_enq'`, row); n != 1 {
		t.Error("the row is not paid with its intent")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_enquiries WHERE id = $1 AND status = 'booked'`, id); n != 1 {
		t.Error("the enquiry is not booked")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_area_holds h JOIN tb_areas a ON a.id = h.area_id WHERE h.enquiry_id = $1 AND a.code = 'terrace'`, id); n != 1 {
		t.Error("the area hold is missing")
	}
	after, err := loadDay(day, s, 0)
	if err != nil || areaCodes(after)["terrace"] || !areaCodes(after)["inside"] {
		t.Errorf("after the hold: %v, areas %v", err, areaCodes(after))
	}
	if len(e.mails) != 1 {
		t.Errorf("%d mails: the webhook sends none (the deposit mail is the one)", len(e.mails))
	}
}

func TestEnquiryPaidReplayPG(t *testing.T) {
	e, _ := depositEnv(t)
	id, _, session := depositRequested(t, e, "new", "", true)
	d := enquiryDone{Event: "evt_enq1", Session: session, Intent: "pi_test_enq", Enquiry: id, Total: 20000}
	for i, want := range []string{`{"status":"enquiry_booked"}`, `{"status":"duplicate"}`} {
		if code, got := d.post(t); code != http.StatusOK || got != want {
			t.Fatalf("delivery %d: %d %s", i, code, got)
		}
	}
	// The same session under a new event id (the crash window) changes nothing.
	d.Event = "evt_enq2"
	if code, got := d.post(t); code != http.StatusOK || got != `{"status":"duplicate"}` {
		t.Errorf("second event: %d %s", code, got)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_stripe_events WHERE event_id = 'evt_enq1' AND booking_id IS NULL`); n != 1 {
		t.Errorf("event rows = %d", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_area_holds WHERE enquiry_id = $1 AND all_areas`, id); n != 1 {
		t.Errorf("holds = %d", n)
	}
}

func TestEnquiryPaidAmountMismatchRefundsPG(t *testing.T) {
	e, f := depositEnv(t)
	id, row, session := depositRequested(t, e, "new", "terrace", false)
	code, body := enquiryDone{Event: "evt_enq1", Session: session, Intent: "pi_test_enq", Enquiry: id, Total: 15000}.post(t)
	if code != http.StatusOK || body != `{"status":"refund"}` {
		t.Fatalf("%d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE id = $1 AND status IN ('refund_due', 'refunded') AND amount_cents = 15000`, row); n != 1 {
		t.Error("the row is not turned into a refund of what was taken")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_enquiries WHERE id = $1 AND status = 'deposit_requested'`, id); n != 1 {
		t.Error("the enquiry moved")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_area_holds`); n != 0 {
		t.Error("a hold was placed for money that is refunded")
	}
	if reqs := f.calls("POST /v1/refunds"); len(reqs) != 1 || reqs[0].Form.Get("payment_intent") != "pi_test_enq" {
		t.Errorf("refund calls %+v", reqs)
	}
}

func TestEnquiryPaidOldLinkRefundsPG(t *testing.T) {
	e, f := depositEnv(t)
	id, first, oldSession := depositRequested(t, e, "new", "terrace", false)
	if code, _ := adminPost(t, depositPattern, idPath(id), asOwner, `{"amount_cents":30000}`); code != http.StatusOK {
		t.Fatal(code)
	}
	code, body := enquiryDone{Event: "evt_enq1", Session: oldSession, Intent: "pi_test_old", Enquiry: id, Total: 20000}.post(t)
	if code != http.StatusOK || body != `{"status":"refund"}` {
		t.Fatalf("%d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE id = $1 AND status IN ('refund_due', 'refunded')`, first); n != 1 {
		t.Error("the replaced row is not given back")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE enquiry_id = $1 AND status = 'pending'`, id); n != 1 {
		t.Error("the live row was touched")
	}
	if len(f.calls("POST /v1/refunds")) != 1 {
		t.Errorf("refund calls: %d", len(f.calls("POST /v1/refunds")))
	}
}

func TestEnquiryPaidAfterLostPG(t *testing.T) {
	e, _ := depositEnv(t)
	id, _, session := depositRequested(t, e, "new", "terrace", false)
	if code, _ := adminPost(t, enquiryStatusPatt, idPath(id), asOwner, `{"status":"lost"}`); code != http.StatusOK {
		t.Fatal(code)
	}
	// The lost statement expired the pending row; a paid event for a row the
	// owner already gave up is money without a live link: it is given back.
	code, body := enquiryDone{Event: "evt_enq1", Session: session, Intent: "pi_test_enq", Enquiry: id, Total: 20000}.post(t)
	if code != http.StatusOK || body != `{"status":"refund"}` {
		t.Fatalf("%d %s", code, body)
	}
	// A lost enquiry whose link stayed live (a row set pending again) is booked by the payment.
	id2, _, session2 := depositRequested(t, e, "new", "terrace", false)
	seed(t, e, `UPDATE tb_enquiries SET status = 'lost' WHERE id = $1`, id2)
	code, body = enquiryDone{Event: "evt_enq2", Session: session2, Intent: "pi_test_enq2", Enquiry: id2, Total: 20000}.post(t)
	if code != http.StatusOK || body != `{"status":"enquiry_booked"}` {
		t.Fatalf("%d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_enquiries WHERE id = $1 AND status = 'booked'`, id2); n != 1 {
		t.Error("paid did not win over lost")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_area_holds WHERE enquiry_id = $1`, id2); n != 1 {
		t.Error("the hold is missing")
	}
}

func TestEnquiryExpiredKeepsRequestedPG(t *testing.T) {
	e, _ := depositEnv(t)
	id, row, session := depositRequested(t, e, "new", "terrace", false)
	d := enquiryDone{Event: "evt_enq1", Type: "checkout.session.expired", Session: session, Enquiry: id}
	if code, body := d.post(t); code != http.StatusOK || body != `{"status":"expired"}` {
		t.Fatalf("%d %s", code, body)
	}
	d.Event = "evt_enq2"
	if code, body := d.post(t); code != http.StatusOK || body != `{"status":"ignored"}` {
		t.Errorf("second expiry: %d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE id = $1 AND status = 'expired'`, row); n != 1 {
		t.Error("the row is not expired")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_enquiries WHERE id = $1 AND status = 'deposit_requested'`, id); n != 1 {
		t.Error("the enquiry status changed")
	}
}

func TestEnquiryEventUntrustedPG(t *testing.T) {
	e, _ := depositEnv(t)
	id, _, session := depositRequested(t, e, "new", "terrace", false)
	for name, d := range map[string]enquiryDone{
		"unknown session": {Event: "evt_a", Session: "cs_test_other", Enquiry: id, Total: 20000},
		"other enquiry":   {Event: "evt_b", Session: session, Enquiry: id + 1, Total: 20000},
	} {
		if code, body := d.post(t); code != http.StatusOK || body != `{"status":"ignored"}` {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE status = 'pending'`); n != 1 {
		t.Error("the row changed")
	}
}

func TestBookingEventsUnaffectedPG(t *testing.T) {
	e := openPG(t)
	b := payableDeposit(t, e)
	if code, body := post(t, depositDone(b, "evt_dep1").body()); code != http.StatusOK || body != `{"status":"confirmed"}` {
		t.Fatalf("%d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_bookings WHERE id = $1 AND status = 'confirmed'`, b.ID); n != 1 {
		t.Error("the booking is not confirmed")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_stripe_events WHERE event_id = 'evt_dep1' AND booking_id = $1`, b.ID); n != 1 {
		t.Error("the event is not recorded with its booking")
	}
}

func TestEnquiryChargeRefundedReconcilesPG(t *testing.T) {
	e, _ := depositEnv(t)
	id, row, session := depositRequested(t, e, "new", "terrace", false)
	if _, body := (enquiryDone{Event: "evt_enq1", Session: session, Intent: "pi_test_enq", Enquiry: id, Total: 20000}).post(t); body != `{"status":"enquiry_booked"}` {
		t.Fatal(body)
	}
	refunded := `{"id":"evt_r1","type":"charge.refunded","data":{"object":{"id":"ch_test_1","payment_intent":"pi_test_enq","amount_refunded":20000}}}`
	if code, body := post(t, refunded); code != http.StatusOK || body != `{"status":"reconciled"}` {
		t.Fatalf("%d %s", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE id = $1 AND status = 'refunded' AND refunded_cents = 20000`, row); n != 1 {
		t.Error("the row is not refunded")
	}
}

func TestLostRefundOwnerOnlyPG(t *testing.T) {
	e, f := depositEnv(t)
	id, row, session := depositRequested(t, e, "new", "terrace", false)
	if _, body := (enquiryDone{Event: "evt_enq1", Session: session, Intent: "pi_test_enq", Enquiry: id, Total: 20000}).post(t); body != `{"status":"enquiry_booked"}` {
		t.Fatal(body)
	}
	if code, _ := adminPost(t, enquiryStatusPatt, idPath(id), asEditor, `{"status":"lost","refund":true}`); code != http.StatusForbidden {
		t.Errorf("editor got %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_enquiries WHERE id = $1 AND status = 'booked'`, id); n != 1 {
		t.Error("a refused request changed the enquiry")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE id = $1 AND status = 'paid'`, row); n != 1 || len(f.calls("POST /v1/refunds")) != 0 {
		t.Error("a refused request moved the money")
	}
	code, body := adminPost(t, enquiryStatusPatt, idPath(id), asOwner, `{"status":"lost","refund":true}`)
	if code != http.StatusOK || body["status"] != "lost" || body["refund"] != true {
		t.Fatalf("owner: %d %v", code, body)
	}
	idem, _ := idemKey("refund", row, 0)
	reqs := f.calls("POST /v1/refunds")
	if len(reqs) != 1 || reqs[0].Idem != idem || reqs[0].Form.Get("payment_intent") != "pi_test_enq" {
		t.Errorf("refund calls %+v, want idem %s", reqs, idem)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_payments WHERE id = $1 AND status = 'refunded'`, row); n != 1 {
		t.Error("the row is not refunded")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_area_holds WHERE enquiry_id = $1`, id); n != 0 {
		t.Error("the hold stayed")
	}
}
