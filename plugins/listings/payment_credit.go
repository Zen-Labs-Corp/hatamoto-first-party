package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// creditMemoTTL is how long the last example of an instance is reused.
const creditMemoTTL = 10 * time.Second

const (
	creditGoodTTL = 15 * time.Minute // a last good example serves a host error this long
	maxGoodCredit = 64
)

// creditMemo keeps the last example of this instance for 10 s, so the ~16
// calls of one render make one settings read and one row read.
type creditMemo struct {
	key      string
	at       time.Time
	ok       bool
	ex       creditExample
	currency string
	terms    []int
	lo, hi   int64
	// unavailable: credit_apr is set but host trouble kept the example out.
	unavailable bool
	// known: the settings were read (or a last good example served), so the
	// state is certain. statement is the credit statement of that same read.
	known     bool
	statement string
}

var (
	lastCredit creditMemo
	goodCredit = map[string]creditMemo{} // last good example per key, this instance
	creditSeen bool                      // the last good settings read had credit_apr set
)

// wholeNumber reads a JSON number or a digit string without a fraction.
func wholeNumber(raw json.RawMessage) (int64, bool) {
	t := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	if t == "" || t == "null" {
		return 0, false
	}
	n, err := strconv.ParseInt(t, 10, 64)
	return n, err == nil
}

// creditField is one field of the finance example of an entry (id) or of a
// price given in whole units. Any hidden example gives "". The field
// credit_unavailable is "1" when credit_apr is set and the example was lost to
// host trouble, and "" when credit is unset or the entry legitimately has no
// example. The field credit_state is "show", "unavailable", "none" or "" when
// the plugin cannot tell (cold instance, settings unreadable). The field
// credit_statement is the statement of the same settings read as the example.
func creditField(id, field string, price json.RawMessage, index int) string {
	m := creditExampleOf(id, price)
	if field == "credit_state" {
		switch {
		case m.ok:
			return "show"
		case m.unavailable:
			return "unavailable"
		case m.known:
			return "none"
		}
		return "" // cold instance, settings unreadable: cannot tell
	}
	if field == "credit_unavailable" {
		if !m.ok && m.unavailable {
			return "1"
		}
		return ""
	}
	if !m.ok {
		return ""
	}
	ex, cur := m.ex, m.currency
	units := func(minor int64) string { return strconv.FormatInt(minor/100, 10) }
	optional := func(minor int64) string {
		if minor == 0 {
			return ""
		}
		return formatMinor(minor, cur)
	}
	switch field {
	case "credit_show":
		return "1"
	case "credit_statement":
		return m.statement
	case "credit_price":
		return formatMinor(ex.PriceMinor, cur)
	case "credit_deposit":
		return formatMinor(ex.DepositMinor, cur)
	case "credit_amount":
		return formatMinor(ex.CreditMinor, cur)
	case "credit_monthly":
		return formatMinor(ex.Regular, cur)
	case "credit_fees":
		return formatMinor(ex.FeesMinor, cur)
	case "credit_total":
		return formatMinor(ex.TotalPayable, cur)
	case "credit_last":
		return optional(ex.Last)
	case "credit_final":
		return optional(ex.FinalMinor)
	case "credit_months":
		return strconv.Itoa(ex.Months)
	case "credit_count":
		return strconv.Itoa(ex.RegularCount)
	case "credit_rate":
		return percentText(ex.RateBP)
	case "credit_apr":
		return percentText(ex.APRbp)
	case "credit_deposit_input":
		return units(ex.DepositMinor)
	case "credit_deposit_min":
		return units(m.lo)
	case "credit_deposit_max":
		return units(m.hi)
	case "credit_price_input":
		return units(ex.PriceMinor)
	case "credit_term":
		if index >= 0 && index < len(m.terms) {
			return strconv.Itoa(m.terms[index])
		}
	}
	return ""
}

// creditExampleOf returns the memo for this call, building it when the last
// one is older than the TTL or belongs to another entry or price.
func creditExampleOf(id string, price json.RawMessage) creditMemo {
	key := id + "|" + string(price)
	if lastCredit.key == key && now().Sub(lastCredit.at) < creditMemoTTL {
		return lastCredit
	}
	m := creditMemo{key: key, at: now()}
	m.build(id, price)
	lastCredit = m
	return m
}

// readSettingsRetry reads the settings, once more after a host error.
func readSettingsRetry() (settings, bool) {
	if s, ok := readSettings(); ok {
		return s, true
	}
	return readSettings()
}

// fallback serves the last good example of this key when it is fresh enough,
// else marks the example unavailable when credit_apr was set at the last read.
func (m *creditMemo) fallback() {
	if g, ok := goodCredit[m.key]; ok && now().Sub(g.at) < creditGoodTTL {
		key, at := m.key, m.at
		*m = g
		m.key, m.at = key, at
		return
	}
	m.unavailable = creditSeen
}

func remember(m creditMemo) {
	if len(goodCredit) >= maxGoodCredit {
		clear(goodCredit)
	}
	goodCredit[m.key] = m
}

func (m *creditMemo) build(id string, price json.RawMessage) {
	s, ok := readSettingsRetry()
	if !ok {
		m.fallback()
		return
	}
	m.known, m.statement = true, s.creditStatement()
	creditSeen = s.CreditAPRSet && m.statement != ""
	if !s.CreditAPRSet {
		return
	}
	if m.statement == "" {
		return // an APR without its statement is never shown: state "none", like an unset APR
	}
	var minor int64
	m.currency = s.Currency
	if id != "" {
		e, ok, err := payRowE(id, s)
		if err != nil {
			m.fallback()
			return
		}
		if !ok || e.PriceMinor == nil || *e.PriceMinor < 1 || e.onRequest() {
			return
		}
		if p := attrText(e.Period); p != "" && p != "none" {
			return
		}
		minor = *e.PriceMinor
		if e.Currency != "" {
			m.currency = e.Currency
		}
	} else {
		units, ok := wholeNumber(price)
		if !ok || units < 1 || units > maxCreditPriceMinor/100 {
			return
		}
		minor = units * 100
	}
	choice, ok := creditDefaults(minor, s)
	if !ok {
		return
	}
	lo, hi, _ := depositBounds(minor, s)
	ex, ok := creditMaths(minor, choice.DepositMinor, choice.Months, creditTermsOf(s))
	if !ok {
		return
	}
	m.ok, m.ex, m.terms, m.lo, m.hi = true, ex, s.CreditTerms, lo, hi
	remember(*m)
}
