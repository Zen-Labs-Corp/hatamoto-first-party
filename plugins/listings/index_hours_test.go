package main

import (
	"reflect"
	"testing"
)

func hrow(day any, opens, closes string, extra map[string]any) any {
	m := map[string]any{"opens": opens, "closes": closes}
	switch d := day.(type) {
	case string:
		m["day"] = d
	case []any:
		m["days"] = d
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestHoursRows(t *testing.T) {
	many := make([]any, 15)
	for i := range many {
		many[i] = hrow("mon", "09:00", "17:00", nil)
	}
	tests := []struct {
		name string
		in   any
		want []hoursRow
	}{
		{"abbrev", []any{hrow("mon", "09:00", "17:30", nil)}, []hoursRow{{[]string{"Monday"}, "09:00", "17:30"}}},
		{"two letters mixed case", []any{hrow("Su", "10:00", "12:00", nil)}, []hoursRow{{[]string{"Sunday"}, "10:00", "12:00"}}},
		{"full name", []any{hrow("THURSDAY", "08:00", "18:00", nil)}, []hoursRow{{[]string{"Thursday"}, "08:00", "18:00"}}},
		{"days ordered and deduped", []any{hrow([]any{"sun", "Monday", "mo", "x"}, "09:00", "24:00", nil)}, []hoursRow{{[]string{"Monday", "Sunday"}, "09:00", "24:00"}}},
		{"closed skipped", []any{hrow("tue", "09:00", "17:00", map[string]any{"closed": true}), hrow("wed", "09:00", "17:00", nil)}, []hoursRow{{[]string{"Wednesday"}, "09:00", "17:00"}}},
		{"bad times", []any{hrow("mon", "9:00", "17:00", nil), hrow("mon", "09:00", "25:00", nil), hrow("mon", "24:00", "17:00", nil), hrow("mon", "", "", nil)}, nil},
		{"bad day", []any{hrow("m", "09:00", "17:00", nil), hrow("xyz", "09:00", "17:00", nil), hrow(nil, "09:00", "17:00", nil), "junk"}, nil},
		{"capped at 14", many, nil},
		{"string", "mon 9-5", nil},
		{"nil", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := hoursRows(tt.in)
			if tt.name == "capped at 14" {
				if len(got) != maxHoursRows {
					t.Fatalf("len = %d, want %d", len(got), maxHoursRows)
				}
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestRowForKeepsHours(t *testing.T) {
	s := defaultSettings()
	e := entityDTO{ID: "l1", Attributes: map[string]any{"hours": []any{hrow("mon", "09:00", "17:00", nil)}}}
	row := rowFor(e, s)
	if row.LD == nil || len(row.LD.Hours) != 1 {
		t.Fatalf("LD = %+v", row.LD)
	}
	if rowFor(entityDTO{ID: "l2"}, s).LD != nil {
		t.Fatal("LD set without hours")
	}
}
