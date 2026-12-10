package main

import (
	"net/http"
	"testing"
)

func TestDeskSaleBody(t *testing.T) {
	h := newFakeHost(t)
	const key = `"desk_key":"abcdefgh-12345678"`
	for name, body := range map[string]string{
		"bad method":    `{"product_id":1,"method":"stripe",` + key + `}`,
		"upper method":  `{"product_id":1,"method":"Cash",` + key + `}`,
		"no key":        `{"product_id":1,"method":"cash"}`,
		"short key":     `{"product_id":1,"method":"cash","desk_key":"abc"}`,
		"key with dots": `{"product_id":1,"method":"cash","desk_key":"abcdefgh.12345678"}`,
		"no product":    `{"method":"cash",` + key + `}`,
		"unknown key":   `{"product_id":1,"method":"cash",` + key + `,"amount_cents":1}`,
	} {
		if code, _ := adminPost(t, "/admin/customers/{id}/purchases", map[string]string{"id": "1"}, asEditor, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("%d database calls for refused bodies", len(h.calls))
	}
}

func TestDeskSaleSQLGuardWords(t *testing.T) { assertGuardWords(t, deskSaleSQL) }
