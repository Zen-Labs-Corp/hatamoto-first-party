package cartmath

import (
	"slices"
	"testing"
)

func TestRulesParse(t *testing.T) {
	for _, c := range []struct {
		step, min, max any
		want           Rules
	}{
		{nil, nil, nil, Rules{1, 0, 0}},
		{6.0, 12.0, 2.0, Rules{6, 12, 2}},
		{"4", "8", "16", Rules{4, 8, 16}},
		{2.5, 1.5, 3.5, Rules{1, 0, 0}},
		{0.0, -1.0, -1.0, Rules{1, 0, 0}},
		{49.0, 481.0, 10000.0, Rules{1, 0, 0}},
		{48.0, 480.0, 0.0, Rules{48, 480, 0}},
		{"x", true, []any{}, Rules{1, 0, 0}},
		{"", "-3", "1e2", Rules{1, 0, 0}},
	} {
		if got := ParseRules(c.step, c.min, c.max); got != c.want {
			t.Errorf("ParseRules(%v,%v,%v) = %+v want %+v", c.step, c.min, c.max, got, c.want)
		}
	}
}

func TestRulesLineCap(t *testing.T) {
	for step, want := range map[int]int{1: 99, 2: 98, 6: 96, 48: 96, 7: 98, 0: 99} {
		if got := LineCap(step); got != want {
			t.Errorf("LineCap(%d) = %d want %d", step, got, want)
		}
	}
}

func TestRulesCheck(t *testing.T) {
	for _, c := range []struct {
		name    string
		r       Rules
		others  int
		qty     int
		newLine bool
		lines   int
		want    Refusal
	}{
		{"default 1", Rules{1, 0, 0}, 0, 1, true, 0, Refusal{}},
		{"default 99", Rules{1, 0, 0}, 0, 99, true, 0, Refusal{}},
		{"default 0", Rules{1, 0, 0}, 0, 0, true, 0, Refusal{CodeQty, 99}},
		{"default -1", Rules{1, 0, 0}, 0, -1, true, 0, Refusal{CodeQty, 99}},
		{"default 100", Rules{1, 0, 0}, 0, 100, true, 0, Refusal{CodeQty, 99}},
		{"max 2 others 1", Rules{1, 0, 2}, 1, 2, false, 1, Refusal{CodeMax, 2}},
		{"max 2 ok", Rules{1, 0, 2}, 1, 1, false, 1, Refusal{}},
		{"step 2 of 3", Rules{2, 0, 0}, 0, 3, true, 0, Refusal{CodeStep, 2}},
		{"step 2 of 4", Rules{2, 0, 0}, 0, 4, true, 0, Refusal{}},
		{"step 48 of 96", Rules{48, 0, 0}, 0, 96, true, 0, Refusal{}},
		{"step 48 of 97", Rules{48, 0, 0}, 0, 97, true, 0, Refusal{CodeQty, 96}},
		{"step 48 of 144", Rules{48, 0, 0}, 0, 144, true, 0, Refusal{CodeQty, 96}},
		{"min 4 of 2", Rules{2, 4, 0}, 0, 2, true, 0, Refusal{CodeMin, 4}},
		{"min 4 of 4", Rules{2, 4, 0}, 0, 4, true, 0, Refusal{}},
		{"variants together", Rules{2, 4, 0}, 2, 2, true, 1, Refusal{}},
		{"variants together step", Rules{2, 0, 0}, 1, 2, true, 1, Refusal{CodeStep, 2}},
		{"owner step", Rules{2, 0, 5}, 0, 2, true, 0, Refusal{Code: CodeOwner}},
		{"owner min", Rules{1, 4, 3}, 0, 3, true, 0, Refusal{Code: CodeOwner}},
		{"owner wins over qty", Rules{2, 0, 5}, 0, 0, true, 0, Refusal{Code: CodeOwner}},
		{"lines full", Rules{1, 0, 0}, 0, 1, true, 50, Refusal{Code: CodeLines}},
		{"lines full existing line", Rules{1, 0, 0}, 0, 2, false, 50, Refusal{}},
		{"lines 49", Rules{1, 0, 0}, 0, 1, true, 49, Refusal{}},
	} {
		if got := Check(c.r, c.others, c.qty, c.newLine, c.lines); got != c.want {
			t.Errorf("%s: Check = %+v want %+v", c.name, got, c.want)
		}
	}
	if Check(ParseRules(nil, nil, nil), 0, 5, true, 0) != (Refusal{}) {
		t.Error("parsed defaults must accept 5")
	}
}

func TestRulesStock(t *testing.T) {
	for _, c := range []struct {
		avail   int
		tracked bool
		qty     int
		want    Refusal
	}{
		{0, false, 5, Refusal{}}, {0, true, 1, Refusal{Code: CodeSoldOut}}, {-2, true, 1, Refusal{Code: CodeSoldOut}},
		{3, true, 4, Refusal{CodeStock, 3}}, {3, true, 3, Refusal{}},
	} {
		if got := Stock(c.avail, c.tracked, c.qty); got != c.want {
			t.Errorf("Stock(%d,%v,%d) = %+v want %+v", c.avail, c.tracked, c.qty, got, c.want)
		}
	}
}

func TestRulesLines(t *testing.T) {
	if got := RuleLines(Rules{1, 0, 0}); len(got) != 0 {
		t.Errorf("defaults show %v", got)
	}
	want := []string{"Sold in 6s", "Minimum 12", "Limit 24 per order."}
	if got := RuleLines(Rules{6, 12, 24}); !slices.Equal(got, want) {
		t.Errorf("RuleLines = %v want %v", got, want)
	}
}

func TestRulesConflict(t *testing.T) {
	for _, c := range []struct {
		name string
		r    Rules
		want bool
	}{
		{"no max", Rules{Step: 6}, false},
		{"max not a multiple", Rules{Step: 6, Max: 10}, true},
		{"max a multiple", Rules{Step: 6, Max: 12}, false},
		{"max below min", Rules{Step: 1, Min: 12, Max: 6}, true},
		{"min rounds up past max", Rules{Step: 6, Min: 7, Max: 6}, true},
		{"single step", Rules{Step: 1, Max: 1}, false},
	} {
		if got := RulesConflict(c.r); got != c.want {
			t.Errorf("%s: RulesConflict(%+v) = %v, want %v", c.name, c.r, got, c.want)
		}
	}
}
