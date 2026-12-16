package main

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func setupPost(t *testing.T, kind, body string) (int, map[string]any) {
	t.Helper()
	return adminPost(t, "/admin/setup/{kind}", map[string]string{"kind": kind}, asEditor, body)
}

func setupDelete(t *testing.T, kind string, id int64) (int, map[string]any) {
	t.Helper()
	pv := map[string]string{"kind": kind, "id": strconv.FormatInt(id, 10)}
	return adminPost(t, "/admin/setup/{kind}/{id}/delete", pv, asEditor, "")
}

// setupRows lists a kind through the plugin.
func setupRows(t *testing.T, kind string) []map[string]any {
	t.Helper()
	res, err := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/setup/{kind}", PathValues: map[string]string{"kind": kind}, User: asEditor})
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("list %s = %d %q %v", kind, res.Status, res.Body, err)
	}
	var out struct {
		Rows []map[string]any `json:"rows"`
	}
	if err := jsonInto(res.Body, &out); err != nil {
		t.Fatal(err)
	}
	return out.Rows
}

// mustSave posts a row, expects 200 and returns the new id.
func mustSave(t *testing.T, kind, body string) int64 {
	t.Helper()
	code, resp := setupPost(t, kind, body)
	id, _ := resp["id"].(float64)
	if code != http.StatusOK || id < 1 {
		t.Fatalf("save %s %s = %d %v", kind, body, code, resp)
	}
	return int64(id)
}

func wantCode(t *testing.T, what string, got, want int) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %d, want %d", what, got, want)
	}
}

// A null walkin_pct is stored as NULL (use the setting) and a 0 stays 0.
func TestPGServiceWalkinDefault(t *testing.T) {
	openPG(t)
	svc := func(name, walkin string) string {
		return `{"name":"` + name + `","weekdays":[1],"first_seating":"12:00","last_seating":"14:00","turn_1_2":90,"turn_3_4":90,"turn_5_6":120,"turn_7_plus":120,"pacing_covers":0,"mode":"tables","covers_cap":null` + walkin + `}`
	}
	mustSave(t, "services", svc("Null", `,"walkin_pct":null`))
	mustSave(t, "services", svc("Absent", ``))
	mustSave(t, "services", svc("Zero", `,"walkin_pct":0`))
	mustSave(t, "services", svc("Ten", `,"walkin_pct":10`))
	got := map[string]any{}
	for _, r := range setupRows(t, "services") {
		got[r["name"].(string)] = r["walkin_pct"]
	}
	want := map[string]any{"Null": nil, "Absent": nil, "Zero": 0.0, "Ten": 10.0}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("walkin_pct = %v, want %v", got, want)
	}
	code, _ := setupPost(t, "services", svc("Big", `,"walkin_pct":101`))
	wantCode(t, "walkin_pct 101", code, http.StatusBadRequest)
}

// A list holds its limit and says when rows are left out.
func TestPGListTruncated(t *testing.T) {
	openPG(t)
	limit := setupKinds["areas"].limit
	for i := 0; i <= limit; i++ {
		mustSave(t, "areas", fmt.Sprintf(`{"name":"A%03d","code":"a%03d"}`, i, i))
	}
	res, err := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/setup/{kind}", PathValues: map[string]string{"kind": "areas"}, User: asEditor})
	var out struct {
		Rows      []any `json:"rows"`
		Truncated bool  `json:"truncated"`
	}
	if err != nil || res.Status != http.StatusOK || jsonInto(res.Body, &out) != nil || len(out.Rows) != limit || !out.Truncated {
		t.Fatalf("list of %d areas = %d, %d rows, truncated %v, %v", limit+1, res.Status, len(out.Rows), out.Truncated, err)
	}
}

