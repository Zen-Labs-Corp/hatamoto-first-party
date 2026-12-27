package main

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// roomCancelRig is a room booking (2 h at 25.00) paid by card, booked.
type roomCancelRig struct {
	*roomCheckoutRig
	booking int64
	pur     int64
}

func newRoomCancelRig(t *testing.T) *roomCancelRig {
	t.Helper()
	r := &roomCancelRig{roomCheckoutRig: newRoomCheckoutRig(t)}
	r.st.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"200", `{"id":"re_room1"}`}
	hold := r.roomRig.hold(t, r.cust.id, r.at(10, 0), 120)
	if hold.Reason != "ok" {
		t.Fatalf("%+v", hold)
	}
	r.booking, r.pur = hold.BookingID, hold.PurchaseID
	seed(t, r.e, `UPDATE cb_purchases SET status = 'paid', paid_at = now(), stripe_payment_intent_id = 'pi_room1' WHERE id = $1`, r.pur)
	seed(t, r.e, `UPDATE cb_bookings SET status = 'booked', hold_expires_at = NULL WHERE id = $1`, r.booking)
	return r
}

// startsIn moves the booking to start in the given interval.
func (r *roomCancelRig) startsIn(t *testing.T, interval string) {
	t.Helper()
	seed(t, r.e, `UPDATE cb_bookings SET starts_at = now() + $1::interval, ends_at = now() + $1::interval + interval '2 hours' WHERE id = $2`, interval, r.booking)
}

func (r *roomCancelRig) cancel(c *pgCustomer, extra url.Values) sdk.HTTPResponse {
	f := url.Values{"room_booking": {strconv.FormatInt(r.booking, 10)}}
	for k, v := range extra {
		f[k] = v
	}
	return c.post("/cancel", f)
}

func (r *roomCancelRig) refunds() int {
	n := 0
	for _, c := range r.st.calls {
		if strings.HasSuffix(c.url, "/v1/refunds") {
			n++
		}
	}
	return n
}

func TestRoomCancelInTimeRefundsCard(t *testing.T) {
	r := newRoomCancelRig(t)
	if res := r.cancel(r.cust, nil); res.Status != http.StatusSeeOther || res.Headers["Location"] != "/account" {
		t.Fatalf("cancel: %d %q", res.Status, res.Headers["Location"])
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state = 'done' AND refund_cents = 5000`, r.booking); n != 1 {
		t.Error("booking is not cancelled with the full amount refunded")
	}
	if r.refunds() != 1 {
		t.Errorf("%d refunds, want 1", r.refunds())
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'cancelled' AND ref_id = $1`, r.booking); n != 1 {
		t.Error("no cancelled mail queued")
	}
	// A replay changes nothing and refunds nothing more.
	r.cancel(r.cust, nil)
	if r.refunds() != 1 {
		t.Errorf("%d refunds after a replay", r.refunds())
	}
	// The slot is free again.
	if res := r.roomRig.hold(t, addCustomer(t, r.e, true), r.at(10, 0), 120); res.Reason != "ok" {
		t.Errorf("slot after cancel: %q", res.Reason)
	}
}

func TestRoomCancelRefundFailureStaysDue(t *testing.T) {
	r := newRoomCancelRig(t)
	r.st.answers["POST https://api.stripe.com/v1/refunds"] = [2]string{"500", `{"error":{"message":"down"}}`}
	r.cancel(r.cust, nil)
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state = 'due' AND refund_cents = 5000`, r.booking); n != 1 {
		t.Error("the cancel is not done with a due refund")
	}
}

func TestRoomCancelLate(t *testing.T) {
	r := newRoomCancelRig(t)
	r.startsIn(t, "2 hours")
	seed(t, r.e, `UPDATE cb_room_hours SET cancel_window_hours = 24 WHERE room_id = $1`, r.room)
	r.cancel(r.cust, nil)
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked' AND refund_state IS NULL`, r.booking); n != 1 {
		t.Fatal("a late cancel without late=1 changed the booking")
	}
	r.cancel(r.cust, url.Values{"late": {"1"}})
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'late_cancelled' AND refund_state IS NULL AND refund_cents IS NULL`, r.booking); n != 1 {
		t.Error("the late cancel is not late_cancelled without a refund")
	}
	if r.refunds() != 0 {
		t.Error("a late cancel was refunded")
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_mail_queue WHERE kind = 'late_cancel' AND ref_id = $1`, r.booking); n != 1 {
		t.Error("no late cancel mail queued")
	}
}

func TestRoomCancelOwnWindowOverridesSetting(t *testing.T) {
	r := newRoomCancelRig(t)
	r.startsIn(t, "30 hours")
	// The setting's window (default 12 h) says in time; the room's own 48 h says late.
	seed(t, r.e, `UPDATE cb_room_hours SET cancel_window_hours = 48 WHERE room_id = $1`, r.room)
	r.cancel(r.cust, nil)
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked'`, r.booking); n != 1 {
		t.Fatal("the room's window did not make it late")
	}
	seed(t, r.e, `UPDATE cb_room_hours SET cancel_window_hours = 1 WHERE room_id = $1`, r.room)
	r.cancel(r.cust, nil)
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state = 'done'`, r.booking); n != 1 {
		t.Error("the room's short window did not make it in time")
	}
}

func TestRoomCancelRefusals(t *testing.T) {
	r := newRoomCancelRig(t)
	other := signedIn(t, r.e, addCustomer(t, r.e, true))
	r.cancel(other, nil)
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked'`, r.booking); n != 1 {
		t.Error("another customer cancelled the booking")
	}
	if res := r.cancel(r.cust, url.Values{"csrf": {"nope"}}); res.Status != http.StatusForbidden {
		t.Errorf("bad csrf: %d", res.Status)
	}
	if res := r.cancel(r.cust, url.Values{"room_booking": {"abc"}}); res.Status != http.StatusBadRequest {
		t.Errorf("bad id: %d", res.Status)
	}
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'booked'`, r.booking); n != 1 {
		t.Error("a refused post changed the booking")
	}
	// A desk-paid booking is cancelled in time and nothing goes to the card.
	seed(t, r.e, `UPDATE cb_purchases SET method = 'cash' WHERE id = $1`, r.pur)
	r.cancel(r.cust, nil)
	if n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state IS NULL`, r.booking); n != 1 || r.refunds() != 0 {
		t.Error("a desk-paid cancel refunded or did not cancel")
	}
}

