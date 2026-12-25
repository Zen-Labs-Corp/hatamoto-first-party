package main

import "testing"

// claim runs the room-sync claim once.
func claim(t *testing.T) bool {
	t.Helper()
	var due bool
	if err := dbJSON(claimRoomSyncSQL, &due); err != nil {
		t.Fatal(err)
	}
	return due
}

// TestPGRoomSyncClaim: the window is taken once, 10 minutes with rooms mirrored
// and 1 minute while the catalogue is empty.
func TestPGRoomSyncClaim(t *testing.T) {
	e := openPG(t)
	if !claim(t) {
		t.Fatal("first claim failed")
	}
	if claim(t) {
		t.Error("second claim inside the window succeeded")
	}
	age := func(interval string) {
		seed(t, e, `UPDATE stay_meta SET value = (now() - interval '`+interval+`')::text WHERE key = 'rooms_synced_at'`)
	}
	age("30 seconds")
	if claim(t) {
		t.Error("empty catalogue: claim after 30 seconds succeeded")
	}
	age("2 minutes")
	if !claim(t) {
		t.Error("empty catalogue: claim after 2 minutes failed")
	}
	seed(t, e, `INSERT INTO stay_room_types (id, name) VALUES ('double', 'Double')`)
	age("2 minutes")
	if claim(t) {
		t.Error("with rooms: claim after 2 minutes succeeded")
	}
	age("11 minutes")
	if !claim(t) {
		t.Error("with rooms: claim after 11 minutes failed")
	}
	if n := count(t, e, `SELECT count(*) FROM stay_meta WHERE key = 'rooms_synced_at'`); n != 1 {
		t.Errorf("%d stamp rows", n)
	}
}

// TestPGHotelPlanCheck: the keyless check sees only an active pay at hotel plan.
func TestPGHotelPlanCheck(t *testing.T) {
	e := openPG(t)
	check := func(want bool, why string) {
		t.Helper()
		got, err := hasHotelPlan()
		if err != nil || got != want {
			t.Errorf("%s: got %v, %v want %v", why, got, err, want)
		}
	}
	check(false, "no plan")
	seed(t, e, `INSERT INTO stay_rate_plans (code, name, payment_mode) VALUES ('flex', 'Flex', 'full')`)
	check(false, "card plan only")
	seed(t, e, `INSERT INTO stay_rate_plans (code, name, payment_mode, active) VALUES ('hotel', 'Pay at hotel', 'pay_at_hotel', false)`)
	check(false, "inactive pay at hotel plan")
	seed(t, e, `UPDATE stay_rate_plans SET active = true WHERE code = 'hotel'`)
	check(true, "active pay at hotel plan")
}

