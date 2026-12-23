package cartmath

import "testing"

func TestGiftPart(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		total, balance, minimum int64
		whole                   bool
		want                    int64
		code                    string
	}{
		{"part", 6250, 5000, 50, false, 5000, ""},
		{"full cover", 6250, 7000, 50, false, 6250, ""},
		{"exact cover", 6250, 6250, 50, false, 6250, ""},
		{"leaves the minimum", 6250, 6230, 50, false, 6200, ""},
		{"too small an order", 40, 30, 50, false, 0, ""},
		{"stripe tax part", 6250, 5000, 50, true, 0, "gctax"},
		{"stripe tax full", 6250, 6250, 50, true, 6250, ""},
		{"stripe tax over", 6250, 9000, 50, true, 6250, ""},
		{"stripe tax too small", 40, 30, 50, true, 0, ""},
		{"empty card", 6250, 0, 50, false, 0, ""},
		{"empty order", 0, 500, 50, false, 0, ""},
	} {
		got, rf := GiftPart(tc.total, tc.balance, tc.minimum, tc.whole)
		if got != tc.want || rf.Code != tc.code {
			t.Errorf("%s: GiftPart = %d, %q, want %d, %q", tc.name, got, rf.Code, tc.want, tc.code)
		}
	}
}
