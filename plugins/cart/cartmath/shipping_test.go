package cartmath

import "testing"

func TestRateAmount(t *testing.T) {
	r := Rate{Amount: 495, FreeOver: 5000}
	for _, c := range []struct {
		items, want int64
	}{{0, 495}, {4999, 495}, {5000, 0}, {9000, 0}} {
		if got := RateAmount(r, c.items); got != c.want {
			t.Errorf("RateAmount(items=%d) = %d, want %d", c.items, got, c.want)
		}
	}
	if got := RateAmount(Rate{Amount: 300}, 1_000_000); got != 300 {
		t.Errorf("no free_over = %d, want 300", got)
	}
}

func TestTaxIncluded(t *testing.T) {
	for _, c := range []struct {
		total int64
		rate  float64
		want  int64
	}{{3295, 20, 549}, {0, 20, 0}, {1200, 20, 200}, {1000, 0, 0}, {1000, -5, 0}, {1050, 5, 50}, {1000, 8.1, 75}} {
		if got := TaxIncluded(c.total, c.rate); got != c.want {
			t.Errorf("TaxIncluded(%d, %v) = %d, want %d", c.total, c.rate, got, c.want)
		}
	}
}