// TestPGCheckinSecrets: the check-in link lookup returns the signing inputs of
// the asked bookings only, and an empty map for none.
func TestPGCheckinSecrets(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO stay_bookings (id, code, secret, pay_code, status, room_type_id, check_in, check_out, adults, guest_name, site_origin)
VALUES (7, 'CA-4K7Q', '0123456789abcdef0123456789abcdef', 'paycode-0007', 'confirmed', 'double', '2027-06-12', '2027-06-15', 2, 'Marta', 'https://hotel.example'),
       (8, 'CA-4K7R', 'fedcba9876543210fedcba9876543210', 'paycode-0008', 'cancelled', 'double', '2027-07-01', '2027-07-03', 2, 'Luca', '')`)
	got, err := checkinSecrets([]int64{7, 99})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if r := got[7]; r.Secret != "0123456789abcdef0123456789abcdef" || r.Origin != "https://hotel.example" || r.Status != "confirmed" || r.CheckOut != "2027-06-15" {
		t.Errorf("row = %+v", r)
	}
	if got, err := checkinSecrets([]int64{7, 8}); err != nil || len(got) != 2 || got[8].Status != "cancelled" {
		t.Errorf("two bookings: %+v, %v", got, err)
	}
	if got, err := checkinSecrets(nil); err != nil || len(got) != 0 {
		t.Errorf("none: %+v, %v", got, err)
	}
}

// TestPGMinNightlyHotelOnly: the from price counts only pay at hotel plans
// when asked to.
func TestPGMinNightlyHotelOnly(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO stay_room_types (id, name, max_adults) VALUES ('double', 'Double', 2)`)
	seed(t, e, `INSERT INTO stay_rate_plans (id, code, name, payment_mode) VALUES (1, 'flex', 'Flex', 'full'), (2, 'hotel', 'Pay at hotel', 'pay_at_hotel')`)
	seed(t, e, `INSERT INTO stay_prices (rate_plan_id, room_type_id, adults, cents) VALUES (1, 'double', 2, 9000), (2, 'double', 2, 12000)`)
	price := func(hotelOnly bool) (int64, bool) {
		t.Helper()
		c, ok, err := minNightly("double", settings{PricesIncludeTax: true}, hotelOnly)
		if err != nil {
			t.Fatal(err)
		}
		return c, ok
	}
	if c, ok := price(false); !ok || c != 9000 {
		t.Errorf("all plans: %d %v", c, ok)
	}
	if c, ok := price(true); !ok || c != 12000 {
		t.Errorf("hotel only: %d %v", c, ok)
	}
	seed(t, e, `UPDATE stay_rate_plans SET active = false WHERE id = 2`)
	if c, ok := price(true); ok {
		t.Errorf("hotel only with the plan inactive: %d", c)
	}
}

// TestPGRoomSyncKind: stay_kind is mirrored from the entry, turnover_nights is
// owned by the admin and survives a re-sync.
func TestPGRoomSyncKind(t *testing.T) {
	e := openPG(t)
	home := roomEntry{ID: "h1", Slug: "cabin", Name: "Cabin", Status: "published", Attributes: map[string]any{"stay_kind": "entire_place"}}
	hotel := roomEntry{ID: "r1", Slug: "double", Name: "Double", Status: "published"}
	rows := []map[string]any{roomRow(home), roomRow(hotel)}
	if err := upsertRooms(rows, true); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_room_types WHERE (id = 'h1' AND stay_kind = 'entire_place') OR (id = 'r1' AND stay_kind = 'room')`); n != 2 {
		t.Fatalf("%d rows with the expected stay_kind, want 2", n)
	}
	seed(t, e, `UPDATE stay_room_types SET turnover_nights = 2 WHERE id = 'h1'`)
	if err := upsertRooms(rows, true); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT turnover_nights FROM stay_room_types WHERE id = 'h1'`); n != 2 {
		t.Errorf("turnover_nights = %d after a re-sync, want 2", n)
	}
	home.Attributes = nil
	if err := upsertRooms([]map[string]any{roomRow(home)}, false); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_room_types WHERE id = 'h1' AND stay_kind = 'room'`); n != 1 {
		t.Error("a home whose entry lost stay_kind stays a home")
	}
}

// TestPGAllHomes: the home page is a LodgingBusiness only when the site has
// active room types and every one of them is a whole home.
func TestPGAllHomes(t *testing.T) {
	e := openPG(t)
	if allHomes() {
		t.Error("no room types: all_homes")
	}
	seed(t, e, `INSERT INTO stay_room_types (id, name, stay_kind) VALUES ('cabin', 'Larch Cabin', 'entire_place')`)
	if !allHomes() {
		t.Error("one home: not all_homes")
	}
	seed(t, e, `INSERT INTO stay_room_types (id, name) VALUES ('double', 'Double')`)
	if allHomes() {
		t.Error("a room beside a home: all_homes")
	}
	seed(t, e, `UPDATE stay_room_types SET active = false WHERE id = 'double'`)
	if !allHomes() {
		t.Error("inactive room ignored: expected all_homes")
	}
}
