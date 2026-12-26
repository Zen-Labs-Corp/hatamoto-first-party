package main

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFunc("payment", paymentFunc) }

const maxPriceUnits = 999_999_999_999

// payInput is one payment estimate: the price in whole currency units.
type payInput struct {
	Price      int64
	DepositPct int
	RatePct    float64
	Years      int
}

// clampInput forces every figure into its bounds (price 1..maxPriceUnits,
// deposit 0..95 %, rate 0..25 % with two decimals, term 1..50 years). ok is
// false when the price is out of range: there is nothing to estimate.
func clampInput(in payInput) (payInput, bool) {
	if in.Price < 1 || in.Price > maxPriceUnits {
		return in, false
	}
	in.DepositPct = min(max(in.DepositPct, 0), 95)
	switch {
	case math.IsNaN(in.RatePct) || in.RatePct < 0:
		in.RatePct = 0
	case in.RatePct > 25:
		in.RatePct = 25
	}
	in.RatePct = math.Round(in.RatePct*100) / 100
	in.Years = min(max(in.Years, 1), 50)
	return in, true
}

// monthlyPayment is the repayment of a loan of price less the deposit over the
// term, in whole units: L*r / (1 - (1+r)^-n) with r the monthly rate and n the
// number of months, L/n when the rate is 0. The input must be clamped.
func monthlyPayment(in payInput) int64 {
	loan := float64(in.Price) * float64(100-in.DepositPct) / 100
	n := float64(in.Years * 12)
	r := in.RatePct / 1200
	if r == 0 {
		return int64(math.Round(loan / n))
	}
	return int64(math.Round(loan * r / (1 - math.Pow(1+r, -n))))
}

// payEntry is the part of an index row the payment estimate reads.
type payEntry struct {
	PriceMinor *int64 `json:"price_minor"`
	Currency   string `json:"currency"`
	Path       string `json:"path"`
	Period     any    `json:"period"`
	Qualifier  any    `json:"qualifier"`
	Status     string `json:"status"`
}

// payRow reads one published, not hidden entry. ok is false for an unknown
// id, a bad id or any host error.
func payRow(id string, s settings) (payEntry, bool) {
	e, ok, _ := payRowE(id, s)
	return e, ok
}

// payRowE is payRow that tells a missing row (found false, err nil) from host
// trouble (err set).
func payRowE(id string, s settings) (payEntry, bool, error) {
	if !entryIDRe.MatchString(id) {
		return payEntry{}, false, nil
	}
	var a argList
	sql := `SELECT jsonb_build_object('price_minor', price_minor, 'currency', currency, 'path', path,
 'period', facets -> ` + a.add(s.attr("price_period_attr")) + `::text,
 'qualifier', facets -> ` + a.add(s.attr("price_qualifier_attr")) + `::text, 'status', status)
 FROM lst_entries WHERE entity_id = ` + a.add(id) + `::text AND published AND ` + statusCond(s.HiddenStatuses, true).Build(&a)
	var e payEntry
	if err := dbJSON(sql, &e, a.args...); err != nil {
		var he *sdk.HostError
		if errors.As(err, &he) {
			return payEntry{}, false, err
		}
		return payEntry{}, false, nil
	}
	return e, true, nil
}

// onRequest reports whether the entry's price qualifier says the price is
// given on request: the stored price is then not shown anywhere.
func (e payEntry) onRequest() bool { return attrText(e.Qualifier) == "on_request" }

// payable reports whether the entry has a price the estimate applies to: a
// published price in range and no rent period.
func (e payEntry) payable() (int64, bool) {
	if e.PriceMinor == nil || e.onRequest() {
		return 0, false
	}
	if p := attrText(e.Period); p != "" && p != "none" {
		return 0, false
	}
	units := (*e.PriceMinor + 50) / 100
	return units, units >= 1 && units <= maxPriceUnits
}

// paymentFunc is the template func `plugin_listings_payment <entry id> [field]`.
// One argument gives "<deposit>;<monthly>;<years>;<rate>", two give the single
// value of deposit, monthly, years, rate or price. Nothing is stored. No
// price, a rent period, a bad argument or any host trouble gives "", never an
// error (a func that fails three times is paused). A field `=credit_<name>`
// answers `=` and the plain value, so an empty answer means the call failed or
// this instance has no shown example. Only credit_last and credit_final of a
// shown example answer a bare `=` (no such payment).
func paymentFunc(args []json.RawMessage) (out string, err error) {
	defer func() {
		if recover() != nil {
			out, err = "", nil
		}
	}()
	if len(args) < 1 || len(args) > 4 {
		return "", nil
	}
	var id, field string
	if json.Unmarshal(args[0], &id) != nil {
		return "", nil
	}
	if len(args) >= 2 && json.Unmarshal(args[1], &field) != nil {
		return "", nil
	}
	marked := strings.HasPrefix(field, "=credit_")
	if marked {
		field = field[1:]
	}
	if strings.HasPrefix(field, "credit_") {
		var price json.RawMessage
		index := -1
		if len(args) >= 3 {
			price = args[2]
		}
		if len(args) == 4 {
			if n, ok := wholeNumber(args[3]); ok {
				index = int(n)
			}
		}
		v := creditField(id, field, price, index)
		if !marked {
			return v, nil
		}
		// A marked field gives "=" and the value. Only a real value or a
		// legitimately empty optional one of a shown example is a success: any
		// other empty answer stays "" so the section gate fails closed.
		if v != "" || ((field == "credit_last" || field == "credit_final") && creditExampleOf(id, price).ok) {
			return "=" + v, nil
		}
		return "", nil
	}
	if len(args) > 2 {
		return "", nil
	}
	s, ok := readSettings()
	if !ok {
		return "", nil
	}
	e, ok := payRow(id, s)
	if !ok {
		return "", nil
	}
	price, ok := e.payable()
	if !ok {
		return "", nil
	}
	in, ok := clampInput(payInput{Price: price, DepositPct: s.PayDepositPct, RatePct: s.PayRatePct, Years: s.PayYears})
	if !ok {
		return "", nil
	}
	monthly := formatPrice(monthlyPayment(in)*100, e.Currency)
	deposit := strconv.Itoa(in.DepositPct)
	years := strconv.Itoa(in.Years)
	rate := strconv.FormatFloat(in.RatePct, 'f', -1, 64)
	if len(args) == 1 {
		return deposit + ";" + monthly + ";" + years + ";" + rate, nil
	}
	switch field {
	case "deposit":
		return deposit, nil
	case "monthly":
		return monthly, nil
	case "years":
		return years, nil
	case "rate":
		return rate, nil
	case "price":
		return strconv.FormatInt(in.Price, 10), nil
	}
	return "", nil
}
