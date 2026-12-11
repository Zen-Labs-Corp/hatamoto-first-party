package main

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestComboInsertUpdate(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":6}`, nil }
	if code, body := postKind(t, "combos", `{"table_ids":[5,2,9],"min_seats":4,"max_seats":10}`); code != 200 || body["id"] != 6.0 {
		t.Fatalf("insert = %d %v", code, body)
	}
	if code, _ := postKind(t, "combos", `{"id":6,"table_ids":[9,2],"min_seats":4,"max_seats":8}`); code != 200 {
		t.Fatalf("update = %d", code)
	}
	ins, upd := h.calls[0], h.calls[1]
	if !strings.HasPrefix(ins.sql, "WITH c AS (INSERT INTO tb_combos") || !reflect.DeepEqual(ins.args, []any{4, 10, "[2,5,9]"}) {
		t.Errorf("insert call = %.60q %#v", ins.sql, ins.args)
	}
	if !strings.Contains(upd.sql, "UPDATE tb_combos") || !reflect.DeepEqual(upd.args, []any{int64(6), 4, 8, "[2,9]"}) {
		t.Errorf("update call = %.60q %#v", upd.sql, upd.args)
	}
	if len(h.calls) != 2 {
		t.Errorf("%d db calls, want one statement per save", len(h.calls))
	}
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
		for _, bad := range []string{"ON CONFLICT", "DO ", ";", "$$"} {
			if strings.Contains(c.sql, bad) {
				t.Errorf("SQL holds %q", bad)
			}
		}
	}
}

func TestComboInvalid(t *testing.T) {
	h := newFakeHost(t)
	for name, body := range map[string]string{
		"duplicate id":  `{"table_ids":[1,1],"min_seats":2,"max_seats":4}`,
		"one table":     `{"table_ids":[1],"min_seats":2,"max_seats":4}`,
		"no tables":     `{"min_seats":2,"max_seats":4}`,
		"nine tables":   `{"table_ids":[1,2,3,4,5,6,7,8,9],"min_seats":2,"max_seats":4}`,
		"id 0":          `{"table_ids":[0,2],"min_seats":2,"max_seats":4}`,
		"min above max": `{"table_ids":[1,2],"min_seats":5,"max_seats":4}`,
		"max 100":       `{"table_ids":[1,2],"min_seats":1,"max_seats":100}`,
		"unknown key":   `{"table_ids":[1,2],"min_seats":1,"max_seats":4,"area":1}`,
	} {
		if code, _ := postKind(t, "combos", body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("db calls for invalid bodies: %d", len(h.calls))
	}
}

func TestComboUnknownTable(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", dbErr(`violates foreign key constraint "tb_combo_tables_table_fk"`)
	}
	code, body := postKind(t, "combos", `{"table_ids":[1,2],"min_seats":2,"max_seats":4}`)
	if code != http.StatusBadRequest || body["error"] != "unknown table" {
		t.Errorf("= %d %v", code, body)
	}
}
