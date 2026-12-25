package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// pgWithSeal keeps the real database host and answers data.seal / data.open
// with the fake seal of the check-in tests.
func pgWithSeal(t *testing.T) {
	t.Helper()
	db := callHost
	fake := newCheckinHost(t)
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnDataSeal || fn == sdk.FnDataOpen {
			return fake.call(fn, args, out)
		}
		return db(fn, args, out)
	}
	t.Cleanup(func() { callHost = db })
}

// sealedStayRow reads the two sealed columns of a home, "" for NULL.
func sealedStayRow(t *testing.T, e *pgEnvT, id string) (code, wifi string) {
	t.Helper()
	in, err := readStayInfo(id)
	if err != nil || in == nil {
		t.Fatalf("read %s: %v, %v", id, in, err)
	}
	return in.AccessCodeSealed, in.WifiPasswordSealed
}

func TestStayInfoPGUpsertKeepsAndClears(t *testing.T) {
	e := openPG(t)
	pgWithSeal(t)
	seed(t, e, `INSERT INTO stay_room_types (id, name, stay_kind) VALUES ('h1', 'Larch Cabin', 'entire_place'), ('r1', 'Double', 'room')`)

	code, err := sealStayField("h1", stayFieldAccessCode, "4819")
	if err != nil {
		t.Fatal(err)
	}
	wifi, err := sealStayField("h1", stayFieldWifiPassword, "pine-cone")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := hasStayInfo("h1"); ok || err != nil {
		t.Fatalf("has before save = %v, %v", ok, err)
	}
	in := stayInfo{RoomTypeID: "h1", Address: "1 Larch Lane", ArrivalWindow: "16:00-20:00", Directions: "Turn left", WifiName: "Larch", AccessCodeSealed: code, WifiPasswordSealed: wifi}
	if found, err := saveStayInfo(in, false, false); !found || err != nil {
		t.Fatalf("save = %v, %v", found, err)
	}
	gotCode, gotWifi := sealedStayRow(t, e, "h1")
	if gotCode != code || gotWifi != wifi {
		t.Fatalf("sealed columns = %q, %q", gotCode, gotWifi)
	}
	if strings.Contains(gotCode, "4819") || strings.Contains(gotWifi, "pine-cone") {
		t.Error("a column holds plaintext")
	}
	if n := count(t, e, `SELECT count(*) FROM stay_info WHERE access_code_sealed LIKE '%4819%' OR wifi_password_sealed LIKE '%pine-cone%'`); n != 0 {
		t.Errorf("%d rows hold plaintext", n)
	}
	if ok, err := hasStayInfo("h1"); !ok || err != nil {
		t.Errorf("has after save = %v, %v", ok, err)
	}

	// NULL keeps both stored secrets while the text fields change.
	in.Address, in.AccessCodeSealed, in.WifiPasswordSealed = "2 Larch Lane", "", ""
	if found, err := saveStayInfo(in, false, false); !found || err != nil {
		t.Fatalf("keep save = %v, %v", found, err)
	}
	if c, w := sealedStayRow(t, e, "h1"); c != code || w != wifi {
		t.Errorf("secrets after keep = %q, %q", c, w)
	}
	if row, _ := readStayInfo("h1"); row.Address != "2 Larch Lane" {
		t.Errorf("address = %q", row.Address)
	}

	// A clear flag removes one secret and keeps the other.
	if found, err := saveStayInfo(in, true, false); !found || err != nil {
		t.Fatalf("clear save = %v, %v", found, err)
	}
	if c, w := sealedStayRow(t, e, "h1"); c != "" || w != wifi {
		t.Errorf("secrets after clear = %q, %q", c, w)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_info WHERE access_code_sealed IS NULL`); n != 1 {
		t.Errorf("cleared code is not NULL (%d)", n)
	}
}

func TestStayInfoPGRefusesRoom(t *testing.T) {
	e := openPG(t)
	pgWithSeal(t)
	seed(t, e, `INSERT INTO stay_room_types (id, name, stay_kind) VALUES ('r1', 'Double', 'room')`)
	found, err := saveStayInfo(stayInfo{RoomTypeID: "r1", Address: "x"}, false, false)
	if err != nil || found {
		t.Fatalf("save on a room = %v, %v", found, err)
	}
	found, err = saveStayInfo(stayInfo{RoomTypeID: "nope", Address: "x"}, false, false)
	if err != nil || found {
		t.Fatalf("save on an unknown id = %v, %v", found, err)
	}
	if n := count(t, e, `SELECT count(*) FROM stay_info`); n != 0 {
		t.Errorf("%d rows stored", n)
	}
}
