package main

import (
	"slices"
	"testing"
)

func TestSettingsCreditExample(t *testing.T) {
	h := newFakeHost(t)
	h.settings = `{}`
	s := loadSettings()
	if s.CreditAPRSet || !slices.Equal(s.CreditTerms, []int{24, 36, 48, 60}) || s.CreditMinDepositPct != 10 || s.CreditFinalPct != 0 || s.CreditFeesMinor != 0 {
		t.Fatalf("defaults = %+v", s)
	}
	cases := []struct {
		raw   string
		set   bool
		bp    int
		fees  int64
		terms []int
		frn   string
		stmt  string
	}{
		{`{"credit_apr":9.9}`, true, 990, 0, []int{24, 36, 48, 60}, "", ""},
		{`{"credit_apr":0}`, true, 0, 0, []int{24, 36, 48, 60}, "", ""},
		{`{"credit_apr":-1}`, false, 0, 0, []int{24, 36, 48, 60}, "", ""},
		{`{"credit_apr":120}`, false, 0, 0, []int{24, 36, 48, 60}, "", ""},
		{`{"credit_fees":195.5}`, false, 0, 19550, []int{24, 36, 48, 60}, "", ""},
		{`{"credit_terms":"60,24,24"}`, false, 0, 0, []int{24, 60}, "", ""},
		{`{"credit_terms":"60,abc"}`, false, 0, 0, []int{24, 36, 48, 60}, "", ""},
		{`{"credit_terms":"0,24"}`, false, 0, 0, []int{24, 36, 48, 60}, "", ""},
		{`{"credit_frn":"12 34"}`, false, 0, 0, []int{24, 36, 48, 60}, "", ""},
		{`{"credit_frn":"AB1234"}`, false, 0, 0, []int{24, 36, 48, 60}, "AB1234", ""},
		{"{\"credit_statement\":\"Hello\\u0007 there\\u0000.\"}", false, 0, 0, []int{24, 36, 48, 60}, "", "Hello  there ."},
	}
	for _, c := range cases {
		h.settings = c.raw
		s := loadSettings()
		if s.CreditAPRSet != c.set || s.CreditAPRbp != c.bp || s.CreditFeesMinor != c.fees ||
			!slices.Equal(s.CreditTerms, c.terms) || s.CreditFRN != c.frn || s.CreditStatement != c.stmt {
			t.Errorf("%s: got %+v", c.raw, s)
		}
	}
	h.settings = `{"credit_final_payment_percent":30,"credit_min_deposit_percent":"20"}`
	if s := loadSettings(); s.CreditFinalPct != 30 || s.CreditMinDepositPct != 20 {
		t.Errorf("percents = %d %d", s.CreditFinalPct, s.CreditMinDepositPct)
	}
}