func TestAccountRoomRows(t *testing.T) {
	r := newRoomCancelRig(t)
	acc := pagePG(t, r.e, r.cust.id, "/account", nil)
	up, _ := acc["upcoming"].([]map[string]any)
	if len(up) != 1 {
		t.Fatalf("upcoming %v", up)
	}
	row := up[0]
	want := "Canal Room · " + r.at(10, 0).Format("Mon 2 Jan 15:04") + " to 12:00"
	if row["title"] != want || row["room_booking"] != true || row["booking"] != strconv.FormatInt(r.booking, 10) || row["late"] != false {
		t.Errorf("row %v, want title %q", row, want)
	}
	if rule, _ := row["rule"].(string); !strings.HasPrefix(rule, "Free to cancel until ") {
		t.Errorf("rule %q", rule)
	}
	if _, ok := row["paid_note"]; ok {
		t.Error("a card-paid booking shows the desk note")
	}
	seed(t, r.e, `UPDATE cb_purchases SET method = 'cash' WHERE id = $1`, r.pur)
	acc = pagePG(t, r.e, r.cust.id, "/account", nil)
	if row = acc["upcoming"].([]map[string]any)[0]; row["paid_note"] != "Paid at the desk: ask us about a refund." {
		t.Errorf("desk row %v", row)
	}
	r.startsIn(t, "1 hour")
	acc = pagePG(t, r.e, r.cust.id, "/account", nil)
	if row = acc["upcoming"].([]map[string]any)[0]; row["late"] != true || row["rule"] != "Cancelling now is late: no refund." {
		t.Errorf("late row %v", row)
	}
	// Past room bookings show with the room name.
	seed(t, r.e, `UPDATE cb_bookings SET starts_at = now() - interval '5 hours', ends_at = now() - interval '3 hours' WHERE id = $1`, r.booking)
	acc = pagePG(t, r.e, r.cust.id, "/account", nil)
	past := acc["past"].([]map[string]any)
	if len(past) != 1 || past[0]["class"] != "Canal Room" || past[0]["status"] != "Booked" {
		t.Errorf("past %v", past)
	}
}

func TestAccountRoomRowRenders(t *testing.T) {
	r := newRoomCancelRig(t)
	r.startsIn(t, "1 hour")
	acc := pagePG(t, r.e, r.cust.id, "/account", nil)
	html := renderSection(t, "class_account", acc)
	for _, want := range []string{"Canal Room · ", "Cancelling now is late: no refund.", `action="/p/class-booking/cancel"`,
		`name="room_booking" value="` + strconv.FormatInt(r.booking, 10) + `"`, `name="late" value="1"`, `name="csrf"`, "Cancel booking"} {
		if !strings.Contains(html, want) {
			t.Errorf("account lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "<dialog") {
		t.Error("dialog element")
	}
}

// A room without its own window follows room_cancel_window_hours, not the
// class setting, for the customer cancel, the staff cancel and the account line.
func TestRoomCancelFallbackIsTheRoomSetting(t *testing.T) {
	cases := []struct {
		name, settings string
		in             string
		wantCancelled  bool
	}{
		{"class window longer", `"cancel_window_hours":48,"room_cancel_window_hours":24`, "30 hours", true},
		{"class window shorter", `"cancel_window_hours":12,"room_cancel_window_hours":24`, "20 hours", false},
	}
	for _, c := range cases {
		for _, staff := range []bool{false, true} {
			r := newRoomCancelRig(t)
			r.e.settings = strings.Replace(r.e.settings, "{", "{"+c.settings+",", 1)
			seed(t, r.e, `UPDATE cb_room_hours SET cancel_window_hours = NULL WHERE room_id = $1`, r.room)
			r.startsIn(t, c.in)
			if staff {
				adminPost(t, "/admin/room-bookings/{id}/cancel", roomPV(r.booking), asEditor, `{}`)
			} else {
				r.cancel(r.cust, nil)
			}
			n := count(t, r.e, `SELECT count(*) FROM cb_bookings WHERE id = $1 AND status = 'cancelled' AND refund_state = 'done'`, r.booking)
			if (n == 1) != c.wantCancelled {
				t.Errorf("%s (staff %v): refunded cancel = %d, want %v", c.name, staff, n, c.wantCancelled)
			}
		}
	}
}

func TestRoomAccountRuleUsesRoomSetting(t *testing.T) {
	s := settings{CancelWindowHours: 1, RoomCancelWindowHours: 24, Loc: time.UTC}
	row := map[string]any{}
	roomUpcomingRow(row, 1, "Room", time.Now().Add(10*time.Hour), time.Now().Add(12*time.Hour), "booked", nil, false, s, &customerSession{}, nil)
	if row["late"] != true {
		t.Error("the account line used the class window")
	}
}