func TestPGSetupRoundTrip(t *testing.T) {
	e := openPG(t)

	// Services.
	lunch := `{"name":"Lunch","weekdays":[7,2,3,4,5,6],"first_seating":"12:00","last_seating":"14:30","turn_1_2":90,"turn_3_4":90,"turn_5_6":120,"turn_7_plus":120,"pacing_covers":12,"mode":"tables","covers_cap":null,"walkin_pct":0}`
	lunchID := mustSave(t, "services", lunch)
	rows := setupRows(t, "services")
	if len(rows) != 1 || rows[0]["name"] != "Lunch" || !reflect.DeepEqual(rows[0]["weekdays"], []any{2.0, 3.0, 4.0, 5.0, 6.0, 7.0}) || rows[0]["mode"] != "tables" {
		t.Fatalf("services list = %v", rows)
	}
	covers := strings.Replace(strings.Replace(lunch, `"mode":"tables","covers_cap":null`, `"mode":"covers","covers_cap":20`, 1), `{"name"`, `{"id":`+strconv.FormatInt(lunchID, 10)+`,"name"`, 1)
	if got := mustSave(t, "services", covers); got != lunchID {
		t.Errorf("update returned id %d, want %d", got, lunchID)
	}
	if rows = setupRows(t, "services"); len(rows) != 1 || rows[0]["mode"] != "covers" || rows[0]["covers_cap"] != 20.0 {
		t.Fatalf("services after update = %v", rows)
	}
	code, _ := setupPost(t, "services", lunch)
	wantCode(t, "duplicate service name", code, http.StatusConflict)
	code, _ = setupPost(t, "services", `{"id":999999,"name":"Ghost","weekdays":[1],"first_seating":"12:00","last_seating":"13:00","turn_1_2":60,"turn_3_4":60,"turn_5_6":60,"turn_7_plus":60,"pacing_covers":0,"mode":"tables","covers_cap":null,"walkin_pct":0}`)
	wantCode(t, "update of a missing service", code, http.StatusNotFound)

	// Areas.
	inside := mustSave(t, "areas", `{"name":"Inside","code":"inside"}`)
	mustSave(t, "areas", `{"name":"Terrace","code":"terrace","online":false}`)
	code, _ = setupPost(t, "areas", `{"name":"Other","code":"inside"}`)
	wantCode(t, "duplicate area code", code, http.StatusConflict)
	code, _ = setupPost(t, "areas", `{"name":"Inside","code":"other"}`)
	wantCode(t, "duplicate area name", code, http.StatusConflict)
	if rows = setupRows(t, "areas"); len(rows) != 2 || rows[0]["name"] != "Inside" || rows[0]["online"] != true || rows[1]["online"] != false {
		t.Fatalf("areas list = %v", rows)
	}

	// Tables.
	area := strconv.FormatInt(inside, 10)
	t1 := mustSave(t, "tables", `{"label":"T1","area_id":`+area+`,"min_seats":2,"max_seats":2}`)
	t2 := mustSave(t, "tables", `{"label":"T2","area_id":`+area+`,"min_seats":2,"max_seats":4}`)
	t3 := mustSave(t, "tables", `{"label":"T3","area_id":`+area+`,"min_seats":2,"max_seats":4}`)
	code, _ = setupPost(t, "tables", `{"label":"T4","area_id":999999,"min_seats":1,"max_seats":2}`)
	wantCode(t, "table in an unknown area", code, http.StatusBadRequest)
	code, _ = setupPost(t, "tables", `{"label":"T1","area_id":`+area+`,"min_seats":1,"max_seats":2}`)
	wantCode(t, "duplicate table label", code, http.StatusConflict)
	if rows = setupRows(t, "tables"); len(rows) != 3 || rows[0]["label"] != "T1" || rows[2]["label"] != "T3" {
		t.Fatalf("tables list = %v", rows)
	}

	// Combinations: the table set changes in one statement.
	id := func(n int64) string { return strconv.FormatInt(n, 10) }
	combo := mustSave(t, "combos", `{"table_ids":[`+id(t3)+`,`+id(t2)+`],"min_seats":5,"max_seats":6}`)
	if rows = setupRows(t, "combos"); len(rows) != 1 || !reflect.DeepEqual(rows[0]["table_ids"], []any{float64(t2), float64(t3)}) {
		t.Fatalf("combos list = %v", rows)
	}
	if got := mustSave(t, "combos", `{"id":`+id(combo)+`,"table_ids":[`+id(t3)+`,`+id(t1)+`],"min_seats":4,"max_seats":6}`); got != combo {
		t.Errorf("combo update returned id %d, want %d", got, combo)
	}
	if rows = setupRows(t, "combos"); len(rows) != 1 || !reflect.DeepEqual(rows[0]["table_ids"], []any{float64(t1), float64(t3)}) || rows[0]["min_seats"] != 4.0 {
		t.Fatalf("combos after update = %v", rows)
	}
	code, _ = setupPost(t, "combos", `{"table_ids":[`+id(t1)+`,999999],"min_seats":2,"max_seats":4}`)
	wantCode(t, "combo with an unknown table", code, http.StatusBadRequest)
	if n := count(t, e, `SELECT count(*) FROM tb_combos`); n != 1 {
		t.Errorf("%d combos after a refused save, want 1", n)
	}

	// Closed dates.
	mustSave(t, "closures", `{"first_day":"2027-01-03","last_day":"2027-01-03","service_id":`+id(lunchID)+`,"reason":"private event"}`)
	mustSave(t, "closures", `{"first_day":"2026-12-24","last_day":"2026-12-26","service_id":null,"reason":""}`)
	rows = setupRows(t, "closures")
	// newest first
	if len(rows) != 2 || rows[1]["first_day"] != "2026-12-24" || rows[1]["last_day"] != "2026-12-26" || rows[1]["service_id"] != nil ||
		rows[0]["service_id"] != float64(lunchID) || rows[0]["reason"] != "private event" {
		t.Fatalf("closures list = %v", rows)
	}
	code, _ = setupPost(t, "closures", `{"first_day":"2027-01-03","last_day":"2027-01-03","service_id":999999,"reason":""}`)
	wantCode(t, "closure of an unknown service", code, http.StatusBadRequest)

	// Status counts.
	code, status := adminGet(t, "/admin/status", asEditor, nil)
	counts, _ := status["counts"].(map[string]any)
	if code != 200 || !reflect.DeepEqual(counts, map[string]any{"services": 1.0, "areas": 2.0, "tables": 3.0, "combos": 1.0, "closures": 2.0}) {
		t.Errorf("status = %d %v", code, status)
	}

	// Rows in use are kept: 409.
	code, _ = setupDelete(t, "tables", t3)
	wantCode(t, "delete of a table in a combination", code, http.StatusConflict)
	code, _ = setupDelete(t, "areas", inside)
	wantCode(t, "delete of an area with tables", code, http.StatusConflict)
	code, _ = setupDelete(t, "services", lunchID)
	wantCode(t, "delete of a service with closures", code, http.StatusConflict)

	// Deleting the combination frees its tables.
	code, _ = setupDelete(t, "combos", combo)
	wantCode(t, "delete of the combination", code, http.StatusOK)
	if n := count(t, e, `SELECT count(*) FROM tb_combo_tables`); n != 0 {
		t.Errorf("%d junction rows left after the combination was deleted", n)
	}
	code, _ = setupDelete(t, "tables", t3)
	wantCode(t, "delete of a free table", code, http.StatusOK)
	code, _ = setupDelete(t, "tables", t3)
	wantCode(t, "second delete", code, http.StatusNotFound)
	for _, row := range setupRows(t, "closures") {
		code, _ = setupDelete(t, "closures", int64(row["id"].(float64)))
		wantCode(t, "delete of a closure", code, http.StatusOK)
	}
	code, _ = setupDelete(t, "services", lunchID)
	wantCode(t, "delete of a service without closures", code, http.StatusOK)

	_, status = adminGet(t, "/admin/status", asOwner, nil)
	if counts, _ = status["counts"].(map[string]any); !reflect.DeepEqual(counts, map[string]any{"services": 0.0, "areas": 2.0, "tables": 2.0, "combos": 0.0, "closures": 0.0}) {
		t.Errorf("status after deletes = %v", status)
	}
}

