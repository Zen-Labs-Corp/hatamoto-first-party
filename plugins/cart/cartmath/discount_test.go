package cartmath

import (
	"math/rand"
	"slices"
	"testing"
	"time"
)

var dNow = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

func sum(xs []int64) (n int64) {
	for _, x := range xs {
		n += x
	}
	return n
}

func TestEvaluateAmounts(t *testing.T) {
	jumper := DLine{Amount: 7200, Qty: 1, Keys: []string{"11", "c:7"}}
	scarf := DLine{Amount: 2400, Qty: 1, Keys: []string{"12"}}
	for _, c := range []struct {
		name  string
		d     Discount
		lines []DLine
		off   int64
		free  bool
		ok    bool
	}{
		{"10 percent of 96.00 GBP", Discount{ID: 1, Type: DiscPercent, Value: 1000}, []DLine{jumper, scarf}, 960, false, true},
		{"10 percent of 999 JPY rounds half up", Discount{ID: 1, Type: DiscPercent, Value: 1000}, []DLine{{Amount: 999, Qty: 1}}, 100, false, true},
		{"percent just under half rounds down", Discount{ID: 1, Type: DiscPercent, Value: 1000}, []DLine{{Amount: 994, Qty: 1}}, 99, false, true},
		{"percent above 100 is 100", Discount{ID: 1, Type: DiscPercent, Value: 50000}, []DLine{scarf}, 2400, false, true},
		{"fixed", Discount{ID: 1, Type: DiscFixed, Value: 500}, []DLine{jumper, scarf}, 500, false, true},
		{"fixed never below zero", Discount{ID: 1, Type: DiscFixed, Value: 5000}, []DLine{{Amount: 3000, Qty: 1}}, 3000, false, true},
		{"free shipping has no items off", Discount{ID: 1, Type: DiscFreeShipping}, []DLine{jumper}, 0, true, true},
		{"products scope", Discount{ID: 1, Type: DiscPercent, Value: 1000, Scope: ScopeProducts, ScopeIDs: []string{"12"}}, []DLine{jumper, scarf}, 240, false, true},
		{"collections scope", Discount{ID: 1, Type: DiscPercent, Value: 1000, Scope: ScopeCollections, ScopeIDs: []string{"7"}}, []DLine{jumper, scarf}, 720, false, true},
		{"collection id is not a product id", Discount{ID: 1, Type: DiscPercent, Value: 1000, Scope: ScopeProducts, ScopeIDs: []string{"7"}}, []DLine{jumper, scarf}, 0, false, false},
		{"nothing in scope", Discount{ID: 1, Type: DiscPercent, Value: 1000, Scope: ScopeCollections, ScopeIDs: []string{"9"}}, []DLine{jumper, scarf}, 0, false, false},
		{"min spend on in-scope lines only", Discount{ID: 1, Type: DiscPercent, Value: 1000, Scope: ScopeProducts, ScopeIDs: []string{"12"}, MinSpend: 5000}, []DLine{jumper, scarf}, 0, false, false},
		{"min spend reached", Discount{ID: 1, Type: DiscPercent, Value: 1000, MinSpend: 9600}, []DLine{jumper, scarf}, 960, false, true},
		{"min qty not reached", Discount{ID: 1, Type: DiscPercent, Value: 1000, MinQty: 3}, []DLine{jumper, scarf}, 0, false, false},
		{"min qty reached", Discount{ID: 1, Type: DiscPercent, Value: 1000, MinQty: 3}, []DLine{{Amount: 3000, Qty: 3}}, 300, false, true},
		{"zero percent", Discount{ID: 1, Type: DiscPercent, Value: 0}, []DLine{scarf}, 0, false, false},
		{"unknown type", Discount{ID: 1, Type: "bogus", Value: 5}, []DLine{scarf}, 0, false, false},
		{"empty basket", Discount{ID: 1, Type: DiscFixed, Value: 5}, nil, 0, false, false},
	} {
		a, ok := Evaluate(c.d, c.lines, dNow)
		if ok != c.ok || a.Off != c.off || a.FreeShipping != c.free {
			t.Errorf("%s: Off %d free %v ok %v, want %d %v %v", c.name, a.Off, a.FreeShipping, ok, c.off, c.free, c.ok)
		}
		if ok && (len(a.Alloc) != len(c.lines) || sum(a.Alloc) != a.Off) {
			t.Errorf("%s: Alloc %v does not sum to %d", c.name, a.Alloc, a.Off)
		}
	}
}

