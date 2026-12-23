package main

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// answers holds one step's answers by field key. A multi field has several
// values, every other field one. A yes or no follow-up is kept under
// "<key>.more". Empty answers are left out.
type answers map[string][]string

// Caps in characters (runes) of one typed answer.
const (
	capShort    = 200
	capLong     = 4000
	capAddress  = 500
	capNumber   = 20
	capFollowUp = 1000
)

var emailShapeRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// readStepAnswers reads the posted answers of one step. Values are trimmed,
// choices outside the options are dropped. tooLong is true when any typed
// value is over its cap; the caller then saves nothing.
func readStepAnswers(st formStep, v url.Values) (a answers, tooLong bool) {
	a = answers{}
	for _, f := range st.Fields {
		raw := v[prefixAnswer+f.Key]
		switch f.Type {
		case typeMulti:
			var got []string
			for _, x := range raw {
				x = strings.TrimSpace(x)
				if slices.Contains(f.Options, x) && !slices.Contains(got, x) {
					got = append(got, x)
				}
			}
			if len(got) > 0 {
				a[f.Key] = got
			}
		case typeChoice, typeScale:
			opts := f.Options
			if f.Type == typeScale {
				opts = f.Buckets
			}
			if x := first(raw); slices.Contains(opts, x) {
				a[f.Key] = []string{x}
			}
		case typeYesNo:
			if x := first(raw); x == "yes" || x == "no" {
				a[f.Key] = []string{x}
			}
			if x := first(v[prefixFollowUp+f.Key]); x != "" {
				if utf8.RuneCountInString(x) > capFollowUp {
					tooLong = true
				} else {
					a[f.Key+".more"] = []string{x}
				}
			}
		case typeConsent:
			if first(raw) == "yes" {
				a[f.Key] = []string{"yes"}
			}
		default:
			x := first(raw)
			if x == "" {
				continue
			}
			if utf8.RuneCountInString(x) > capOf(f.Type) {
				tooLong = true
				continue
			}
			a[f.Key] = []string{x}
		}
	}
	return a, tooLong
}

// capOf is the character cap of a typed field (D21).
func capOf(t string) int {
	switch t {
	case typeTextarea:
		return capLong
	case typeAddress:
		return capAddress
	case typeNumber, typeDate:
		return capNumber
	}
	return capShort
}

// first returns the trimmed first value, or "".
func first(vals []string) string {
	if len(vals) == 0 {
		return ""
	}
	return strings.TrimSpace(vals[0])
}

// validateStep returns the friendly message of every invalid field, by key.
// The messages never carry an answer. guardianSigns only changes the wording
// of the signature message.
func validateStep(st formStep, a answers, guardianSigns bool) map[string]string {
	errs := map[string]string{}
	for _, f := range st.Fields {
		val := ""
		if v := a[f.Key]; len(v) > 0 {
			val = v[0]
		}
		if len(a[f.Key]) == 0 {
			switch {
			case f.Type == typeConsent && f.Text == consentNews:
			case f.Type == typeConsent:
				errs[f.Key] = "Please tick the box to continue."
			case f.Type == typeSignature && guardianSigns:
				errs[f.Key] = "Please type the full name of the parent or guardian."
			case f.Type == typeSignature:
				errs[f.Key] = "Please type your full name."
			case f.Required:
				errs[f.Key] = "Please answer this question."
			}
			continue
		}
		switch f.Type {
		case typeEmail:
			if !emailShapeRe.MatchString(val) {
				errs[f.Key] = "Please enter an email address like name@example.com."
			}
		case typeDate:
			if _, err := time.Parse("2006-01-02", val); err != nil {
				errs[f.Key] = "Please enter a date as YYYY-MM-DD."
			}
		case typeNumber:
			if n, err := strconv.ParseFloat(val, 64); err != nil || n != n || n > 1e15 || n < -1e15 {
				errs[f.Key] = "Please enter a number."
			}
		}
	}
	return errs
}

// flagsOf counts the answers that match a flag_if, over the steps by 1-based
// index (CONTRACT section 16).
func flagsOf(d definition, all map[int]answers) int {
	n := 0
	for i, st := range d.Steps {
		a := all[i+1]
		for _, f := range st.Fields {
			if f.FlagIf != "" && slices.Contains(a[f.Key], f.FlagIf) {
				n++
			}
		}
	}
	return n
}

// ageOn returns the age in whole years on today for a YYYY-MM-DD birth date.
// ok is false when the date does not parse or lies after today.
func ageOn(birth string, today time.Time) (int, bool) {
	b, err := time.Parse("2006-01-02", birth)
	if err != nil {
		return 0, false
	}
	y, m, d := today.Date()
	age := y - b.Year()
	if m < b.Month() || (m == b.Month() && d < b.Day()) {
		age--
	}
	if age < 0 {
		return 0, false
	}
	return age, true
}

// visibleSteps lists the 1-based indexes of the steps a person sees;
// guardian_only steps only when a guardian signs.
func visibleSteps(d definition, guardian bool) []int {
	var out []int
	for i, st := range d.Steps {
		if st.GuardianOnly && !guardian {
			continue
		}
		out = append(out, i+1)
	}
	return out
}

// marshalAnswers encodes a step's answers as the compact JSON that is sealed.
func marshalAnswers(a answers) ([]byte, error) {
	return json.Marshal(map[string][]string(a))
}

// unmarshalAnswers decodes what marshalAnswers wrote.
func unmarshalAnswers(raw []byte) (answers, error) {
	a := answers{}
	if err := json.Unmarshal(raw, (*map[string][]string)(&a)); err != nil {
		return answers{}, err
	}
	return a, nil
}