// TestPGSetupCheckBackstop writes bad rows past the plugin: the named CHECK
// constraints refuse them.
func TestPGSetupCheckBackstop(t *testing.T) {
	e := openPG(t)
	for constraint, sql := range map[string]string{
		"tb_services_weekdays_chk": `INSERT INTO tb_services (name, weekdays, first_seating, last_seating, turn_1_2, turn_3_4, turn_5_6, turn_7_plus)
			VALUES ('A', '{8}', '12:00', '13:00', 60, 60, 60, 60)`,
		"tb_services_order_chk": `INSERT INTO tb_services (name, weekdays, first_seating, last_seating, turn_1_2, turn_3_4, turn_5_6, turn_7_plus)
			VALUES ('B', '{1}', '14:00', '13:00', 60, 60, 60, 60)`,
		"tb_services_cap_chk": `INSERT INTO tb_services (name, weekdays, first_seating, last_seating, turn_1_2, turn_3_4, turn_5_6, turn_7_plus, mode)
			VALUES ('C', '{1}', '12:00', '13:00', 60, 60, 60, 60, 'covers')`,
		"tb_areas_code_chk":     `INSERT INTO tb_areas (name, code) VALUES ('D', 'Bad Code')`,
		"tb_closures_range_chk": `INSERT INTO tb_closures (first_day, last_day) VALUES ('2026-03-02', '2026-03-01')`,
	} {
		err := execInSchema(e, sql)
		if err == nil || !strings.Contains(err.Error(), constraint) {
			t.Errorf("%s: got %v", constraint, err)
		}
	}
}

