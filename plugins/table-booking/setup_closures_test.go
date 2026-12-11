package main

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestClosureInsertUpdate(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":8}`, nil }
	if code, body := postKind(t, "closures", `{"first_day":"2026-12-24","last_day":"2026-12-26","service_id":null,"reason":"Holiday"}`); code != 200 || body["id"] != 8.0 {
		t.Fatalf("insert = %d %v", code, body)
	}
	if code, _ := postKind(t, "closures", `{"id":8,"first_day":"2026-12-24","last_day":"2026-12-24","service_id":3,"reason":""}`); code != 200 {
		t.Fatalf("update = %d", code)
	}
	ins, upd := h.calls[0], h.calls[1]
	if !strings.HasPrefix(ins.sql, "WITH r AS (INSERT INTO tb_closures") || !reflect.DeepEqual(ins.args, []any{"2026-12-24", "2026-12-26", (*int64)(nil), "Holiday"}) {
		t.Errorf("insert call = %.60q %#v", ins.sql, ins.args)
	}
	svc := int64(3)
	if !strings.Contains(upd.sql, "UPDATE tb_closures") || !reflect.DeepEqual(upd.args, []any{int64(8), "2026-12-24", "2026-12-24", &svc, ""}) {
		t.Errorf("update call = %.60q %#v", upd.sql, upd.args)
	}
	for _, c := range h.calls {
		assertGuardWords(t, c.sql)
	}
}

func TestClosureInvalid(t *testing.T) {
	h := newFakeHost(t)
	for name, body := range map[string]string{
		"bad date":    `{"first_day":"2026-02-30","last_day":"2026-03-01","reason":""}`,
		"no date":     `{"first_day":"","last_day":"2026-03-01","reason":""}`,
		"year 1999":   `{"first_day":"1999-12-31","last_day":"2000-01-01","reason":""}`,
		"last first":  `{"first_day":"2026-03-02","last_day":"2026-03-01","reason":""}`,
		"367 days":    `{"first_day":"2026-01-01","last_day":"2027-01-03","reason":""}`,
		"service 0":   `{"first_day":"2026-03-01","last_day":"2026-03-01","service_id":0,"reason":""}`,
		"newline":     `{"first_day":"2026-03-01","last_day":"2026-03-01","reason":"a\nb"}`,
		"long reason": `{"first_day":"2026-03-01","last_day":"2026-03-01","reason":"` + strings.Repeat("x", 201) + `"}`,
		"unknown key": `{"first_day":"2026-03-01","last_day":"2026-03-01","reason":"","x":1}`,
	} {
		if code, _ := postKind(t, "closures", body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("db calls for invalid bodies: %d", len(h.calls))
	}
}

func TestClosureSpanLimit(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"id":1}`, nil }
	// 2026-01-01 to 2027-01-02 is 366 days apart: allowed.
	if code, _ := postKind(t, "closures", `{"first_day":"2026-01-01","last_day":"2027-01-02","reason":""}`); code != 200 {
		t.Errorf("366-day span = %d, want 200", code)
	}
}

func TestClosureUnknownService(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return "", dbErr(`violates foreign key constraint "tb_closures_service_fk"`)
	}
	code, body := postKind(t, "closures", `{"first_day":"2026-03-01","last_day":"2026-03-01","service_id":4,"reason":""}`)
	if code != http.StatusBadRequest || body["error"] != "unknown service" {
		t.Errorf("= %d %v", code, body)
	}
}
