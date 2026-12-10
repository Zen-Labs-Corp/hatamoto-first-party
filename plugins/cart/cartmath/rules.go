package cartmath

import (
	"math"
	"strconv"
)

// Message codes a refusal can carry (CONTRACT.md § 5); the text lives with the
// plugin, not here.
const (
	CodeOwner   = "owner"
	CodeQty     = "qty"
	CodeLines   = "lines"
	CodeStep    = "step"
	CodeMin     = "min"
	CodeMax     = "max"
	CodeSoldOut = "soldout"
	CodeStock   = "stock"
)

// MaxLines is the most lines one cart holds; MaxLineQty the most units of one
// line (before the step rounds it down).
const (
	MaxLines   = 50
	MaxLineQty = 99
)

// Rules are a product's purchase rules, counted over all its variants together.
type Rules struct{ Step, Min, Max int }

// ParseRules reads quantity_step (1-48, default 1), min_per_order (0-480,
// default 0) and max_per_order (0 = none, up to 9999). A value that is out of
// range, not a whole number or of another type falls back to its default.
func ParseRules(step, min, max any) Rules {
	r := Rules{Step: 1}
	if n, ok := wholeNumber(step, 1, 48); ok {
		r.Step = n
	}
	if n, ok := wholeNumber(min, 0, 480); ok {
		r.Min = n
	}
	if n, ok := wholeNumber(max, 0, 9999); ok {
		r.Max = n
	}
	return r
}

// wholeNumber accepts a float64 with no fraction or a string of digits.
func wholeNumber(v any, lo, hi int) (int, bool) {
	var n int
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || x != math.Trunc(x) || x < float64(lo) || x > float64(hi) {
			return 0, false
		}
		n = int(x)
	case string:
		if !digits(x) || len(x) > 6 {
			return 0, false
		}
		n, _ = strconv.Atoi(x)
	default:
		return 0, false
	}
	return n, n >= lo && n <= hi
}

// LineCap is the largest quantity of one line: the largest multiple of step
// that is at most 99.
func LineCap(step int) int {
	if step < 1 {
		step = 1
	}
	return MaxLineQty / step * step
}

// Refusal is a message code with the number its text needs. An empty Code is
// an accepted change.
type Refusal struct {
	Code string
	N    int
}

// Check decides a new quantity for one line. others is the quantity of the
// other variants of the same product already in the cart, newQty the proposed
// quantity of this line, newLine whether the line is not in the cart yet and
// lines the cart's current line count. First failure wins.
func Check(r Rules, others, newQty int, newLine bool, lines int) Refusal {
	if r.Step < 1 {
		r.Step = 1
	}
	if r.Max > 0 && (r.Max%r.Step != 0 || r.Max < r.Min) {
		return Refusal{Code: CodeOwner}
	}
	if capQty := LineCap(r.Step); newQty < 1 || newQty > capQty {
		return Refusal{CodeQty, capQty}
	}
	if newLine && lines >= MaxLines {
		return Refusal{Code: CodeLines}
	}
	total := others + newQty
	if total%r.Step != 0 {
		return Refusal{CodeStep, r.Step}
	}
	if r.Min > 0 && total < r.Min {
		return Refusal{CodeMin, r.Min}
	}
	if r.Max > 0 && total > r.Max {
		return Refusal{CodeMax, r.Max}
	}
	return Refusal{}
}

// Stock checks a new line quantity against the units available. An untracked
// product is never refused; no units at all is "soldout".
func Stock(avail int, tracked bool, newQty int) Refusal {
	switch {
	case !tracked:
		return Refusal{}
	case avail <= 0:
		return Refusal{Code: CodeSoldOut}
	case newQty > avail:
		return Refusal{CodeStock, avail}
	}
	return Refusal{}
}

// RuleLines are the rule lines the buy box shows: "Sold in 6s", "Minimum 12",
// "Limit 2 per order."
func RuleLines(r Rules) []string {
	var out []string
	if r.Step > 1 {
		out = append(out, "Sold in "+strconv.Itoa(r.Step)+"s")
	}
	if r.Min > 0 {
		out = append(out, "Minimum "+strconv.Itoa(r.Min))
	}
	if r.Max > 0 {
		out = append(out, "Limit "+strconv.Itoa(r.Max)+" per order.")
	}
	return out
}

// RulesConflict reports a max_per_order the buy box can never satisfy: not a
// multiple of the step, or below the minimum rounded up to the step.
func RulesConflict(r Rules) bool {
	if r.Max == 0 {
		return false
	}
	if r.Step < 1 {
		r.Step = 1
	}
	lo := max(r.Min, r.Step)
	lo = (lo + r.Step - 1) / r.Step * r.Step
	return r.Max%r.Step != 0 || r.Max < lo
}
