package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func phoneBody(cust int64, day string, hh string, length int, pay string) string {
	return fmt.Sprintf(`{"customer_id":%d,"day":%q,"time":%q,"length":%d,"pay":%q}`, cust, day, hh, length, pay)
}

func roomPV(id int64) map[string]string { return map[string]string{"id": fmt.Sprint(id)} }

func TestRoomPhoneBookDeskShowsInGrid(t *testing.T) {
	r := newRoomCheckoutRig(t)
	cust := addCustomer(t, r.e, true)
	day := r.day.Format(dayLayout)
	code, body := adminPost(t, "/admin/rooms/{id}/book", roomPV(r.room), asEditor, phoneBody(cust, day, "10:00", 60, "desk"))
	if code != http.StatusOK || body["booking_id"] == nil {
		t.Fatalf("book: %d %v", code, body)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE room_id = $1 AND status = 'booked' AND source = 'desk' AND purchase_id IS NULL AND price_cents = 2500`, r.room); n != 1 {
		t.Error("not one booked desk booking with the server price")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'booked'`); n != 1 {
		t.Errorf("%d booked mails queued, want 1", n)
	}
	_, grid := adminGet(t, "/admin/rooms/grid", nil, asEditor, map[string][]string{"day": {day}})
	if !strings.Contains(fmt.Sprint(grid["rooms"]), "paid_with:at the desk") {
		t.Errorf("grid %v", grid["rooms"])
	}
	// The same hour again, and one that overlaps the buffer.
	for _, at := range []string{"10:00", "10:30", "11:00"} {
		if code, _ := adminPost(t, "/admin/rooms/{id}/book", roomPV(r.room), asEditor, phoneBody(cust, day, at, 60, "desk")); code != http.StatusConflict {
			t.Errorf("overlapping %s: %d, want 409", at, code)
		}
	}
	// Staff book inside the lead time, never in the past.
	seed(t, r.e, `UPDATE cb_room_hours SET lead_minutes = 10080 WHERE room_id = $1`, r.room)
	if res := r.roomRig.hold(t, cust, r.at(15, 0), 60); res.Reason != "taken" {
		t.Fatalf("online hold inside the lead time: %q", res.Reason)
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/book", roomPV(r.room), asEditor, phoneBody(cust, day, "15:00", 60, "desk")); code != http.StatusOK {
		t.Errorf("staff inside lead: %d, want 200", code)
	}
	past := time.Now().UTC().AddDate(0, 0, -1).Format(dayLayout)
	if code, _ := adminPost(t, "/admin/rooms/{id}/book", roomPV(r.room), asEditor, phoneBody(cust, past, "10:00", 60, "desk")); code != http.StatusConflict {
		t.Errorf("past: %d, want 409", code)
	}
	if code, _ := adminPost(t, "/admin/rooms/{id}/book", roomPV(r.room), asEditor, phoneBody(cust, day, "10:00", 60, "bank")); code != http.StatusBadRequest {
		t.Errorf("bad pay: %d, want 400", code)
	}
}

func TestRoomPhoneBookLinkReturnsURL(t *testing.T) {
	r := newRoomCheckoutRig(t)
	cust := addCustomer(t, r.e, true)
	code, body := adminPost(t, "/admin/rooms/{id}/book", roomPV(r.room), asOwner, phoneBody(cust, r.day.Format(dayLayout), "12:00", 120, "link"))
	if code != http.StatusOK || body["checkout_url"] != "https://checkout.stripe.com/c/pay/cs_test_room1" {
		t.Fatalf("link: %d %v", code, body)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings b JOIN cb_purchases p ON p.id = b.purchase_id WHERE b.room_id = $1 AND b.status = 'held' AND p.status = 'pending' AND p.amount_cents = 5000 AND p.checkout_url IS NOT NULL`, r.room); n != 1 {
		t.Error("not one held booking with a stored link")
	}
	if got := r.st.calls[0].form().Get("line_items[0][price_data][unit_amount]"); got != "5000" {
		t.Errorf("unit_amount %q", got)
	}
}

func TestRoomBookingMove(t *testing.T) {
	r := newRoomCancelRig(t) // 10:00 to 12:00, paid by card
	other := addCustomer(t, r.e, true)
	if res := r.roomRig.hold(t, other, r.at(14, 0), 60); res.Reason != "ok" {
		t.Fatalf("%+v", res)
	}
	day := r.day.Format(dayLayout)
	mv := func(user, body string) int {
		u := asEditor
		if user == "owner" {
			u = asOwner
		}
		code, _ := adminPost(t, "/admin/room-bookings/{id}/move", roomPV(r.booking), u, body)
		return code
	}
	if code := mv("editor", `{"day":"`+day+`","time":"13:30","length":120}`); code != http.StatusConflict {
		t.Errorf("into a taken slot: %d, want 409", code)
	}
	if code := mv("editor", `{"day":"`+day+`","time":"16:00","length":60}`); code != http.StatusConflict {
		t.Errorf("shorter paid booking: %d, want 409", code)
	}
	if code := mv("editor", `{"day":"`+day+`","time":"16:00","reprice":true}`); code != http.StatusForbidden {
		t.Errorf("editor reprice: %d, want 403", code)
	}
	if code := mv("owner", `{"day":"`+day+`","time":"16:00","reprice":true}`); code != http.StatusConflict {
		t.Errorf("reprice of a paid booking: %d, want 409", code)
	}
	if code := mv("editor", `{"day":"`+day+`","time":"16:00"}`); code != http.StatusOK {
		t.Fatalf("into a free slot: %d, want 200", code)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND starts_at = $2::timestamptz AND price_cents = 5000`, r.booking, r.at(16, 0).Format(time.RFC3339)); n != 1 {
		t.Error("booking is not at 16:00 with its price")
	}
	if res := r.roomRig.hold(t, addCustomer(t, r.e, true), r.at(10, 0), 120); res.Reason != "ok" {
		t.Errorf("the old slot is not free: %q", res.Reason)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_audit WHERE action = 'room_move' AND ref_id = $1`, r.booking); n != 1 {
		t.Error("no audit row")
	}
	// A desk booking may change length, and the owner may reprice it.
	seed(t, r.e, `UPDATE cb_bookings SET source = 'desk', purchase_id = NULL WHERE id = $1`, r.booking)
	if code := mv("owner", `{"day":"`+day+`","time":"16:00","length":60,"reprice":true}`); code != http.StatusOK {
		t.Fatalf("desk booking reprice: %d", code)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND price_cents = 2500 AND ends_at = $2::timestamptz`, r.booking, r.at(17, 0).Format(time.RFC3339)); n != 1 {
		t.Error("not repriced to one hour")
	}
	if code, _ := adminPost(t, "/admin/room-bookings/{id}/move", roomPV(99999), asEditor, `{"day":"`+day+`","time":"16:00"}`); code != http.StatusNotFound {
		t.Errorf("unknown booking: %d, want 404", code)
	}
}

