package main

// guestCal is what the guest calendar of one whole home reads in one
// statement: the nights that are gone, the stay rules and the plans that sell
// it. From and To are the dates the data covers (nights outside count as free).
type guestCal struct {
	Found     bool          `json:"found"`
	Kind      string        `json:"stay_kind"`
	Turnover  int           `json:"turnover_nights"`
	Units     int           `json:"units"`        // active units of the type
	Live      []string      `json:"live"`         // nights with a live row on ANY unit of the type
	Closed    []dateSpan    `json:"closed"`       // hotel- or type-level closed ranges
	UnitShut  []unitSpan    `json:"unit_closed"`  // unit-level closed ranges
	Rules     []restriction `json:"restrictions"` // rows of the type or of every type
	Plans     []int64       `json:"plans"`        // active plan ids
	From, To  string        `json:"-"`
	MaxNights int           `json:"-"` // longest stay, filled by the caller
}

// dateSpan is a range of nights, first and last inclusive.
type dateSpan struct {
	First string `json:"first_night"`
	Last  string `json:"last_night"`
}

// unitSpan is a closed range of one unit.
type unitSpan struct {
	Unit  int64  `json:"unit_id"`
	First string `json:"first_night"`
	Last  string `json:"last_night"`
}

// calDay is one day of the guest calendar. State is "free" (a stay can start),
// "noarrive" (the night is free but no stay can start) or "taken".
type calDay struct{ Date, State string }

// Calendar states of a day.
const (
	dayFree     = "free"
	dayTaken    = "taken"
	dayNoArrive = "noarrive"
)

// calWindowPad widens the read on each side: the longest turnover of a home.
const calWindowPad = 3

// guestCalendarSQL reads everything the guest calendar needs in one statement.
// Arguments: $1 room type id, $2 first date, $3 last date. The window is
// widened by 3 days each side (the longest turnover). A night is live when it
// is booked, imported, or held and not lapsed (the rule of availabilitySQL);
// any unit of the type makes it live (a whole home). found is false for an
// unknown or inactive room type.
const guestCalendarSQL = `WITH w AS (SELECT $1::text AS rt, $2::date - 3 AS f, $3::date + 3 AS t),
r AS (SELECT x.id, x.stay_kind, x.turnover_nights FROM stay_room_types x, w WHERE x.id = w.rt AND x.active),
u AS (SELECT su.id FROM stay_units su, w WHERE su.room_type_id = w.rt AND su.active)
SELECT jsonb_build_object(
  'found', EXISTS (SELECT 1 FROM r),
  'stay_kind', COALESCE((SELECT stay_kind FROM r), ''),
  'turnover_nights', COALESCE((SELECT turnover_nights FROM r), 0),
  'units', (SELECT count(*) FROM u),
  'live', COALESCE((SELECT jsonb_agg(to_char(d.night, 'YYYY-MM-DD') ORDER BY d.night) FROM (
      SELECT DISTINCT n.night FROM stay_nights n, w
      WHERE n.unit_id IN (SELECT su.id FROM stay_units su WHERE su.room_type_id = w.rt)
        AND n.night >= w.f AND n.night <= w.t
        AND (n.booking_id IS NOT NULL OR n.expires_at > now())) d), '[]'::jsonb),
  'closed', COALESCE((SELECT jsonb_agg(jsonb_build_object(
      'first_night', to_char(c.first_night, 'YYYY-MM-DD'), 'last_night', to_char(c.last_night, 'YYYY-MM-DD')) ORDER BY c.id)
    FROM stay_closed_dates c, w
    WHERE c.unit_id IS NULL AND (c.room_type_id IS NULL OR c.room_type_id = w.rt)
      AND c.first_night <= w.t AND c.last_night >= w.f), '[]'::jsonb),
  'unit_closed', COALESCE((SELECT jsonb_agg(jsonb_build_object(
      'unit_id', c.unit_id, 'first_night', to_char(c.first_night, 'YYYY-MM-DD'), 'last_night', to_char(c.last_night, 'YYYY-MM-DD')) ORDER BY c.id)
    FROM stay_closed_dates c, w
    WHERE c.unit_id IN (SELECT id FROM u) AND c.first_night <= w.t AND c.last_night >= w.f), '[]'::jsonb),
  'restrictions', COALESCE((SELECT jsonb_agg(jsonb_build_object(
      'rate_plan_id', z.rate_plan_id, 'room_type_id', z.room_type_id,
      'first_night', to_char(z.first_night, 'YYYY-MM-DD'), 'last_night', to_char(z.last_night, 'YYYY-MM-DD'),
      'min_stay', z.min_stay, 'closed_arrival', z.closed_arrival, 'closed_departure', z.closed_departure,
      'arrival_days', z.arrival_days, 'departure_days', z.departure_days) ORDER BY z.id)
    FROM stay_restrictions z, w
    WHERE (z.room_type_id IS NULL OR z.room_type_id = w.rt) AND z.first_night <= w.t AND z.last_night >= w.f), '[]'::jsonb),
  'plans', COALESCE((SELECT jsonb_agg(p.id ORDER BY p.id) FROM stay_rate_plans p WHERE p.active), '[]'::jsonb)
)`

// loadGuestCal reads the calendar data of a room type for the dates from..to in
// one statement. ok is false for an unknown or inactive room type.
func loadGuestCal(roomType, from, to string) (guestCal, bool, error) {
	var c guestCal
	if err := dbJSON(guestCalendarSQL, &c, roomType, from, to); err != nil {
		return guestCal{}, false, err
	}
	c.From, c.To = addDays(from, -calWindowPad), addDays(to, calWindowPad)
	return c, c.Found, nil
}

