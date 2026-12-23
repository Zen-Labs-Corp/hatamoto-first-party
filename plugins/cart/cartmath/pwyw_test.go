package cartmath

import "testing"

func TestPWYWAmount(t *testing.T) {
	const limit = 1_000_000_000
	tests := []struct {
		name         string
		text, cur    string
		lowest, sugg int64
		want         int64
		ok           bool
	}{
		{"minimum", "5", "GBP", 500, 1200, 500, true},
		{"under minimum", "4.99", "GBP", 500, 1200, 0, false},
		{"suggested", "12.00", "GBP", 500, 1200, 1200, true},
		{"top", "1200", "GBP", 500, 1200, 120000, true},
		{"over top", "1200.01", "GBP", 500, 1200, 0, false},
		{"zero decimal currency", "500", "JPY", 500, 1200, 500, true},
		{"negative", "-1", "GBP", 500, 1200, 0, false},
		{"exponent", "1e3", "GBP", 500, 1200, 0, false},
		{"blank", " ", "GBP", 500, 1200, 0, false},
		{"empty", "", "GBP", 500, 1200, 0, false},
		{"padded", " 12 ", "GBP", 500, 1200, 1200, true},
		{"no suggestion top", "500", "GBP", 500, 0, 50000, true},
		{"no suggestion over top", "500.01", "GBP", 500, 0, 0, false},
		{"no suggestion small minimum", "100", "GBP", 0, 0, 10000, true},
		{"free allowed at zero minimum", "0", "GBP", 0, 0, 0, true},
	}
	for _, tt := range tests {
		got, ok := PWYWAmount(tt.text, tt.cur, tt.lowest, tt.sugg, limit)
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("%s: PWYWAmount(%q) = %d, %v; want %d, %v", tt.name, tt.text, got, ok, tt.want, tt.ok)
		}
	}
}

func TestPWYWRangeCap(t *testing.T) {
	if lo, hi := PWYWRange(500, 50_000_000, 1_000_000_000); lo != 500 || hi != 1_000_000_000 {
		t.Errorf("capped range = %d..%d", lo, hi)
	}
	if _, hi := PWYWRange(500, 1<<62, 1_000_000_000); hi != 1_000_000_000 {
		t.Errorf("huge suggestion top = %d", hi)
	}
	if lo, hi := PWYWRange(900, 0, 100); lo != 900 || hi != 900 {
		t.Errorf("limit under minimum = %d..%d", lo, hi)
	}
}