func TestRoomBookingCancelRefunds(t *testing.T) {
	cancel := func(r *roomCancelRig, u string, body string) (int, map[string]any) {
		user := asEditor
		if u == "owner" {
			user = asOwner
		}
		return adminPost(t, "/admin/room-bookings/{id}/cancel", roomPV(r.booking), user, body)
	}
	// In time: the card is refunded.
	r := newRoomCancelRig(t)
	if code, body := cancel(r, "editor", `{}`); code != http.StatusOK || body["refund"] != true {
		t.Fatalf("in time: %d %v", code, body)
	}
	if r.refunds() != 1 || count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state = 'done' AND refund_cents = 5000`, r.booking) != 1 {
		t.Errorf("refunds %d", r.refunds())
	}
	if code, _ := cancel(r, "editor", `{}`); code != http.StatusConflict {
		t.Errorf("again: %d, want 409", code)
	}
	// Late: an editor cannot refund; without refund it is a late cancel; the owner may refund.
	r = newRoomCancelRig(t)
	r.startsIn(t, "1 hour")
	if code, _ := cancel(r, "editor", `{"refund":true}`); code != http.StatusForbidden {
		t.Errorf("editor late refund: %d, want 403", code)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked'`, r.booking); n != 1 || r.refunds() != 0 {
		t.Error("the refused cancel changed something")
	}
	if code, body := cancel(r, "owner", `{"refund":true}`); code != http.StatusOK || body["refund"] != true || r.refunds() != 1 {
		t.Errorf("owner late refund: %d %v, %d refunds", code, body, r.refunds())
	}
	r = newRoomCancelRig(t)
	r.startsIn(t, "1 hour")
	if code, body := cancel(r, "editor", `{}`); code != http.StatusOK || body["refund"] != false || r.refunds() != 0 {
		t.Errorf("late without refund: %d %v", code, body)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'late_cancelled' AND refund_state IS NULL`, r.booking); n != 1 {
		t.Error("not a late cancel without refund")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_audit WHERE action = 'room_cancel' AND ref_id = $1`, r.booking); n != 1 {
		t.Error("no audit row")
	}
}

func TestRoomBookingPaidTwiceMakesOnePurchase(t *testing.T) {
	r := newRoomCheckoutRig(t)
	cust := addCustomer(t, r.e, true)
	_, body := adminPost(t, "/admin/rooms/{id}/book", roomPV(r.room), asEditor, phoneBody(cust, r.day.Format(dayLayout), "10:00", 120, "desk"))
	id := int64(body["booking_id"].(float64))
	pv := roomPV(id)
	if code, _ := adminPost(t, "/admin/room-bookings/{id}/paid", pv, asEditor, `{"method":"cash"}`); code != http.StatusOK {
		t.Fatalf("paid: %d", code)
	}
	_, again := adminPost(t, "/admin/room-bookings/{id}/paid", pv, asEditor, `{"method":"card"}`)
	if again["already"] != true {
		t.Errorf("second click: %v", again)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases p JOIN cb_bookings b ON b.purchase_id = p.id WHERE b.id = $1 AND p.product_id IS NULL AND p.amount_cents = 5000 AND p.method = 'cash' AND p.status = 'paid' AND p.customer_id = $2`, id, cust); n != 1 {
		t.Error("not one paid cash purchase of the booking's price")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_purchases WHERE product_id IS NULL`); n != 1 {
		t.Errorf("%d room purchases, want 1", n)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_audit WHERE action = 'room_paid' AND ref_id = $1`, id); n != 1 {
		t.Error("not one audit row")
	}
	// A card-paid booking is not paid at the desk; a bad method is refused.
	c := newRoomCancelRig(t)
	if code, _ := adminPost(t, "/admin/room-bookings/{id}/paid", roomPV(c.booking), asEditor, `{"method":"cash"}`); code != http.StatusConflict {
		t.Errorf("card booking: %d, want 409", code)
	}
	if code, _ := adminPost(t, "/admin/room-bookings/{id}/paid", pv, asEditor, `{"method":"gold"}`); code != http.StatusBadRequest {
		t.Errorf("bad method: %d, want 400", code)
	}
}
