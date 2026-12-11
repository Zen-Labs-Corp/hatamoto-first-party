package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestClientsCSVNoSealedFields(t *testing.T) {
	e, ana, bo := deskDay(t)
	addNote(t, e, clientOf(t, e, ana), "Brennan keeps a spare key")
	sealedTest, _ := sealClient(clientOf(t, e, bo), sealTest, "swelled up a bit")
	seed(t, e, `INSERT INTO sbk_test_records (client_id, service_id, tested_on, result, notes_sealed) VALUES ($1, 'cut', '2026-12-08', 'pass', $2)`, clientOf(t, e, bo), sealedTest)
	res := csvGet(t, "/admin/exports/clients.csv", asOwner, nil)
	if res.Status != http.StatusOK {
		t.Fatalf("export = %d %s", res.Status, res.Body)
	}
	for _, bad := range []string{"Brennan", "swelled", "fake-seal"} {
		if strings.Contains(res.Body, bad) {
			t.Errorf("the file holds %q", bad)
		}
	}
	recs := parseCSV(t, res.Body)
	if len(recs) != 3 || recs[1][1] != "Ana" || recs[2][1] != "Bo" || recs[1][2] != "ana@example.test" {
		t.Errorf("records = %q", recs)
	}
	if e.seal.openCalls() != 0 {
		t.Error("the export opened a sealed value")
	}
}

func TestExportAudits(t *testing.T) {
	e, _, _ := deskDay(t)
	csvGet(t, "/admin/exports/clients.csv", asOwner, nil)
	csvGet(t, "/admin/exports/bookings.csv", asOwner, nil)
	for _, w := range []string{"export_clients", "export_bookings"} {
		if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE action = $1 AND actor_role = 'owner' AND booking_id IS NULL AND client_id IS NULL`, w); n != 1 {
			t.Errorf("%d %s rows, want 1", n, w)
		}
	}
	// A refused editor writes nothing.
	csvGet(t, "/admin/exports/clients.csv", asEditor, nil)
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE action = 'export_clients'`); n != 1 {
		t.Errorf("%d export rows after an editor try, want 1", n)
	}
}

func TestBookingsCSVRange(t *testing.T) {
	e, ana, bo := deskDay(t)
	seed(t, e, `UPDATE sbk_bookings SET status = 'cancelled' WHERE id = $1`, bo)
	seed(t, e, `UPDATE sbk_bookings SET total_cents = 4550, paid_cents = 1000 WHERE id = $1`, ana)
	all := parseCSV(t, csvGet(t, "/admin/exports/bookings.csv", asOwner, nil).Body)
	if len(all) != 3 {
		t.Fatalf("%d records, want header and 2 rows", len(all))
	}
	row := all[1]
	if row[1] != "2027-01-15" || row[2] != "10:00" || row[3] != "11:00" || row[6] != "Ana" || row[7] != "Cut" || row[8] != "Priya" ||
		row[9] != "45.50" || row[10] != "10.00" || row[11] != "EUR" || row[4] != "confirmed" {
		t.Errorf("row = %q", row)
	}
	one := parseCSV(t, csvGet(t, "/admin/exports/bookings.csv", asOwner, map[string][]string{"from": {"2027-01-15"}, "to": {"2027-01-15"}}).Body)
	if len(one) != 3 {
		t.Errorf("the day's range = %d records, want 3", len(one))
	}
	none := parseCSV(t, csvGet(t, "/admin/exports/bookings.csv", asOwner, map[string][]string{"from": {"2027-01-16"}}).Body)
	if len(none) != 1 {
		t.Errorf("a later range = %d records, want the header only", len(none))
	}
}

func TestExportKeysetBatches(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO sbk_clients (name) SELECT 'Client ' || g FROM generate_series(1, 1203) g`)
	recs := parseCSV(t, csvGet(t, "/admin/exports/clients.csv", asOwner, nil).Body)
	if len(recs) != 1204 || recs[1203][1] != "Client 1203" {
		t.Errorf("%d records, last %q, want 1204 and Client 1203", len(recs), recs[len(recs)-1])
	}
}
