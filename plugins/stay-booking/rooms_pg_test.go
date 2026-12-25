package main

import "testing"

func homeRows(ids ...string) []map[string]any {
	var rows []map[string]any
	for _, id := range ids {
		rows = append(rows, roomRow(roomEntry{ID: id, Slug: "slug-" + id, Name: id, Status: "published", Attributes: map[string]any{"stay_kind": "entire_place"}}))
	}
	return rows
}

func syncHomes(t *testing.T, rows []map[string]any) {
	t.Helper()
	if err := upsertRooms(rows, false); err != nil {
		t.Fatal(err)
	}
	if err := keepHomeUnits(rows); err != nil {
		t.Fatal(err)
	}
}

// ISC-8: a home gets exactly one active unit, labelled with its slug, and a re-sync keeps it.
func TestPGHomeGetsOneUnit(t *testing.T) {
	e := openPG(t)
	rows := homeRows("h1")
	syncHomes(t, rows)
	syncHomes(t, rows)
	if n := count(t, e, `SELECT count(*) FROM stay_units WHERE room_type_id = 'h1' AND active AND label = 'slug-h1'`); n != 1 {
		t.Errorf("%d active units labelled slug-h1, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_units`); n != 1 {
		t.Errorf("%d units, want 1", n)
	}
	// An inactive lone unit is activated, not duplicated.
	seed(t, e, `UPDATE stay_units SET active = false`)
	syncHomes(t, rows)
	if n := count(t, e, `SELECT count(*) FROM stay_units WHERE active`); n != 1 {
		t.Errorf("%d active units after reactivation, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_units`); n != 1 {
		t.Errorf("%d units after reactivation, want 1", n)
	}
}

// ISC-9: extra units go inactive, except one with a night from today on.
func TestPGHomeExtraUnits(t *testing.T) {
	e := openPG(t)
	rows := homeRows("h1")
	if err := upsertRooms(rows, false); err != nil {
		t.Fatal(err)
	}
	for _, l := range []string{"u1", "u2", "u3"} {
		seed(t, e, `INSERT INTO stay_units (room_type_id, label) VALUES ('h1', $1)`, l)
	}
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, booking_id) SELECT id, current_date + 3, 1 FROM stay_units WHERE label = 'u2'`)
	syncHomes(t, rows)
	for label, want := range map[string]int64{"u1": 1, "u2": 1, "u3": 0} {
		if n := count(t, e, `SELECT count(*) FROM stay_units WHERE label = $1 AND active`, label); n != want {
			t.Errorf("unit %s active = %d, want %d", label, n, want)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM stay_units`); n != 3 {
		t.Errorf("%d units, want 3 (none deleted, none created)", n)
	}
	// Past nights do not keep a unit active.
	seed(t, e, `DELETE FROM stay_nights`)
	seed(t, e, `INSERT INTO stay_nights (unit_id, night, booking_id) SELECT id, current_date - 3, 1 FROM stay_units WHERE label = 'u2'`)
	syncHomes(t, rows)
	if n := count(t, e, `SELECT count(*) FROM stay_units WHERE label = 'u2' AND active`); n != 0 {
		t.Error("unit u2 with only past nights stayed active")
	}
}

func TestPGHomeLabelCollision(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO stay_room_types (id, slug, name) VALUES ('other', 'x', 'Other')`)
	seed(t, e, `INSERT INTO stay_units (room_type_id, label) VALUES ('other', 'slug-h1')`)
	syncHomes(t, homeRows("h1"))
	if n := count(t, e, `SELECT count(*) FROM stay_units WHERE room_type_id = 'h1' AND active AND label <> 'slug-h1' AND length(label) <= 20`); n != 1 {
		t.Errorf("%d units with a fallback label, want 1", n)
	}
}

// A room type is never given a unit, and an inactive home is skipped.
func TestPGSyncLeavesRoomsAlone(t *testing.T) {
	e := openPG(t)
	hotel := []map[string]any{roomRow(roomEntry{ID: "r1", Slug: "double", Name: "Double", Status: "published"})}
	if err := upsertRooms(hotel, false); err != nil {
		t.Fatal(err)
	}
	if err := keepHomeUnits(hotel); err != nil {
		t.Fatal(err)
	}
	draft := homeRows("h2")
	draft[0]["active"] = false
	syncHomes(t, draft)
	if n := count(t, e, `SELECT count(*) FROM stay_units`); n != 0 {
		t.Errorf("%d units for a room and a draft home, want 0", n)
	}
	// A home that turned back into a room keeps its unit untouched.
	syncHomes(t, homeRows("h1"))
	seed(t, e, `UPDATE stay_room_types SET stay_kind = 'room' WHERE id = 'h1'`)
	seed(t, e, `UPDATE stay_units SET active = false`)
	if err := keepHomeUnits(homeRows("h1")); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_units WHERE active`); n != 0 {
		t.Error("a room type's unit was activated")
	}
}
