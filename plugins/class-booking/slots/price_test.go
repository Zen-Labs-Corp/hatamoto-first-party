package slots

import (
	"testing"
	"time"
)

func TestPrice(t *testing.T) {
	c := func(v int64) *int64 { return &v }
	for _, tc := range []struct {
		name         string
		length       time.Duration
		hour         int64
		halfDay, day *int64
		want         int64
	}{
		{"two hours", 120 * time.Minute, 2500, nil, nil, 5000},
		{"ninety minutes", 90 * time.Minute, 2500, nil, nil, 3750},
		{"odd minutes", 45 * time.Minute, 2500, nil, nil, 1875},
		{"rounds half up", 1 * time.Minute, 30, nil, nil, 1},
		{"half-day cap at 4 h", 4 * time.Hour, 6000, c(20000), nil, 20000},
		{"half-day cap not above 4 h", 5 * time.Hour, 6000, c(20000), c(30000), 30000},
		{"half-day cap above hours price", 2 * time.Hour, 6000, c(20000), nil, 12000},
		{"day cap at 8 h", 8 * time.Hour, 6000, nil, c(30000), 30000},
		{"day cap cheaper than half-day cap at 3 h", 3 * time.Hour, 6000, c(15000), c(9000), 9000},
		{"no caps", 8 * time.Hour, 6000, nil, nil, 48000},
		{"free hour", 3 * time.Hour, 0, nil, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Price(tc.length, tc.hour, tc.halfDay, tc.day); got != tc.want {
				t.Errorf("Price = %d, want %d", got, tc.want)
			}
		})
	}
}
