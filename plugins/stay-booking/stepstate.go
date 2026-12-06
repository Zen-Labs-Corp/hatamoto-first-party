package main

import (
	"net/url"
	"regexp"
	"strconv"
	"time"
)

// stepState is the guest's place in the journey: the search, the chosen room
// and rate plan, the booking token and the step. Only the contract's page_query
// keys (names.go) are part of it. Prices, the offer and the extras are never
// state: the booking row holds them.
type stepState struct {
	Q                       stayQuery
	Room, Rate, Step, Token string
}

const (
	maxSearchNights = 30
	maxSearchAhead  = 730 // days from today to check-out
	maxSearchAdults = 8
	maxSearchKids   = 6
)

var (
	roomIDRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	rateCodeRe = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)
	validSteps = map[string]bool{stepTaken: true, stepNoRate: true, stepExtraFull: true, stepPay: true, stepInvalid: true, stepHotelCap: true,
		stepCancelled: true, stepAsked: true, stepTryAgain: true}
)

// stateFromQuery reads the page_query map of a render. today is the hotel's
// date. The problem is a fixed key ("dates", "guests", "room", "rate"), "" when
// the state is fine; a request without dates is fine (the search form). A
// malformed token or an unknown step is dropped.
func stateFromQuery(m map[string]string, today string) (stepState, string) {
	return readState(func(k string) string { return capRunes(m[k], maxFormValue) }, today)
}

// stateFromForm reads the same keys from a form post.
func stateFromForm(v url.Values, today string) (stepState, string) {
	return readState(func(k string) string { return formValue(v, k) }, today)
}

func readState(get func(string) string, today string) (stepState, string) {
	var s stepState
	if tok := get(qToken); tokenRe.MatchString(tok) {
		s.Token = tok
	}
	if st := get(qStep); validSteps[st] {
		s.Step = st
	}
	if code := get(qRate); code != "" {
		if !rateCodeRe.MatchString(code) {
			return stepState{}, "rate"
		}
		s.Rate = code
	}
	if room := get(qRoom); room != "" {
		if !roomIDRe.MatchString(room) {
			return stepState{}, "room"
		}
		s.Room = room
	}
	in, out := get(qCheckin), get(qCheckout)
	if in == "" && out == "" {
		return s, ""
	}
	if !validStay(in, out, today) {
		return stepState{}, "dates"
	}
	adults, ok1 := boundedInt(get(qAdults), 1, maxSearchAdults)
	kids, ok2 := boundedInt(orZero(get(qChildren)), 0, maxSearchKids)
	if !ok1 || !ok2 {
		return stepState{}, "guests"
	}
	s.Q = stayQuery{CheckIn: in, CheckOut: out, Adults: adults, Children: kids}
	return s, ""
}

func orZero(v string) string {
	if v == "" {
		return "0"
	}
	return v
}

func boundedInt(v string, lo, hi int) (int, bool) {
	n, err := strconv.Atoi(v)
	return n, err == nil && n >= lo && n <= hi
}

// validStay checks the dates: real days, check-in not before today, 1 to 30
// nights, check-out at most 730 days ahead.
func validStay(checkIn, checkOut, today string) bool {
	in, err1 := time.Parse(dateLayout, checkIn)
	out, err2 := time.Parse(dateLayout, checkOut)
	t, err3 := time.Parse(dateLayout, today)
	if err1 != nil || err2 != nil || err3 != nil || in.Before(t) {
		return false
	}
	n := int(out.Sub(in).Hours() / 24)
	return n >= 1 && n <= maxSearchNights && !out.After(t.AddDate(0, 0, maxSearchAhead))
}

// extrasFromForm lists the extra ids of a post: every `extra` value that is a
// positive integer, once each, at most 16. Whether an id is offered is the
// database's call.
func extrasFromForm(v url.Values) []int64 {
	var ids []int64
	seen := map[int64]bool{}
	for _, raw := range v[fExtra] {
		id, err := strconv.ParseInt(capRunes(raw, 20), 10, 64)
		if err != nil || id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		if ids = append(ids, id); len(ids) == maxExtras {
			break
		}
	}
	return ids
}

// query is the canonical query string of the state. It carries the contract's
// keys only, so a price or any other field of the request never travels on.
func (s stepState) query() url.Values {
	q := url.Values{}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	if s.Q.CheckIn != "" {
		set(qCheckin, s.Q.CheckIn)
		set(qCheckout, s.Q.CheckOut)
		set(qAdults, strconv.Itoa(s.Q.Adults))
		set(qChildren, strconv.Itoa(s.Q.Children))
	}
	set(qRoom, s.Room)
	set(qRate, s.Rate)
	set(qToken, s.Token)
	set(qStep, s.Step)
	return q
}
