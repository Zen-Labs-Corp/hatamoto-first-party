package main

import (
	"slices"
	"time"
)

// maxHoldAttempts is how many candidate table sets one hold tries.
const maxHoldAttempts = 6

// holdSQL claims the cells of a table set and the counters of the party and
// records the hold and its booking, in ONE statement, so that nothing is
// ever claimed in part. Every claim is an insert that either wins its row
// or, when the row is a lapsed hold's, takes it over; a row that is anyone
// else's is not returned. The counter upsert is conditional on the row it
// finds: under READ COMMITTED the WHERE is evaluated again on the latest
// committed version, so two statements cannot both pass the last cover.
// The named CHECK on tb_holds (claims_held = claims_expected AND
// counts_held = counts_expected) then aborts the whole statement when any
// claim or counter was lost. Nothing here counts rows first and acts on the
// count later: a CTE's subqueries share one snapshot and would not see a
// competitor's commit.
// Arguments: $1 service id, $2 service name, $3 area id (or null), $4 area
// name, $5 start, $6 end, $7 party, $8 table ids (JSON), $9 cells (JSON,
// the first is the arrival cell), $10 hold minutes, $11 manage hash, $12
// calendar hash, $13 covers cap per cell, $14 arrivals cap per cell. The
// payment plan is written by the same statement: $15 pay kind, $16 rule id,
// $17 experience id, $18 experience name, $19 per guest cents, $20 pay cents,
// $21 no-show fee cents, $22 currency, $23 cancel-by instant (or null).
const holdSQL = `WITH p AS (SELECT $1::bigint AS sid, $7::int AS party, $13::int AS cap, $14::int AS pace,
  ARRAY(SELECT x::bigint FROM jsonb_array_elements_text($8::jsonb) WITH ORDINALITY AS a(x, o) ORDER BY o) AS tids,
  ARRAY(SELECT x::timestamptz FROM jsonb_array_elements_text($9::jsonb) WITH ORDINALITY AS a(x, o) ORDER BY o) AS cells),
hid AS (SELECT nextval('tb_holds_id_seq') AS id),
cl AS (INSERT INTO tb_table_claims (table_id, slot_at, hold_id, expires_at)
  SELECT t, c, hid.id, now() + make_interval(mins => $10::int) FROM p, hid, unnest(p.tids) AS t, unnest(p.cells) AS c
  ON CONFLICT (table_id, slot_at) DO UPDATE SET hold_id = EXCLUDED.hold_id, expires_at = EXCLUDED.expires_at
    WHERE tb_table_claims.booking_id IS NULL AND tb_table_claims.expires_at <= now()
  RETURNING 1),
sc AS (INSERT INTO tb_slot_counts AS k (service_id, slot_at, covers, arrivals)
  SELECT p.sid, x.c, p.party, CASE WHEN x.o = 1 THEN p.party ELSE 0 END FROM p, unnest(p.cells) WITH ORDINALITY AS x(c, o)
  ON CONFLICT (service_id, slot_at) DO UPDATE SET covers = k.covers + EXCLUDED.covers, arrivals = k.arrivals + EXCLUDED.arrivals
    WHERE k.covers + EXCLUDED.covers <= (SELECT cap FROM p)
      AND (EXCLUDED.arrivals = 0 OR k.arrivals + EXCLUDED.arrivals <= (SELECT pace FROM p))
  RETURNING 1),
h AS (INSERT INTO tb_holds (id, service_id, starts_at, party, table_ids, slots, claims_expected, claims_held, counts_expected, counts_held, expires_at)
  SELECT hid.id, p.sid, $5::timestamptz, p.party, p.tids, p.cells, cardinality(p.tids) * cardinality(p.cells), (SELECT count(*) FROM cl),
    cardinality(p.cells), (SELECT count(*) FROM sc), now() + make_interval(mins => $10::int)
  FROM p, hid RETURNING id, expires_at),
b AS (INSERT INTO tb_bookings (status, hold_id, service_id, service_name, area_id, area_name, starts_at, ends_at, party, table_ids, slots,
    claims_expected, claims_taken, counts_expected, counts_taken, manage_hash, ics_hash,
    pay_kind, pay_rule_id, experience_id, experience_name, per_guest_cents, pay_cents, noshow_fee_cents, currency, cancel_by)
  SELECT 'held', h.id, p.sid, $2, $3::bigint, $4, $5::timestamptz, $6::timestamptz, p.party, p.tids, p.cells,
    cardinality(p.tids) * cardinality(p.cells), cardinality(p.tids) * cardinality(p.cells), cardinality(p.cells), cardinality(p.cells), $11, $12,
    $15, $16::bigint, $17::bigint, $18, $19::bigint, $20::bigint, $21::bigint, $22, $23::timestamptz
  FROM p, h RETURNING id)
SELECT jsonb_build_object('hold_id', (SELECT id FROM h), 'booking_id', (SELECT id FROM b), 'expires_at', (SELECT expires_at FROM h))`