func TestEvaluateAllocation(t *testing.T) {
	d := Discount{ID: 1, Type: DiscPercent, Value: 3333}
	lines := []DLine{{Amount: 1000, Qty: 1}, {Amount: 1000, Qty: 1}, {Amount: 1000, Qty: 1}}
	a, ok := Evaluate(d, lines, dNow)
	if !ok || a.Off != 1000 || !slices.Equal(a.Alloc, []int64{334, 333, 333}) {
		t.Errorf("33.33%% of 3 x 1000: %+v", a)
	}
	// Only in-scope lines carry a share.
	d = Discount{ID: 1, Type: DiscFixed, Value: 100, Scope: ScopeProducts, ScopeIDs: []string{"2"}}
	a, ok = Evaluate(d, []DLine{{Amount: 500, Qty: 1, Keys: []string{"1"}}, {Amount: 300, Qty: 1, Keys: []string{"2"}}}, dNow)
	if !ok || !slices.Equal(a.Alloc, []int64{0, 100}) {
		t.Errorf("scoped alloc = %+v", a)
	}
}

func TestLiveDates(t *testing.T) {
	for _, c := range []struct {
		name       string
		start, end time.Time
		want       bool
	}{
		{"open", time.Time{}, time.Time{}, true},
		{"starts in the future", dNow.Add(time.Second), time.Time{}, false},
		{"starts now", dNow, time.Time{}, true},
		{"ended", time.Time{}, dNow, false},
		{"ends later", time.Time{}, dNow.Add(time.Second), true},
		{"inside", dNow.Add(-time.Hour), dNow.Add(time.Hour), true},
	} {
		if got := Live(Discount{StartsAt: c.start, EndsAt: c.end}, dNow); got != c.want {
			t.Errorf("%s: Live = %v", c.name, got)
		}
	}
	_, ok := Evaluate(Discount{ID: 1, Type: DiscFixed, Value: 5, EndsAt: dNow.Add(-time.Hour)}, []DLine{{Amount: 100, Qty: 1}}, dNow)
	if ok {
		t.Error("an ended discount evaluates")
	}
}

func TestChoose(t *testing.T) {
	lines := []DLine{{Amount: 10000, Qty: 1}}
	pct := func(id, bp int64) Discount { return Discount{ID: id, Type: DiscPercent, Value: bp} }
	free := Discount{ID: 9, Type: DiscFreeShipping}
	for _, c := range []struct {
		name   string
		autos  []Discount
		code   *Discount
		wantID int64
		codeOK bool
	}{
		{"nothing", nil, nil, 0, false},
		{"best auto wins", []Discount{pct(1, 500), pct(2, 1000)}, nil, 2, false},
		{"auto tie goes to the lower id", []Discount{pct(4, 1000), pct(3, 1000)}, nil, 3, false},
		{"smaller code loses to the auto", []Discount{pct(1, 1000)}, &Discount{ID: 5, Code: "A", Type: DiscPercent, Value: 500}, 1, true},
		{"larger code wins", []Discount{pct(1, 1000)}, &Discount{ID: 5, Code: "A", Type: DiscPercent, Value: 1500}, 5, true},
		{"tie goes to the auto", []Discount{pct(1, 1000)}, &Discount{ID: 5, Code: "A", Type: DiscPercent, Value: 1000}, 1, true},
		{"free shipping code beats an auto without off", []Discount{{ID: 1, Type: DiscFixed, Value: 0}}, &Discount{ID: 5, Code: "F", Type: DiscFreeShipping}, 5, true},
		{"free shipping beats nothing", nil, &free, 9, true},
		{"invalid code is not ok", []Discount{pct(1, 1000)}, &Discount{ID: 5, Code: "A", Type: DiscPercent, Value: 1500, MinSpend: 99999}, 1, false},
	} {
		got, ok := Choose(c.autos, c.code, lines, dNow)
		if got.Discount.ID != c.wantID || ok != c.codeOK {
			t.Errorf("%s: id %d codeOK %v, want %d %v", c.name, got.Discount.ID, ok, c.wantID, c.codeOK)
		}
	}
}