// calIndex are the nights of a guestCal as sets.
type calIndex struct {
	c     guestCal
	live  map[string]bool
	shut  map[string]bool // closed at hotel or type level, or on every active unit
	today string
}

// newCalIndex expands the ranges of c. Dates outside c.From..c.To are not
// known and read as free.
func newCalIndex(c guestCal, today string) calIndex {
	x := calIndex{c: c, live: map[string]bool{}, shut: map[string]bool{}, today: today}
	for _, d := range c.Live {
		x.live[d] = true
	}
	span := func(set map[string]bool, first, last string) {
		if c.From != "" {
			first, last = max(first, c.From), min(last, c.To)
		}
		for d := first; d <= last; d = addDays(d, 1) {
			set[d] = true
		}
	}
	for _, s := range c.Closed {
		span(x.shut, s.First, s.Last)
	}
	perUnit := map[string]map[int64]bool{}
	for _, s := range c.UnitShut {
		days := map[string]bool{}
		span(days, s.First, s.Last)
		for d := range days {
			if perUnit[d] == nil {
				perUnit[d] = map[int64]bool{}
			}
			perUnit[d][s.Unit] = true
		}
	}
	for d, units := range perUnit {
		if c.Units > 0 && len(units) >= c.Units {
			x.shut[d] = true
		}
	}
	return x
}

// taken reports a night that cannot be slept: in the past, live, closed, or
// the home has no active unit.
func (x calIndex) taken(d string) bool {
	return d < x.today || x.live[d] || x.shut[d] || x.c.Units == 0
}

// matching are the restrictions that apply to a plan.
func (c guestCal) matching(plan int64) []restriction {
	var out []restriction
	for _, r := range c.Rules {
		if r.RatePlanID == nil || *r.RatePlanID == plan {
			out = append(out, r)
		}
	}
	return out
}

// stayOK reports whether a stay of n nights from arrive is free: every night
// untaken and no live night in the turnover windows around it.
func (x calIndex) stayOK(arrive string, n int) bool {
	tn := x.c.Turnover
	for i := -tn; i < n+tn; i++ {
		d := addDays(arrive, i)
		if (i >= 0 && i < n && x.taken(d)) || ((i < 0 || i >= n) && x.live[d]) {
			return false
		}
	}
	return true
}

// planDepartures lists the valid check-out dates of one plan for an arrival:
// the arrival and departure rules of refusal() on the stay, nights up to
// MaxNights, no taken night, turnover kept.
func (x calIndex) planDepartures(plan int64, arrive string) []string {
	return x.planDeparturesUpTo(plan, arrive, 0)
}

// planDeparturesUpTo is planDepartures that stops after limit dates (0 = all).
// The calendar grid only asks whether a day has any, so it stops at the first;
// walking every night of every plan for every day made a month grid cost about
// 70 ms of CPU (qa L4).
func (x calIndex) planDeparturesUpTo(plan int64, arrive string, limit int) []string {
	rules := x.c.matching(plan)
	minStay, arriveDays, closedIn := 1, 127, false
	for _, r := range rules {
		if arrive < r.First || arrive > r.Last {
			continue
		}
		closedIn = closedIn || r.ClosedArrival
		if r.MinStay != nil {
			minStay = max(minStay, *r.MinStay)
		}
		if r.ArrivalDays != nil {
			arriveDays &= *r.ArrivalDays
		}
	}
	if closedIn || arriveDays&weekdayBit(arrive) == 0 {
		return nil
	}
	var out []string
	for n := 1; n <= x.c.MaxNights; n++ {
		if x.taken(addDays(arrive, n-1)) {
			break
		}
		co := addDays(arrive, n)
		if n < minStay || !x.stayOK(arrive, n) || !departAllowed(rules, co) {
			continue
		}
		out = append(out, co)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// departAllowed applies closed_departure and departure_days of the rules that
// cover the check-out day.
func departAllowed(rules []restriction, co string) bool {
	days := 127
	for _, r := range rules {
		if co < r.First || co > r.Last {
			continue
		}
		if r.ClosedDeparture {
			return false
		}
		if r.DepartureDays != nil {
			days &= *r.DepartureDays
		}
	}
	return days&weekdayBit(co) != 0
}

// arrivable reports whether a stay can start on day: some plan has a valid
// check-out for it.
func (x calIndex) arrivable(day string) bool {
	if x.taken(day) {
		return false
	}
	for _, p := range x.c.Plans {
		if len(x.planDeparturesUpTo(p, day, 1)) > 0 {
			return true
		}
	}
	return false
}

// guestDays is the state of every day from..to (inclusive). today is the
// hotel's date; days before it are taken.
func guestDays(c guestCal, today, from, to string) []calDay {
	x := newCalIndex(c, today)
	var out []calDay
	for d := from; d <= to; d = addDays(d, 1) {
		state := dayTaken
		switch {
		case x.taken(d):
		case x.arrivable(d):
			state = dayFree
		default:
			state = dayNoArrive
		}
		out = append(out, calDay{Date: d, State: state})
	}
	return out
}

// stateOf maps each date of a day list to its state.
func stateOf(days []calDay) map[string]string {
	m := map[string]string{}
	for _, d := range days {
		m[d.Date] = d.State
	}
	return m
}

// departures are the valid check-out dates for an arrival: the union over the
// plans that allow it. Empty when the arrival itself is not startable.
func departures(c guestCal, arrive, today string) map[string]bool {
	x := newCalIndex(c, today)
	out := map[string]bool{}
	if x.taken(arrive) {
		return out
	}
	for _, p := range c.Plans {
		for _, d := range x.planDepartures(p, arrive) {
			out[d] = true
		}
	}
	return out
}

// arrivable reports whether a stay can start on day.
func arrivable(c guestCal, today, day string) bool { return newCalIndex(c, today).arrivable(day) }