// releaseLapsedSQL ($1 batch size) deletes lapsed holds, frees the claims
// they still own, gives their counters back and marks their bookings
// expired. Hold rows are taken FOR UPDATE SKIP LOCKED, so it never waits for
// a confirm that holds the lock and never releases a hold that is being
// confirmed. A claim taken over by a newer hold carries that hold's id and
// is left alone. The counters change by ONE pre-aggregated delta per
// (service, cell): a row touched twice in one statement keeps only one change.
const releaseLapsedSQL = `WITH d AS (DELETE FROM tb_holds WHERE id IN (SELECT id FROM tb_holds WHERE expires_at <= now()
    ORDER BY expires_at LIMIT $1::int FOR UPDATE SKIP LOCKED) RETURNING id, service_id, party, slots),
cl AS (DELETE FROM tb_table_claims WHERE hold_id IN (SELECT id FROM d) AND booking_id IS NULL RETURNING 1),
dec AS (SELECT d.service_id, x.c AS slot_at, sum(d.party)::int AS covers, sum(CASE WHEN x.o = 1 THEN d.party ELSE 0 END)::int AS arrivals
  FROM d, unnest(d.slots) WITH ORDINALITY AS x(c, o) GROUP BY d.service_id, x.c),
sc AS (UPDATE tb_slot_counts k SET covers = GREATEST(0, k.covers - dec.covers), arrivals = GREATEST(0, k.arrivals - dec.arrivals)
  FROM dec WHERE k.service_id = dec.service_id AND k.slot_at = dec.slot_at RETURNING 1),
bk AS (UPDATE tb_bookings SET status = 'expired', updated_at = now() WHERE hold_id IN (SELECT id FROM d) AND status = 'held' RETURNING 1)
SELECT jsonb_build_object('released', (SELECT count(*) FROM d))`

// holdCapSQL ($1 the setting, 0 = automatic, $2 the automatic factor) tells
// whether the live holds reached the cap: the setting, or the larger of 20
// and the factor times the online tables.
const holdCapSQL = `SELECT to_jsonb((SELECT count(*) FROM tb_holds WHERE expires_at > now())
  >= CASE WHEN $1::bigint > 0 THEN $1::bigint ELSE GREATEST(20, $2::bigint * (SELECT count(*) FROM tb_tables WHERE online)) END)`

// holdCapFactor is the automatic hold cap per online table.
const holdCapFactor = 3

// releaseLapsed releases up to limit lapsed holds and returns how many.
func releaseLapsed(limit int) (int, error) {
	var out struct {
		Released int `json:"released"`
	}
	err := dbJSON(releaseLapsedSQL, &out, limit)
	return out.Released, err
}

// holdRequest is what the guest asked for: a local day and seating time of a
// service, a party and optionally an area code.
type holdRequest struct {
	Date      string // YYYY-MM-DD
	Time      string // HH:MM, local time of the venue
	Party     int
	Area      string // area code, "" = any
	ServiceID int64
	Exp       string // experience code; it decides the service, times and area
}

// holdResult is the outcome of a hold: Status is held, unavailable, busy or
// invalid. Secret is the manage secret of a held booking (shown only to the
// guest who made it; the database keeps hashes).
type holdResult struct {
	Status    string
	Secret    string
	BookingID int64
	HoldID    int64
	ExpiresAt string
}

// deskPartyMax is the largest party the desk enters; the tables bound it.
const deskPartyMax = 99

// holdOpts are the desk's options. They are never read from a request: the
// public hold route calls hold(r), which passes the zero value.
type holdOpts struct {
	Desk   bool    // staff entry: no online party max, busy cap, cut-off or window; full cover cap; no pacing; no deposit
	Tables []int64 // with Desk: exactly this table set, nil = any
}

// hold validates a request, makes room for the party in one statement and
// answers held, unavailable, busy or invalid. A lost race moves on to the
// next candidate table set, up to maxHoldAttempts.
func hold(r holdRequest) (holdResult, error) { return holdWith(r, holdOpts{}) }

// deskStart is the instant of a desk entry: a fifteen minute wall time between
// the service's first and last seating that is not before the current cell. It
// is the zero time otherwise.
func deskStart(svc service, day civilDate, hhmm string, loc *time.Location) time.Time {
	for _, at := range seatings(svc, day, loc) {
		if at.Format("15:04") == hhmm && !at.Before(now().Truncate(cellLen)) {
			return at
		}
	}
	return time.Time{}
}