func TestAllocate(t *testing.T) {
	for _, c := range []struct {
		total   int64
		weights []int64
		want    []int64
	}{
		{100, []int64{1, 1, 1}, []int64{34, 33, 33}},
		{0, []int64{5, 5}, []int64{0, 0}},
		{10, nil, []int64{}},
		{10, []int64{0, 0}, []int64{0, 0}},
		{7, []int64{0, 3, 0, 4}, []int64{0, 3, 0, 4}},
		{1, []int64{1, 1}, []int64{1, 0}},
		{2, []int64{1, 5, 1}, []int64{0, 2, 0}},
		{960, []int64{7200, 2400}, []int64{720, 240}},
	} {
		if got := Allocate(c.total, c.weights); !slices.Equal(got, c.want) {
			t.Errorf("Allocate(%d, %v) = %v, want %v", c.total, c.weights, got, c.want)
		}
	}
	// Absurd amounts do not overflow.
	big := int64(1) << 60
	if got := Allocate(big, []int64{big, big, big}); sum(got) != big {
		t.Errorf("big Allocate = %v", got)
	}
}

func TestAllocateProperty(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for range 2000 {
		w := make([]int64, 1+rng.Intn(8))
		var s int64
		for i := range w {
			if rng.Intn(4) > 0 {
				w[i] = int64(rng.Intn(100000))
			}
			s += w[i]
		}
		if s == 0 {
			continue
		}
		total := rng.Int63n(s + 1)
		got := Allocate(total, w)
		if sum(got) != total {
			t.Fatalf("Allocate(%d, %v) = %v sums to %d", total, w, got, sum(got))
		}
		for i := range w {
			if got[i] < 0 || got[i] > w[i] || (w[i] == 0 && got[i] != 0) {
				t.Fatalf("Allocate(%d, %v) = %v: share %d out of bounds", total, w, got, i)
			}
		}
	}
}

func FuzzAllocate(f *testing.F) {
	f.Add(int64(100), int64(1), int64(2), int64(3))
	f.Fuzz(func(t *testing.T, total, a, b, c int64) {
		w := []int64{a % 1e12, b % 1e12, c % 1e12}
		var s int64
		for _, x := range w {
			s += max(x, 0)
		}
		got := Allocate(total%1e12, w)
		if s > 0 && total%1e12 > 0 && sum(got) != total%1e12 {
			t.Fatalf("Allocate(%d, %v) = %v", total%1e12, w, got)
		}
	})
}

func TestPartNet(t *testing.T) {
	for _, c := range []struct {
		gross, disc int64
		qty, k      int
		want        int64
	}{
		{3000, 300, 3, 3, 2700},
		{3000, 300, 3, 1, 900},
		{3000, 300, 3, 2, 1800},
		{1000, 1, 3, 1, 333},
		{1000, 1, 3, 2, 666},
		{1000, 0, 2, 0, 0},
		{1000, 2000, 2, 1, 0},
		{1000, 0, 0, 1, 0},
		{1000, 0, 2, 5, 1000},
	} {
		if got := PartNet(c.gross, c.disc, c.qty, c.k); got != c.want {
			t.Errorf("PartNet(%d, %d, %d, %d) = %d, want %d", c.gross, c.disc, c.qty, c.k, got, c.want)
		}
	}
}

func TestAdmits(t *testing.T) {
	for _, c := range []struct {
		name  string
		d     Discount
		level string
		tiers []string
		want  bool
	}{
		{"anyone public", Discount{}, "public", nil, true},
		{"members vs public", Discount{AccessLevel: "members"}, "public", nil, false},
		{"members vs members", Discount{AccessLevel: "members"}, "members", nil, true},
		{"members vs paid", Discount{AccessLevel: "members"}, "paid", nil, true},
		{"paid vs members", Discount{AccessLevel: "paid"}, "members", nil, false},
		{"paid vs paid", Discount{AccessLevel: "paid"}, "paid", nil, true},
		{"tier held", Discount{AccessTiers: []string{"friends"}}, "members", []string{"friends"}, true},
		{"tier missing", Discount{AccessTiers: []string{"friends"}}, "members", nil, false},
		{"tier vs public", Discount{AccessTiers: []string{"friends"}}, "public", nil, false},
		{"tier other", Discount{AccessLevel: "members", AccessTiers: []string{"friends"}}, "paid", []string{"gold"}, false},
		{"unknown level", Discount{AccessLevel: "gold"}, "paid", nil, false},
	} {
		if got := Admits(c.d, c.level, c.tiers); got != c.want {
			t.Errorf("%s: Admits = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDiscountScoped(t *testing.T) {
	if (Discount{}).Scoped() || !(Discount{AccessLevel: "members"}).Scoped() || !(Discount{AccessTiers: []string{"a"}}).Scoped() {
		t.Error("Scoped is wrong")
	}
}
