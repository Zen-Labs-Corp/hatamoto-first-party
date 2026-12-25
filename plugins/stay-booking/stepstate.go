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
	Q                               stayQuery
	Room, Rate, Step, Token, Arrive string // Arrive: the arrival picked on a home's calendar, no check-out yet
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
	validSteps = map[string]bool{stepTaken: true, stepRule: true, stepNoRate: true, stepExtraFull: true, stepPay: true, stepInvalid: true, stepHotelCap: true,
		stepCancelled: true, stepAsked: true, stepTryAgain: true,
		stepBalancePay: true, stepBalanceDone: true, stepBalanceFail: true}
)

// stateFromQuery reads the page_query map of a render. today is the hotel's
// date. The problem is a fixed key ("dates", "guests", "room", "rate"), "" when
// the state is fine; a request without dates is fine (the search form). A
// malformed token or an unknown step is dropped.
func stateFromQuery(m map[string]string, today string, limit *nightLimit) (stepState, string) {
	return readState(func(k string) string { return capRunes(m[k], maxFormValue) }, today, limit)
}

// stateFromForm reads the same keys from a form post.
func stateFromForm(v url.Values, today string, limit *nightLimit) (stepState, string) {
	return readState(func(k string) string { return formValue(v, k) }, today, limit)
}

func readState(get func(string) string, today string, limit *nightLimit) (stepState, string) {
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
	if s.Room != "" && in != "" && out == "" {
		return readArrival(get, s, today)
	}
	if !validStay(in, out, today, limit.get) {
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

// readArrival reads a room with a check-in and no check-out: the second step of
// a home's calendar. The arrival is a real day from today to the search horizon;
// the guests default to two adults and no children. Whether the room is a home
// is the page's call.
func readArrival(get func(string) string, s stepState, today string) (stepState, string) {
	in, err1 := time.Parse(dateLayout, get(qCheckin))
	t, err2 := time.Parse(dateLayout, today)
	if err1 != nil || err2 != nil || in.Before(t) || in.After(t.AddDate(0, 0, maxSearchAhead)) {
		return stepState{}, "dates"
	}
	adults, kids := 2, 0
	ok1, ok2 := true, true
	if v := get(qAdults); v != "" {
		adults, ok1 = boundedInt(v, 1, maxSearchAdults)
	}
	if v := get(qChildren); v != "" {
		kids, ok2 = boundedInt(v, 0, maxSearchKids)
	}
	if !ok1 || !ok2 {
		return stepState{}, "guests"
	}
	s.Arrive = in.Format(dateLayout)
	s.Q = stayQuery{Adults: adults, Children: kids}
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

// nightLimit is the longest stay a guest may search on this site. The answer
// can need a database read (a whole home on the site raises it to 90), so it
// is read at most once, and only for a stay over 30 nights.
type nightLimit struct {
	setting int64 // the max_stay_nights setting, 0 = per kind
	n       int   // 0 until read
}

func newNightLimit(s settings) *nightLimit { return &nightLimit{setting: s.MaxStayNights} }

// siteMaxNights is the setting when set, else 90 when an active room type is
// a whole home, else 30. A failed read gives 30.
var siteMaxNights = func(setting int64) int {
	if setting > 0 {
		return int(setting)
	}
	var out struct {
		Homes bool `json:"homes"`
	}
	if dbJSON(`SELECT jsonb_build_object('homes', EXISTS (SELECT 1 FROM stay_room_types WHERE active AND stay_kind = 'entire_place'))`, &out) == nil && out.Homes {
		return maxNightsCap
	}
	return maxSearchNights
}

// get reads and keeps the limit; a nil limit is the 30 nights of a hotel.
func (l *nightLimit) get() int {
	if l == nil {
		return maxSearchNights
	}
	if l.n == 0 {
		l.n = siteMaxNights(l.setting)
	}
	return l.n
}

// known is the limit without a database read: what get returned, else the
// setting, else 30. It words the "dates" problem.
func (l *nightLimit) known() int {
	switch {
	case l == nil:
		return maxSearchNights
	case l.n > 0:
		return l.n
	case l.setting > 0:
		return int(l.setting)
	}
	return maxSearchNights
}

// validStay checks the dates: real days, check-in not before today, 1 to 30
// nights (or up to limit(), asked only for a longer stay), check-out at most
// 730 days ahead.
func validStay(checkIn, checkOut, today string, limit func() int) bool {
	in, err1 := time.Parse(dateLayout, checkIn)
	out, err2 := time.Parse(dateLayout, checkOut)
	t, err3 := time.Parse(dateLayout, today)
	if err1 != nil || err2 != nil || err3 != nil || in.Before(t) {
		return false
	}
	n := int(out.Sub(in).Hours() / 24)
	if n < 1 || out.After(t.AddDate(0, 0, maxSearchAhead)) {
		return false
	}
	return n <= maxSearchNights || n <= limit()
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
	if s.Arrive != "" {
		set(qCheckin, s.Arrive)
		set(qAdults, strconv.Itoa(s.Q.Adults))
		set(qChildren, strconv.Itoa(s.Q.Children))
	}
	set(qRoom, s.Room)
	set(qRate, s.Rate)
	set(qToken, s.Token)
	set(qStep, s.Step)
	return q
}