// execInSchema runs one statement in the test schema and returns its error.
func execInSchema(e *pgEnvT, sql string) error {
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, sql)
	return err
}

// Rules and experiences round trip through the real database: arrays, dates
// and nulls are stored and listed as sent, and a service in use cannot be
// deleted.
func TestRulesAndExperiencesPG(t *testing.T) {
	openPG(t)
	svc := mustSave(t, "services", validService)
	rule := `{"name":"Big tables","priority":5,"party_min":6,"party_max":12,"service_id":` + strconv.FormatInt(svc, 10) + `,"weekdays":[6,5],"first_day":"2027-03-01","last_day":null,"kind":"guarantee","per_guest_cents":2000,"cancel_hours":null,"online":true}`
	if code, resp := adminPost(t, "/admin/setup/{kind}", map[string]string{"kind": "rules"}, asOwner, rule); code != http.StatusOK {
		t.Fatalf("save rule = %d %v", code, resp)
	}
	rows := setupRows(t, "rules")
	if len(rows) != 1 || rows[0]["kind"] != "guarantee" || rows[0]["per_guest_cents"] != 2000.0 || rows[0]["first_day"] != "2027-03-01" ||
		rows[0]["last_day"] != nil || rows[0]["cancel_hours"] != nil || !reflect.DeepEqual(rows[0]["weekdays"], []any{5.0, 6.0}) {
		t.Fatalf("rules = %v", rows)
	}
	exp := `{"code":"tasting","name":"Tasting","service_id":` + strconv.FormatInt(svc, 10) + `,"area_id":null,"weekdays":[7,6],"times":["19:30","18:00"],"online":true}`
	id := mustSave(t, "experiences", exp)
	rows = setupRows(t, "experiences")
	if len(rows) != 1 || !reflect.DeepEqual(rows[0]["times"], []any{"18:00", "19:30"}) || !reflect.DeepEqual(rows[0]["weekdays"], []any{6.0, 7.0}) {
		t.Fatalf("experiences = %v", rows)
	}
	if code, _ := setupPost(t, "experiences", exp); code != http.StatusConflict {
		t.Errorf("duplicate code = %d, want 409", code)
	}
	if code, _ := setupDelete(t, "services", svc); code != http.StatusConflict {
		t.Errorf("delete service in use = %d, want 409", code)
	}
	if code, _ := setupPost(t, "experiences", strings.NewReplacer(`"service_id":`+strconv.FormatInt(svc, 10), `"service_id":999`, `"tasting"`, `"other"`).Replace(exp)); code != http.StatusBadRequest {
		t.Errorf("unknown service = %d, want 400", code)
	}
	if code, _ := setupDelete(t, "experiences", id); code != http.StatusOK {
		t.Errorf("delete experience = %d", code)
	}
}
