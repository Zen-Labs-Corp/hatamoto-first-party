package cartmath

import "testing"

func TestRateAmount(t *testing.T) {
	r := Rate{Amount: 495, FreeOver: 5000}
	for _, c := range []struct {
		items, want int64
	}{{0, 495}, {4999, 495}, {5000, 0}, {9000, 0}} {
		if got := RateAmount(r, Basis{Items: c.items}); got != c.want {
			t.Errorf("RateAmount(items=%d) = %d, want %d", c.items, got, c.want)
		}
	}
	if got := RateAmount(Rate{Amount: 300}, Basis{Items: 1_000_000}); got != 300 {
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

func TestRateAmountBands(t *testing.T) {
	bands := []Band{{0, 2000, 500}, {2000, 10000, 900}, {10000, 0, 1500}}
	w := Rate{Kind: KindWeight, Amount: 111, Bands: bands}
	for _, c := range []struct{ g, want int64 }{{0, 500}, {1999, 500}, {2000, 900}, {9999, 900}, {10000, 1500}, {1 << 40, 1500}} {
		if got := RateAmount(w, Basis{WeightG: c.g}); got != c.want {
			t.Errorf("weight %d = %d, want %d", c.g, got, c.want)
		}
	}
	v := Rate{Kind: KindValue, Bands: []Band{{0, 5000, 600}, {5000, 0, 0}}}
	for _, c := range []struct{ items, want int64 }{{0, 600}, {4999, 600}, {5000, 0}} {
		if got := RateAmount(v, Basis{Items: c.items, WeightG: 99999}); got != c.want {
			t.Errorf("value %d = %d, want %d", c.items, got, c.want)
		}
	}
	free := Rate{Kind: KindValue, FreeOver: 3000, Bands: []Band{{0, 0, 700}}}
	if got := RateAmount(free, Basis{Items: 3000}); got != 0 {
		t.Errorf("free_over over bands = %d, want 0", got)
	}
	if got := RateAmount(free, Basis{Items: 2999}); got != 700 {
		t.Errorf("below free_over = %d, want 700", got)
	}
	// JPY has no minor unit: amounts are used as they are.
	jpy := Rate{Kind: KindWeight, Bands: []Band{{0, 500, 800}, {500, 0, 1200}}}
	if got := RateAmount(jpy, Basis{WeightG: 500}); got != 1200 {
		t.Errorf("jpy = %d, want 1200", got)
	}
	if got := RateAmount(Rate{Kind: KindWeight, Amount: 42}, Basis{WeightG: 5}); got != 42 {
		t.Errorf("no band = %d, want Amount 42", got)
	}
	if got := RateAmount(Rate{Kind: "flat", Amount: 42, Bands: bands}, Basis{WeightG: 5000}); got != 42 {
		t.Errorf("flat ignores bands = %d, want 42", got)
	}
}

func TestValidBands(t *testing.T) {
	nine := make([]Band, 9)
	for i := range nine {
		nine[i] = Band{int64(i), int64(i + 1), 1}
	}
	nine[8].To = 0
	for _, c := range []struct {
		name string
		bs   []Band
		ok   bool
	}{
		{"one open", []Band{{0, 0, 100}}, true},
		{"two", []Band{{0, 10, 100}, {10, 0, 200}}, true},
		{"closed last", []Band{{0, 10, 100}}, false},
		{"closed last after open run", []Band{{0, 10, 100}, {10, 20, 200}}, false},
		{"empty", nil, false},
		{"nine", nine, false},
		{"from not 0", []Band{{1, 0, 100}}, false},
		{"gap", []Band{{0, 10, 1}, {11, 0, 2}}, false},
		{"overlap", []Band{{0, 10, 1}, {9, 0, 2}}, false},
		{"open middle", []Band{{0, 0, 1}, {10, 0, 2}}, false},
		{"negative price", []Band{{0, 0, -1}}, false},
		{"price too big", []Band{{0, 0, 1001}}, false},
		{"last ends before start", []Band{{0, 10, 1}, {10, 5, 2}}, false},
	} {
		if got := ValidBands(c.bs, 1000); (got == "") != c.ok {
			t.Errorf("%s: ValidBands = %q, ok want %v", c.name, got, c.ok)
		}
	}
}

func TestNormPostcodes(t *testing.T) {
	got, msg := NormPostcodes([]string{"ls1 ", "LS1", " ls 2", "M"})
	if msg != "" || len(got) != 3 || got[0] != "LS1" || got[1] != "LS2" || got[2] != "M" {
		t.Errorf("NormPostcodes = %v, %q", got, msg)
	}
	many := make([]string, 201)
	for i := range many {
		many[i] = "A" + string(rune('A'+i/26%26)) + string(rune('A'+i%26)) + string(rune('0'+i/676))
	}
	if _, msg := NormPostcodes(many[:200]); msg != "" {
		t.Errorf("200 prefixes refused: %q", msg)
	}
	if _, msg := NormPostcodes(many); msg == "" {
		t.Error("201 prefixes accepted")
	}
	for _, bad := range []string{"LS!", "", "ABCDEFGHIJK"} {
		if _, msg := NormPostcodes([]string{bad}); msg == "" {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPostcodeMatchAndOffered(t *testing.T) {
	if !PostcodeMatch([]string{"LS1"}, "ls1 4ab") || PostcodeMatch([]string{"LS1"}, "LS2 4AB") || !PostcodeMatch(nil, "x") {
		t.Error("PostcodeMatch wrong")
	}
	r := Rate{MinOrder: 2000, Postcodes: []string{"LS1"}}
	for _, c := range []struct {
		items int64
		pc    string
		known bool
		want  bool
	}{
		{2000, "LS1 4AB", true, true},
		{1999, "LS1 4AB", true, false},
		{2000, "M1 1AA", true, false},
		{2000, "", false, true},
	} {
		if got := Offered(r, Basis{Items: c.items}, c.pc, c.known); got != c.want {
			t.Errorf("Offered(%d, %q, %v) = %v, want %v", c.items, c.pc, c.known, got, c.want)
		}
	}
	if !Offered(Rate{}, Basis{}, "", true) {
		t.Error("plain rate not offered")
	}
}

func TestPostcodeMatchOutward(t *testing.T) {
	for _, c := range []struct {
		prefix, postcode string
		want             bool
	}{
		{"LS1", "LS1 4AB", true},
		{"LS1", "LS10 1AA", false},
		{"LS1", "ls19 1aa", false},
		{"LS2", "LS22 6XX", false},
		{"LS", "LS1 4AB", true},
		{"LS", "LS10 1AA", true},
		{"L", "LS1 4AB", true},
		{"M", "ME4 4AA", true},
		{"LS14", "LS1 4AB", true},
		{"LS14A", "LS1 4AB", true},
		{"LS1", "  LS1   4AB ", true},
		{"LS1", "LS14AB", true}, // no space: plain prefix
		{"LS1", "LS101AA", true},
		{"10115", "10115", true},
		{"10", "10115", true},
		{"1011", "10115", true},
		{"1012", "1012 AB", true},
		{"1012A", "1012 AB", true},
		{"1013", "1012 AB", false},
		{"101", "1012 AB", true},
		{"10", "1012 AB", true},
		{"11", "114 55", true},
		{"LS1", "LS10 1AA", false},
		{"LS1", "LS1 4AB", true},
		{"SW1", "SW1A 1AA", true},
		{"EC1", "EC1A 1BB", true},
		{"W1", "W1T 1JY", true},
		{"K1", "K1A 0B1", true},
		{"LS", "LS10 1AA", true},
		{"10115", "10115 Berlin", true},
		{"10116", "10115 Berlin", false},
	} {
		if got := PostcodeMatch([]string{c.prefix}, c.postcode); got != c.want {
			t.Errorf("PostcodeMatch(%q, %q) = %v, want %v", c.prefix, c.postcode, got, c.want)
		}
	}
}
