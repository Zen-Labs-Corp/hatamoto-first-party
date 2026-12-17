package main

import "testing"

func TestLedgerSettings(t *testing.T) {
	if got := readLedgerSettings(nil); got != (ledgerSettings{}) {
		t.Errorf("defaults = %+v, want all false", got)
	}
	for _, v := range []any{"true", 1, nil, "yes"} {
		if got := readLedgerSettings(map[string]any{"free_first_entry": v, "stripe_tax": v}); got != (ledgerSettings{}) {
			t.Errorf("%#v turned a setting on: %+v", v, got)
		}
	}
	got := readLedgerSettings(map[string]any{"free_first_entry": true, "stripe_tax": true, "stripe_invoices": true})
	if got != (ledgerSettings{true, true, true}) {
		t.Errorf("true values = %+v", got)
	}
}
