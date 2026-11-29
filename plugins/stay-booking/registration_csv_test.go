package main

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// registerHost serves the guest rows makeRows returns (built once the fake host
// is installed, so they can be sealed) in keyset batches.
func registerHost(t *testing.T, settingsJSON string, makeRows func() []regRow) *checkinHost {
	t.Helper()
	h := newCheckinHost(t)
	h.settings = settingsJSON
	atDay(t, 2027, 6, 10)
	rows := makeRows()
	h.db = func(c call) (string, error) {
		if !strings.Contains(c.sql, "b.check_in = $1::date") {
			return "null", nil
		}
		after := c.args[1].(int64)
		var batch []regRow
		for _, r := range rows {
			if r.ID > after && len(batch) < regChunk {
				batch = append(batch, r)
			}
		}
		b, _ := json.Marshal(batch)
		return string(b), nil
	}
	return h
}

func esRow(id int64, opts ...func(*regRow)) regRow {
	sealed, _ := sealGuest(42, int(id), map[string]string{"sex": "female", "document_type": "passport", "document_no": secretDoc,
		"address_street": secretAddr, "address_town": "Cadiz", "address_postcode": "11001", "address_country": "Spain",
		"phone": "+34 600 000 000", "email": "marta@example.com"})
	r := regRow{ID: id, BookingID: 42, No: int(id), Code: "CA-4K7Q", Room: "Courtyard Double", CheckIn: "2027-06-12", CheckOut: "2027-06-15",
		FirstName: "Marta", Surname: "Lindqvist", Nationality: "Sweden", BirthDate: "1988-03-04", Sealed: sealed}
	for _, o := range opts {
		o(&r)
	}
	return r
}

func csvReq(role string, query map[string][]string) sdk.HTTPRequest {
	r := sdk.HTTPRequest{Method: "GET", Pattern: routeAdminCheckinCSV, Path: routeAdminCheckinCSV, Query: query}
	if role != "" {
		r.User = &sdk.HTTPUser{ID: "u1", Role: role}
	}
	return r
}

