package main

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestTableInsertUpdate(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":3}`, nil }
	if code, body := postKind(t, "tables", `{"label":"T1","area_id":2,"min_seats":2,"max_seats":4}`); code != 200 || body["id"] != 3.0 {
		t.Fatalf("insert = %d %v", code, body)
	}
	if code, _ := postKind(t, "tables", `{"id":3,"label":"T2","area_id":2,"min_seats":1,"max_seats":6,"online":false}`); code != 200 {
		t.Fatalf("update = %d", code)
	}
	ins, upd := h.calls[0], h.calls[1]
	if !strings.HasPrefix(ins.sql, "WITH r AS (INSERT INTO tb_tables") || !reflect.DeepEqual(ins.args, []any{"T1", int64(2), 2, 4, true}) {
		t.Errorf("insert call = %.60q %#v", ins.sql, ins.args)
	}
	if !strings.Contains(upd.sql, "UPDATE tb_tables") || !strings.Contains(upd.sql, "WHERE id = $1") || !reflect.DeepEqual(upd.args, []any{int64(3), "T2", int64(2), 1, 6, false}) {
		t.Errorf("update call = %.60q %#v", upd.sql, upd.args)
	}
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
	}
}

func TestTableInvalid(t *testing.T) {
	h := newFakeHost(t)
	for name, body := range map[string]string{
		"long label":    `{"label":"` + strings.Repeat("x", 21) + `","area_id":1,"min_seats":1,"max_seats":2}`,
		"empty label":   `{"label":"","area_id":1,"min_seats":1,"max_seats":2}`,
		"area 0":        `{"label":"T","area_id":0,"min_seats":1,"max_seats":2}`,
		"area missing":  `{"label":"T","min_seats":1,"max_seats":2}`,
		"min above max": `{"label":"T","area_id":1,"min_seats":5,"max_seats":2}`,
		"min 0":         `{"label":"T","area_id":1,"min_seats":0,"max_seats":2}`,
		"max 51":        `{"label":"T","area_id":1,"min_seats":1,"max_seats":51}`,
		"unknown key":   `{"label":"T","area_id":1,"min_seats":1,"max_seats":2,"x":1}`,
	} {
		if code, _ := postKind(t, "tables", body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("db calls for invalid bodies: %d", len(h.calls))
	}
}

func TestTableDatabaseRefusals(t *testing.T) {
	h := newFakeHost(t)
	for _, tc := range []struct {
		msg  string
		code int
		text string
	}{
		{`duplicate key value violates unique constraint "tb_tables_label_key"`, 409, "that table label is already used"},
		{`insert violates foreign key constraint "tb_tables_area_fk"`, 400, "unknown area"},
	} {
		h.answer = func(call) (string, error) { return "", dbErr(tc.msg) }
		code, body := postKind(t, "tables", `{"label":"T","area_id":1,"min_seats":1,"max_seats":2}`)
		if code != tc.code || body["error"] != tc.text {
			t.Errorf("%q: %d %v", tc.msg, code, body)
		}
	}
}
