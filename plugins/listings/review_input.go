package main

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// reviewInput is one review as a visitor typed it, normalised.
type reviewInput struct {
	Entry    string
	Stars    int
	Text     string
	Month    string // YYYY-MM of the visit
	Name     string
	Email    string // lower case
	Declared bool
}

const (
	maxReviewName    = 60
	reviewMonthsBack = 36 // oldest visit month accepted
	reviewFormMonths = 24 // months the form offers
)

// linkRe finds a link or a bare domain: reviews and names never hold one.
var linkRe = regexp.MustCompile(`(?i)(://|\bwww\.|\b[a-z0-9-]{2,}\.(com|net|org|info|biz|io|co|uk|de|fr|es|it|nl|eu|app|dev|shop|online|site|xyz)\b)`)

var reviewMonthRe = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

// readReviewForm parses the form values e, stars, text, month, name, email and
// declare ("1"). The error keys are entry, stars, text_short, text_long,
// declare, link, month, name and email; none means the input is valid.
func readReviewForm(form url.Values, s settings) (reviewInput, []string) {
	in := reviewInput{
		Entry: strings.TrimSpace(form.Get("e")),
		Text:  strings.TrimSpace(plainText(form.Get("text"), true)),
		Month: strings.TrimSpace(form.Get("month")),
		Name:  strings.TrimSpace(plainText(form.Get("name"), false)),
		Email: strings.ToLower(strings.TrimSpace(form.Get("email"))),

		Declared: form.Get("declare") == "1",
	}
	var errs []string
	if !entryIDRe.MatchString(in.Entry) {
		errs = append(errs, "entry")
	}
	if n, err := strconv.Atoi(strings.TrimSpace(form.Get("stars"))); err == nil && n >= 1 && n <= 5 {
		in.Stars = n
	} else {
		errs = append(errs, "stars")
	}
	switch n := utf8.RuneCountInString(in.Text); {
	case n < s.ReviewMinChars:
		errs = append(errs, "text_short")
	case n > s.ReviewMaxChars:
		errs = append(errs, "text_long")
	}
	if !in.Declared {
		errs = append(errs, "declare")
	}
	if linkRe.MatchString(in.Text) || linkRe.MatchString(in.Name) {
		errs = append(errs, "link")
	}
	if !visitMonthOK(in.Month, now()) {
		errs = append(errs, "month")
	}
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > maxReviewName || strings.Contains(in.Name, "@") {
		errs = append(errs, "name")
	}
	if !reviewEmailOK(in.Email) {
		errs = append(errs, "email")
	}
	return in, errs
}

// visitMonthOK accepts YYYY-MM from 36 months back up to the current month.
func visitMonthOK(m string, at time.Time) bool {
	if !reviewMonthRe.MatchString(m) {
		return false
	}
	first := time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC)
	v, err := time.Parse("2006-01", m)
	return err == nil && !v.After(first) && !v.Before(first.AddDate(0, -reviewMonthsBack, 0))
}

// reviewEmailOK is validEmail plus exactly one '@' and a dot after it.
func reviewEmailOK(e string) bool {
	at := strings.IndexByte(e, '@')
	return len(e) >= 3 && validEmail(e) && at > 0 && strings.Count(e, "@") == 1 && strings.Contains(e[at:], ".")
}

// reviewMonth is one choice of the visit month field.
type reviewMonth struct{ V, L string }

// reviewMonths lists the last 24 months, newest first, labelled like "Nov 2026".
func reviewMonths(at time.Time) []reviewMonth {
	first := time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC)
	out := make([]reviewMonth, 0, reviewFormMonths)
	for i := 0; i < reviewFormMonths; i++ {
		m := first.AddDate(0, -i, 0)
		out = append(out, reviewMonth{V: m.Format("2006-01"), L: m.Format("Jan 2006")})
	}
	return out
}
