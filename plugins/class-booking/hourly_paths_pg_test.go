package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// A room booking and a product-less purchase show up wherever the customer's
// bookings and purchases are listed.
func TestRoomBookingInExportAndCustomerDetail(t *testing.T) {
	m := newRoomMailRig(t)
	res := getData(t, signedIn(t, m.e, m.cust).cookie)
	var doc struct {
		Bookings  []map[string]any `json:"bookings"`
		Purchases []map[string]any `json:"purchases"`
	}
	if err := json.Unmarshal([]byte(res.Body), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Bookings) != 1 || doc.Bookings[0]["class_name"] != "Canal Room" || doc.Bookings[0]["ends_at"] == nil {
		t.Errorf("export bookings %v", doc.Bookings)
	}
	if len(doc.Purchases) != 1 || doc.Purchases[0]["product"] != "Room booking" || doc.Purchases[0]["amount_cents"] != 5000.0 {
		t.Errorf("export purchases %v", doc.Purchases)
	}
	code, body := adminGet(t, "/admin/customers/{id}", map[string]string{"id": fmt.Sprint(m.cust)}, asEditor, nil)
	if code != http.StatusOK {
		t.Fatalf("%d %v", code, body)
	}
	bk, pu := body["bookings"].([]any), body["purchases"].([]any)
	if len(bk) != 1 || bk[0].(map[string]any)["class_name"] != "Canal Room" || len(pu) != 1 || pu[0].(map[string]any)["product"] != "Room booking" {
		t.Errorf("detail bookings %v purchases %v", bk, pu)
	}
	// The account's receipts list it too.
	acc := pagePG(t, m.e, m.cust, "/account", nil)
	if rc := acc["receipts"].([]map[string]any); len(rc) != 1 || rc[0]["product"] != "Room booking" {
		t.Errorf("receipts %v", rc)
	}
}

// Room bookings are not paid or cancelled through the class desk routes.
func TestRoomBookingDeskRoutesNotFound(t *testing.T) {
	m := newRoomMailRig(t)
	seed(t, m.e, `INSERT INTO cb_bookings (room_id, customer_id, starts_at, ends_at, status, source)
		VALUES ($1, $2, $3, $4, 'booked', 'desk')`, m.room, m.cust, m.at(15, 0), m.at(16, 0))
	desk := count(t, m.e, `SELECT max(id) FROM cb_bookings`)
	if code, _ := paid(t, desk, "cash"); code != http.StatusNotFound {
		t.Errorf("paid on a room booking: %d, want 404", code)
	}
	if code, _ := adminPost(t, "/admin/bookings/{id}/cancel", map[string]string{"id": fmt.Sprint(m.booking)}, asEditor, `{}`); code != http.StatusNotFound {
		t.Errorf("desk cancel on a room booking: %d, want 404", code)
	}
	if n := count(t, m.e, `SELECT count(*) FROM cb_bookings WHERE status = 'booked' AND purchase_id IS NULL AND id = $1`, desk); n != 1 {
		t.Error("the room booking changed")
	}
}

func TestRoomDeleteRefusedWithBooking(t *testing.T) {
	m := newRoomMailRig(t)
	id := map[string]string{"id": fmt.Sprint(m.room)}
	code, body := adminPost(t, "/admin/rooms/{id}/delete", id, asEditor, "")
	if code != http.StatusConflict || !strings.Contains(fmt.Sprint(body), "deactivate") {
		t.Errorf("room with a booking: %d %v, want 409", code, body)
	}
	// Only hours (and blocks) cascade away with the room.
	seed(t, m.e, `DELETE FROM cb_mail_queue`)
	seed(t, m.e, `DELETE FROM cb_bookings`)
	seed(t, m.e, `INSERT INTO cb_room_blocks (room_id, starts_at, ends_at) VALUES ($1, $2, $3)`, m.room, m.at(9, 0), m.at(10, 0))
	if code, _ := adminPost(t, "/admin/rooms/{id}/delete", id, asEditor, ""); code != http.StatusOK {
		t.Errorf("room with hours and blocks: %d, want 200", code)
	}
	if n := count(t, m.e, `SELECT count(*) FROM cb_room_hours`) + count(t, m.e, `SELECT count(*) FROM cb_room_blocks`); n != 0 {
		t.Errorf("%d hours or blocks left", n)
	}
}