// holdWith is hold with the desk's options. With Desk the area holds of paid
// private-space enquiries still apply: a table in a held area answers
// area_held.
func holdWith(r holdRequest, o holdOpts) (holdResult, error) {
	day, ok := parseDate(r.Date)
	if !ok || r.Party < 1 || (r.Exp == "" && r.ServiceID < 1) || (o.Desk && r.Exp != "") {
		return holdResult{Status: "invalid"}, nil
	}
	s, err := readEngineSettings()
	if err != nil {
		return holdResult{}, err
	}
	partyMax := s.PartyMax
	if o.Desk {
		partyMax = deskPartyMax
	}
	if r.Party > partyMax {
		return holdResult{Status: "invalid"}, nil
	}
	if _, err := releaseLapsed(50); err != nil {
		logStep("release", err) // not fatal: the takeover in the hold statement frees lapsed claims anyway
	}
	if !o.Desk {
		var full bool
		if err := dbJSON(holdCapSQL, &full, s.MaxHolds, holdCapFactor); err != nil {
			return holdResult{}, err
		}
		if full {
			return holdResult{Status: "busy"}, nil
		}
	}
	var x *expView
	if r.Exp != "" {
		if x, ok = loadExperience(r.Exp, s); !ok || r.Party < x.GuestsMin || r.Party > min(x.GuestsMax, s.PartyMax) {
			return holdResult{Status: "invalid"}, nil
		}
		r.ServiceID = x.ServiceID
	}
	v, err := loadDayFor(day, s, 0, o.Desk)
	if err != nil {
		return holdResult{}, err
	}
	var svc *service
	for i := range v.Services {
		if v.Services[i].ID == r.ServiceID {
			svc = &v.Services[i]
		}
	}
	if svc == nil {
		if o.Desk && slices.Contains(v.HeldServices, r.ServiceID) {
			return holdResult{Status: "area_held"}, nil
		}
		return holdResult{Status: "unavailable"}, nil
	}
	if o.Desk && slices.ContainsFunc(o.Tables, func(id int64) bool { return slices.Contains(v.HeldTables, id) }) {
		return holdResult{Status: "area_held"}, nil
	}
	// An experience has its own times and weekdays and keeps the table for its
	// own length; the engine's availability still decides everything else.
	var plan payPlan
	var start time.Time
	plansvc, dwell, area := *svc, time.Duration(0), r.Area
	if x == nil {
		if o.Desk {
			start = deskStart(*svc, day, r.Time, s.Loc)
		} else {
			for _, at := range seatings(*svc, day, s.Loc) {
				if at.Format("15:04") == r.Time {
					start = at
				}
			}
		}
		dwell = turnFor(*svc, r.Party)
	} else {
		start = experienceStart(x, day, r.Time, s.Loc)
		dwell = time.Duration(x.Minutes) * time.Minute
		plansvc.Turn = [4]int{x.Minutes, x.Minutes, x.Minutes, x.Minutes}
		if area, ok = experienceArea(x, v); !ok {
			return holdResult{Status: "unavailable"}, nil
		}
	}
	if start.IsZero() {
		return holdResult{Status: "invalid"}, nil
	}
	coverCap, paceLimit := v.coverCap(*svc), paceCap(*svc)
	if o.Desk {
		coverCap, paceLimit = v.fullCoverCap(*svc), noLimit
		if !v.countsAllowCap(plansvc, start, r.Party, coverCap, paceLimit) {
			return holdResult{Status: "unavailable"}, nil
		}
	} else if !bookable(start, s) || !v.countsAllow(plansvc, start, r.Party) {
		return holdResult{Status: "unavailable"}, nil
	}
	if o.Desk {
		plan = payPlan{} // the desk takes no deposit
	} else if x != nil {
		if plan, ok = expPlan(x, "", start, r.Party, s); !ok {
			return holdResult{Status: "invalid"}, nil
		}
	} else {
		// Read once per hold. A host error fails the hold: a booking must never
		// become free because the rules could not be read.
		rules, err := loadRules()
		if err != nil {
			return holdResult{}, err
		}
		plan = planFor(rules, svc.ID, start, r.Party, s)
	}
	secret, err := newSecret()
	if err != nil {
		return holdResult{}, err
	}
	key, err := hmacKey()
	if err != nil {
		return holdResult{}, err
	}
	manage := atRest(key, "manage", secret)
	ics := atRest(key, "ics", icsToken(key, secret))
	cs := cells(start, dwell)
	options := v.candidates(plansvc, start, r.Party, area)
	if o.Desk && o.Tables != nil {
		want := slices.Clone(o.Tables)
		slices.Sort(want)
		want = slices.Compact(want)
		options = slices.DeleteFunc(options, func(set []int64) bool {
			have := slices.Clone(set)
			slices.Sort(have)
			return !slices.Equal(have, want)
		})
	}
	for _, tables := range options[:min(maxHoldAttempts, len(options))] {
		areaID, areaName := v.areaOf(tables)
		out, err := runHold(holdArgs{Svc: *svc, AreaID: areaID, AreaName: areaName, Start: start, Dwell: dwell, Party: r.Party,
			Tables: tables, Cells: cs, HoldMin: s.HoldMin, Manage: manage, ICS: ics,
			CoverCap: coverCap, PaceCap: paceLimit, Plan: plan})
		if isLostRace(err) {
			continue
		}
		if err != nil {
			return holdResult{}, err
		}
		return holdResult{Status: "held", Secret: secret, BookingID: out.BookingID, HoldID: out.HoldID, ExpiresAt: out.ExpiresAt}, nil
	}
	return holdResult{Status: "unavailable"}, nil
}