func parseCSV(t *testing.T, body string) [][]string {
	t.Helper()
	recs, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestCheckinExportOwnerGetsOpenedValues(t *testing.T) {
	h := registerHost(t, `{"checkin_preset":"es"}`, func() []regRow { return []regRow{esRow(1)} })
	res, err := serve(csvReq("owner", map[string][]string{"preset": {"es"}, "date": {"2027-06-12"}}))
	if err != nil || res.Status != 200 {
		t.Fatalf("%d %v %s", res.Status, err, res.Body)
	}
	if res.Headers["Content-Disposition"] != `attachment; filename="registration-es-2027-06-12.csv"` || !strings.HasPrefix(res.Headers["Content-Type"], "text/csv") {
		t.Errorf("headers %v", res.Headers)
	}
	recs := parseCSV(t, res.Body)
	if len(recs) != 2 {
		t.Fatalf("%d records", len(recs))
	}
	es, _ := presetFor("es")
	wantHead := append([]string{"code", "room", "check_in", "check_out"}, es.CSV...)
	if strings.Join(recs[0], ",") != strings.Join(wantHead, ",") {
		t.Errorf("header %v", recs[0])
	}
	row := map[string]string{}
	for i, k := range recs[0] {
		row[k] = recs[1][i]
	}
	if row["document_no"] != secretDoc || row["address_street"] != secretAddr || row["first_name"] != "Marta" || row["code"] != "CA-4K7Q" || row["birth_date"] != "1988-03-04" {
		t.Errorf("row %v", row)
	}
	if row["phone"] != "'+34 600 000 000" {
		t.Errorf("phone %q: a leading + is guarded against formulas", row["phone"])
	}
	if got := strings.Join(h.opened, " "); got != "checkin:42:1" {
		t.Errorf("open contexts %q", got)
	}
}

// An export leaves one log line with the preset, the date and the booking
// count, and nothing a guest typed.
func TestCheckinExportLogsOneLineWithoutValues(t *testing.T) {
	h := registerHost(t, `{"checkin_preset":"es"}`, func() []regRow {
		return []regRow{esRow(1), esRow(2), esRow(3, func(r *regRow) { r.BookingID = 43 })}
	})
	res, err := serve(csvReq("owner", map[string][]string{"preset": {"es"}, "date": {"2027-06-12"}}))
	if err != nil || res.Status != 200 {
		t.Fatalf("%d %v", res.Status, err)
	}
	if len(h.logs) != 1 || h.logs[0] != "checkin export preset=es date=2027-06-12 bookings=2" {
		t.Errorf("logs %q", h.logs)
	}
	for _, l := range h.logs {
		for _, v := range []string{secretDoc, secretAddr, "Marta", "Lindqvist", "marta@example.com", "600 000 000", "Cadiz"} {
			if strings.Contains(l, v) {
				t.Errorf("log %q holds %q", l, v)
			}
		}
	}
	h.logs = nil
	if res, _ := serve(csvReq("editor", nil)); res.Status != 403 || len(h.logs) != 0 {
		t.Errorf("a refused export logged %q", h.logs)
	}
}

func TestCheckinExportOwnerOnly(t *testing.T) {
	h := registerHost(t, `{"checkin_preset":"es"}`, func() []regRow { return []regRow{esRow(1)} })
	for _, role := range []string{"editor", "viewer", ""} {
		res, _ := serve(csvReq(role, nil))
		if res.Status != http.StatusForbidden || strings.Contains(res.Body, secretDoc) {
			t.Errorf("role %q: %d %s", role, res.Status, res.Body)
		}
	}
	if len(h.callsOf(sdk.FnDataOpen)) != 0 || len(h.callsOf(sdk.FnDBQuery)) != 0 {
		t.Error("a refused export read data")
	}
}

func TestCheckinExportUnavailableCells(t *testing.T) {
	registerHost(t, `{"checkin_preset":"es"}`, func() []regRow {
		return []regRow{
			esRow(1, func(r *regRow) { r.Deleted, r.Sealed, r.FirstName, r.Surname = true, "", "", "" }),
			esRow(2, func(r *regRow) { r.Sealed = "fake-seal:wrong" }),
			esRow(3, func(r *regRow) { r.Sealed = "" }), // never asked
		}
	})
	res, _ := serve(csvReq("owner", map[string][]string{"preset": {"es"}}))
	if res.Status != 200 {
		t.Fatalf("status %d", res.Status)
	}
	recs := parseCSV(t, res.Body)
	if len(recs) != 4 {
		t.Fatalf("%d records", len(recs))
	}
	col := func(rec []string, key string) string {
		for i, k := range recs[0] {
			if k == key {
				return rec[i]
			}
		}
		return "?"
	}
	for _, i := range []int{1, 2} {
		if col(recs[i], "document_no") != "unavailable" || col(recs[i], "email") != "unavailable" {
			t.Errorf("row %d: %v", i, recs[i])
		}
	}
	if col(recs[1], "first_name") != "" || col(recs[2], "first_name") != "Marta" {
		t.Error("non-sealed columns are not carried as they are")
	}
	if col(recs[3], "document_no") != "" {
		t.Errorf("a guest never asked shows %q", col(recs[3], "document_no"))
	}
}

func TestCheckinExportFormulaCells(t *testing.T) {
	registerHost(t, `{"checkin_preset":"basic"}`, func() []regRow {
		return []regRow{{ID: 1, BookingID: 42, No: 1, Code: "=1+1", Room: "@SUM(A1)", CheckIn: "2027-06-12", CheckOut: "2027-06-15",
			FirstName: "-2+3", Surname: "\tx", Nationality: "Sweden", BirthDate: "1988-03-04"}}
	})
	res, _ := serve(csvReq("owner", map[string][]string{"preset": {"basic"}}))
	recs := parseCSV(t, res.Body)
	if recs[1][0] != "'=1+1" || recs[1][1] != "'@SUM(A1)" || recs[1][4] != "'-2+3" || recs[1][5] != "'\tx" {
		t.Errorf("row %q", recs[1])
	}
}

func TestCheckinExportPresetFallbackAndDate(t *testing.T) {
	h := registerHost(t, `{"checkin_preset":"it"}`, func() []regRow { return nil })
	res, _ := serve(csvReq("owner", map[string][]string{"preset": {"fr"}, "date": {"junk"}}))
	if res.Status != 200 || !strings.Contains(res.Headers["Content-Disposition"], "registration-it-2027-06-10.csv") {
		t.Errorf("%d %v", res.Status, res.Headers)
	}
	if recs := parseCSV(t, res.Body); len(recs) != 1 {
		t.Errorf("empty day: %d records", len(recs))
	}
	h.settings = `{"checkin_preset":"off"}`
	if res, _ := serve(csvReq("owner", nil)); res.Status != http.StatusBadRequest {
		t.Errorf("preset off: %d", res.Status)
	}
}

func TestCheckinExportKeysetBatches(t *testing.T) {
	var rows []regRow
	for i := 1; i <= regChunk+5; i++ {
		rows = append(rows, regRow{ID: int64(i), BookingID: int64(i), No: 1, Code: "C" + strconv.Itoa(i), CheckIn: "2027-06-12", CheckOut: "2027-06-15"})
	}
	h := registerHost(t, `{"checkin_preset":"basic"}`, func() []regRow { return rows })
	res, _ := serve(csvReq("owner", map[string][]string{"preset": {"basic"}}))
	if recs := parseCSV(t, res.Body); len(recs) != len(rows)+1 {
		t.Errorf("%d records, want %d", len(recs), len(rows)+1)
	}
	qs := h.callsOf(sdk.FnDBQuery)
	if len(qs) != 2 || qs[1].args[1] != int64(regChunk) {
		t.Errorf("batches %d, second after %v", len(qs), qs[len(qs)-1].args)
	}
	for _, q := range qs {
		assertGuardWords(t, q.sql)
	}
}

func TestCheckinExportTooLarge(t *testing.T) {
	big := strings.Repeat("x", 78)
	var rows []regRow
	for i := 1; i <= 9000; i++ {
		rows = append(rows, regRow{ID: int64(i), BookingID: int64(i), No: 1, Code: big, Room: big, CheckIn: "2027-06-12", CheckOut: "2027-06-15", FirstName: big, Surname: big})
	}
	registerHost(t, `{"checkin_preset":"basic"}`, func() []regRow { return rows })
	res, _ := serve(csvReq("owner", map[string][]string{"preset": {"basic"}}))
	if res.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("status %d, %d bytes", res.Status, len(res.Body))
	}
	rows = rows[:0]
	for i := 1; i <= maxCSVRows+1; i++ {
		rows = append(rows, regRow{ID: int64(i), BookingID: int64(i), No: 1})
	}
	registerHost(t, `{"checkin_preset":"basic"}`, func() []regRow { return rows })
	if res, _ := serve(csvReq("owner", map[string][]string{"preset": {"basic"}})); res.Status != http.StatusRequestEntityTooLarge {
		t.Errorf("rows: status %d", res.Status)
	}
}

// The default read other parts may use, checkinStatusFor, carries a status
// word and nothing else; no preset field key reaches it.
func TestCheckinExportDefaultClean(t *testing.T) {
	h := newCheckinHost(t)
	h.db = func(c call) (string, error) {
		return `[{"id":1,"status":"done"},{"id":2,"status":"partial"}]`, nil
	}
	got, err := checkinStatusFor([]int64{1, 2, 3})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	for _, p := range presets {
		for _, f := range p.Fields {
			if strings.Contains(string(b), f.Key) {
				t.Errorf("status output holds the field key %s", f.Key)
			}
		}
	}
	for id, st := range got {
		if st != ckNone && st != ckPartial && st != ckDone {
			t.Errorf("booking %d status %q", id, st)
		}
	}
	for _, c := range h.callsOf(sdk.FnDBQuery) {
		if strings.Contains(c.sql, "fields_sealed") || strings.Contains(c.sql, "stay_checkin_guests") {
			t.Error("the status read touches guest rows")
		}
	}
}