// holdArgs are the arguments of one holdSQL statement.
type holdArgs struct {
	Svc      service
	AreaID   any // area id or nil
	AreaName string
	Start    time.Time
	Dwell    time.Duration
	Party    int
	Tables   []int64
	Cells    []time.Time // the first is the arrival cell
	HoldMin  int
	Manage   string // hashes at rest
	ICS      string
	CoverCap int
	PaceCap  int
	Plan     payPlan // zero value = none
}

type holdOut struct {
	HoldID    int64  `json:"hold_id"`
	BookingID int64  `json:"booking_id"`
	ExpiresAt string `json:"expires_at"`
}

// normalised is the table ids, sorted and unique (never nil), and the cells
// as UTC text in their order without repeats: one INSERT cannot claim a row
// twice.
func (a holdArgs) normalised() ([]int64, []string) {
	ids := slices.Clone(a.Tables)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if ids == nil {
		ids = []int64{}
	}
	cellText := make([]string, 0, len(a.Cells))
	for _, c := range a.Cells {
		text := c.UTC().Format(time.RFC3339)
		if !slices.Contains(cellText, text) {
			cellText = append(cellText, text)
		}
	}
	return ids, cellText
}

// runHold runs holdSQL once. Table ids and cells are sorted and made unique
// first: one INSERT cannot claim a row twice. A lost race is an error that
// isLostRace recognises.
func runHold(a holdArgs) (holdOut, error) {
	ids, cellText := a.normalised()
	var out holdOut
	args := append([]any{a.Svc.ID, a.Svc.Name, a.AreaID, a.AreaName, a.Start.UTC().Format(time.RFC3339),
		a.Start.Add(a.Dwell).UTC().Format(time.RFC3339), a.Party, jsonText(ids), jsonText(cellText), a.HoldMin, a.Manage, a.ICS,
		a.CoverCap, a.PaceCap}, a.Plan.args()...)
	err := dbJSON(holdSQL, &out, args...)
	return out, err
}

// args are the plan parameters $15..$23 of holdSQL. The zero plan is none, with
// NULL references, no amounts and no cancel-by instant.
func (p payPlan) args() []any {
	kind, cur := p.Kind, p.Currency
	if kind == "" {
		kind = "none"
	}
	if cur == "" {
		cur = "EUR"
	}
	var cancelBy any
	if !p.CancelBy.IsZero() {
		cancelBy = p.CancelBy.UTC().Format(time.RFC3339)
	}
	return []any{kind, p.RuleID, p.ExpID, p.ExpName, p.PerGuest, p.PayCents, p.NoShowFee, cur, cancelBy}
}

// experienceStart is the instant of an experience's start time on a local day,
// or the zero time when the experience does not run then: wrong weekday, a
// time it does not list, or a wall time that does not exist that day.
func experienceStart(x *expView, day civilDate, hhmm string, loc *time.Location) time.Time {
	m, ok := minutes(hhmm)
	if !ok || !slices.Contains(x.Weekdays, day.isoWeekday()) || !slices.Contains(x.Times, hhmm) {
		return time.Time{}
	}
	t := time.Date(day.Y, day.M, day.D, m/60, m%60, 0, 0, loc)
	if t.Hour() != m/60 || t.Minute() != m%60 || dateOf(t) != day {
		return time.Time{}
	}
	return t
}

// experienceArea is the area code an experience is restricted to ("" = any).
// An area the day view does not know (offline) is not bookable.
func experienceArea(x *expView, v dayView) (string, bool) {
	if x.AreaID == nil {
		return "", true
	}
	for _, a := range v.Areas {
		if a.ID == *x.AreaID {
			return a.Code, true
		}
	}
	return "", false
}

// areaOf is the area (id or nil, and name) of a table set: that of its first
// table. Covers mode has no tables and no area.
func (v dayView) areaOf(tableIDs []int64) (any, string) {
	if len(tableIDs) == 0 {
		return nil, ""
	}
	for _, t := range v.Tables {
		if t.ID != tableIDs[0] {
			continue
		}
		for _, a := range v.Areas {
			if a.ID == t.AreaID {
				return a.ID, a.Name
			}
		}
	}
	return nil, ""
}
