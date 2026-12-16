package main

import (
	"sort"
	"time"
)

// noLimit is the cap of a limit that is switched off.
const noLimit = 1_000_000

// availabilitySQL reads everything one day's availability needs in one
// statement and returns one jsonb document ($1 the local day, $2 its ISO
// weekday, $3 and $4 the window of cells to read, $5 the walkin_default_pct
// setting, $6 a booking to leave out, 0 for none, $7 whether the desk reads it: the
// desk also sees the tables and areas that are not bookable online). It does not lock: it
// decides what to offer, never what to give. A hold decides that, in one
// statement, on the rows themselves. An enquiry's paid hold closes an area (or
// every area, and the covers-mode services, for an exclusive space) for the
// whole date. A table block closes the cells it covers for that table, like a
// claim does.
const availabilitySQL = `WITH svc AS (
  SELECT s.* FROM tb_services s
  WHERE $2::int = ANY(s.weekdays)
    AND NOT EXISTS (SELECT 1 FROM tb_closures c WHERE c.first_day <= $1::date AND c.last_day >= $1::date
      AND (c.service_id IS NULL OR c.service_id = s.id))
    AND NOT (s.mode = 'covers' AND EXISTS (SELECT 1 FROM tb_area_holds h WHERE h.day = $1::date AND h.all_areas))
),
ar AS (SELECT a.id, a.name, a.code FROM tb_areas a WHERE (a.online OR $7::bool)
  AND NOT EXISTS (SELECT 1 FROM tb_area_holds h WHERE h.day = $1::date AND (h.all_areas OR h.area_id = a.id))),
tb AS (SELECT t.id, t.label, t.area_id, t.min_seats, t.max_seats FROM tb_tables t JOIN ar ON ar.id = t.area_id WHERE (t.online OR $7::bool)),
cb AS (SELECT c.id, c.min_seats, c.max_seats,
    (SELECT jsonb_agg(ct.table_id ORDER BY ct.table_id) FROM tb_combo_tables ct WHERE ct.combo_id = c.id) AS table_ids
  FROM tb_combos c),
bk AS (SELECT b.table_id, g AS slot_at FROM tb_table_blocks b
  CROSS JOIN LATERAL generate_series(to_timestamp(floor(extract(epoch FROM b.starts_at) / 900) * 900),
    b.ends_at - interval '1 microsecond', interval '15 minutes') AS g
  WHERE b.starts_at < $4::timestamptz AND b.ends_at > $3::timestamptz
    AND g >= $3::timestamptz AND g < $4::timestamptz),
cl AS (SELECT table_id, jsonb_agg(extract(epoch FROM slot_at)::bigint ORDER BY slot_at) AS cells
  FROM (SELECT table_id, slot_at FROM tb_table_claims
    WHERE slot_at >= $3::timestamptz AND slot_at < $4::timestamptz
      AND (booking_id IS NOT NULL OR expires_at > now()) AND booking_id IS DISTINCT FROM $6::bigint
    UNION SELECT table_id, slot_at FROM bk) u
  GROUP BY table_id),
ct AS (SELECT service_id, extract(epoch FROM slot_at)::bigint AS slot, covers, arrivals FROM tb_slot_counts
  WHERE slot_at >= $3::timestamptz AND slot_at < $4::timestamptz AND (covers > 0 OR arrivals > 0))
SELECT jsonb_build_object(
  'services', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', id, 'name', name, 'first', first_seating, 'last', last_seating,
      'turn', jsonb_build_array(turn_1_2, turn_3_4, turn_5_6, turn_7_plus), 'pace', pacing_covers, 'mode', mode,
      'covers_cap', covers_cap, 'walkin', COALESCE(walkin_pct, $5::int), 'confirm_text', confirm_text)
      ORDER BY first_seating, name, id) FROM svc), '[]'::jsonb),
  'areas', COALESCE((SELECT jsonb_agg(to_jsonb(ar) ORDER BY id) FROM ar), '[]'::jsonb),
  'tables', COALESCE((SELECT jsonb_agg(to_jsonb(tb) ORDER BY max_seats, id) FROM tb), '[]'::jsonb),
  'combos', COALESCE((SELECT jsonb_agg(to_jsonb(cb) ORDER BY max_seats, id) FROM cb), '[]'::jsonb),
  'claims', COALESCE((SELECT jsonb_agg(to_jsonb(cl)) FROM cl), '[]'::jsonb),
  'counts', COALESCE((SELECT jsonb_agg(to_jsonb(ct)) FROM ct), '[]'::jsonb),
  'self', (SELECT jsonb_build_object('service_id', b.service_id, 'party', b.party,
      'slots', (SELECT COALESCE(jsonb_agg(extract(epoch FROM x)::bigint), '[]'::jsonb) FROM unnest(b.slots) AS x))
    FROM tb_bookings b WHERE b.id = $6::bigint AND b.status = 'confirmed'),
  'held', jsonb_build_object(
    'all', EXISTS (SELECT 1 FROM tb_area_holds h WHERE h.day = $1::date AND h.all_areas),
    'tables', COALESCE((SELECT jsonb_agg(t.id ORDER BY t.id) FROM tb_tables t WHERE EXISTS (SELECT 1 FROM tb_area_holds h
      WHERE h.day = $1::date AND (h.all_areas OR h.area_id = t.area_id))), '[]'::jsonb),
    'services', COALESCE((SELECT jsonb_agg(s.id ORDER BY s.id) FROM tb_services s
      WHERE $2::int = ANY(s.weekdays) AND s.mode = 'covers'
        AND EXISTS (SELECT 1 FROM tb_area_holds h WHERE h.day = $1::date AND h.all_areas)
        AND NOT EXISTS (SELECT 1 FROM tb_closures c WHERE c.first_day <= $1::date AND c.last_day >= $1::date
          AND (c.service_id IS NULL OR c.service_id = s.id))), '[]'::jsonb)))`

type availArea struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
}

type availTable struct {
	ID       int64  `json:"id"`
	Label    string `json:"label"`
	AreaID   int64  `json:"area_id"`
	MinSeats int    `json:"min_seats"`
	MaxSeats int    `json:"max_seats"`
}

type availCombo struct {
	ID       int64   `json:"id"`
	MinSeats int     `json:"min_seats"`
	MaxSeats int     `json:"max_seats"`
	TableIDs []int64 `json:"table_ids"`
}

type dayServiceRow struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	First       string `json:"first"`
	Last        string `json:"last"`
	Turn        [4]int `json:"turn"`
	Pace        int    `json:"pace"`
	Mode        string `json:"mode"`
	CoversCap   *int   `json:"covers_cap"`
	Walkin      int    `json:"walkin"`
	ConfirmText string `json:"confirm_text"`
}

type availabilityDoc struct {
	Services []dayServiceRow `json:"services"`
	Areas    []availArea     `json:"areas"`
	Tables   []availTable    `json:"tables"`
	Combos   []availCombo    `json:"combos"`
	Claims   []struct {
		TableID int64   `json:"table_id"`
		Cells   []int64 `json:"cells"`
	} `json:"claims"`
	Counts []struct {
		ServiceID int64 `json:"service_id"`
		Slot      int64 `json:"slot"`
		Covers    int   `json:"covers"`
		Arrivals  int   `json:"arrivals"`
	} `json:"counts"`
	Self *struct {
		ServiceID int64   `json:"service_id"`
		Party     int     `json:"party"`
		Slots     []int64 `json:"slots"`
	} `json:"self"`
	// Held is what paid private-space enquiries close that day. The online
	// views ignore it; the desk uses it to answer area_held.
	Held struct {
		All      bool    `json:"all"`
		Tables   []int64 `json:"tables"`
		Services []int64 `json:"services"` // covers-mode services dropped by an all-areas hold
	} `json:"held"`
}

type cellKey struct {
	ID   int64 // service id or table id
	Cell int64 // unix seconds of the cell
}

type countVal struct{ Covers, Arrivals int }

// dayView is one day's availability: the setup that applies and what is
// taken. It is a snapshot for choosing candidates; the hold re-checks.
type dayView struct {
	Day      civilDate
	Services []service
	Walkin   map[int64]int // percent held for walk-ins per service
	Areas    []availArea
	Tables   []availTable // online, in an online area, ordered (max_seats, id)
	Combos   []availCombo // ordered (max_seats, id)
	Claimed  map[cellKey]bool
	Counts   map[cellKey]countVal

	HeldAll      bool    // an enquiry holds every area that day
	HeldTables   []int64 // tables in held areas (not in Tables)
	HeldServices []int64 // covers-mode services an all-areas hold closed
}

// loadDay reads a day. exclude is a confirmed booking to leave out (the one
// being changed), 0 for none.
func loadDay(day civilDate, s engineSettings, exclude int64) (dayView, error) {
	return loadDayFor(day, s, exclude, false)
}

// loadDayFor is loadDay for the desk when desk is set: tables and areas that
// are not bookable online are part of the view.
func loadDayFor(day civilDate, s engineSettings, exclude int64, desk bool) (dayView, error) {
	from := time.Date(day.Y, day.M, day.D, 0, 0, 0, 0, s.Loc)
	next := day.addDays(1)
	// Cells to read: the local day plus the longest dwell (8 h) after midnight.
	to := time.Date(next.Y, next.M, next.D, 8, 0, 0, 0, s.Loc)
	var doc availabilityDoc
	if err := dbJSON(availabilitySQL, &doc, day.String(), day.isoWeekday(), from.UTC().Format(time.RFC3339),
		to.UTC().Format(time.RFC3339), s.WalkinPct, exclude, desk); err != nil {
		return dayView{}, err
	}
	return buildDayView(day, doc), nil
}

func buildDayView(day civilDate, doc availabilityDoc) dayView {
	v := dayView{Day: day, Walkin: map[int64]int{}, Areas: doc.Areas, Tables: doc.Tables, Combos: doc.Combos,
		Claimed: map[cellKey]bool{}, Counts: map[cellKey]countVal{},
		HeldAll: doc.Held.All, HeldTables: doc.Held.Tables, HeldServices: doc.Held.Services}
	for _, r := range doc.Services {
		v.Services = append(v.Services, service{ID: r.ID, Name: r.Name, First: r.First, Last: r.Last, Turn: r.Turn,
			Pace: r.Pace, Mode: r.Mode, CoversCap: r.CoversCap, ConfirmText: r.ConfirmText})
		v.Walkin[r.ID] = r.Walkin
	}
	for _, c := range doc.Claims {
		for _, cell := range c.Cells {
			v.Claimed[cellKey{c.TableID, cell}] = true
		}
	}
	for _, c := range doc.Counts {
		v.Counts[cellKey{c.ServiceID, c.Slot}] = countVal{c.Covers, c.Arrivals}
	}
	if self := doc.Self; self != nil {
		// Leave the booking's own covers and arrival out of the counts.
		for i, cell := range self.Slots {
			k := cellKey{self.ServiceID, cell}
			c := v.Counts[k]
			c.Covers = max(0, c.Covers-self.Party)
			if i == 0 {
				c.Arrivals = max(0, c.Arrivals-self.Party)
			}
			v.Counts[k] = c
		}
	}
	return v
}

// coverCap is the most covers present in one cell for a service: the cap of
// covers mode, or in tables mode the seats of the online tables, less the
// share kept for walk-ins. No walk-in share and no cap is noLimit.
func (v dayView) coverCap(svc service) int { return v.capWith(svc, v.Walkin[svc.ID]) }

// fullCoverCap is coverCap without the walk-in share: what the desk may sell.
func (v dayView) fullCoverCap(svc service) int { return v.capWith(svc, 0) }

func (v dayView) capWith(svc service, pct int) int {
	capacity := noLimit
	switch {
	case svc.Mode == "covers" && svc.CoversCap != nil:
		capacity = *svc.CoversCap
	case svc.Mode != "covers" && pct > 0:
		capacity = 0
		for _, t := range v.Tables {
			capacity += t.MaxSeats
		}
	}
	if pct > 0 && capacity != noLimit {
		capacity = capacity * (100 - pct) / 100
	}
	return capacity
}

// paceCap is the most covers arriving in one cell, noLimit when off.
func paceCap(svc service) int {
	if svc.Pace <= 0 {
		return noLimit
	}
	return svc.Pace
}

// countsAllow reports whether a party starting at start fits the covers cap
// on every cell it occupies and the pacing cap on its arrival cell.
func (v dayView) countsAllow(svc service, start time.Time, party int) bool {
	return v.countsAllowCap(svc, start, party, v.coverCap(svc), paceCap(svc))
}

// countsAllowCap is countsAllow with the covers cap and the pacing cap given.
func (v dayView) countsAllowCap(svc service, start time.Time, party, coverLimit, paceLimit int) bool {
	cs := cells(start, turnFor(svc, party))
	if len(cs) == 0 {
		return false
	}
	for i, c := range cs {
		n := v.Counts[cellKey{svc.ID, c.Unix()}]
		if n.Covers+party > coverLimit {
			return false
		}
		if i == 0 && n.Arrivals+party > paceLimit {
			return false
		}
	}
	return true
}

// candidates lists the table sets that could seat a party at start, best
// first (Q1: the smallest fitting table, then the smallest fitting
// combination, each ordered by seats then id). area is an area code: a chosen
// area is a filter, "" ranks across all areas. Covers mode has no tables and
// answers one empty set.
func (v dayView) candidates(svc service, start time.Time, party int, area string) [][]int64 {
	if svc.Mode == "covers" {
		return [][]int64{nil}
	}
	cs := cells(start, turnFor(svc, party))
	if len(cs) == 0 {
		return nil
	}
	inArea := map[int64]bool{}
	for _, a := range v.Areas {
		if area == "" || a.Code == area {
			inArea[a.ID] = true
		}
	}
	free := map[int64]bool{}
	for _, t := range v.Tables {
		if !inArea[t.AreaID] {
			continue
		}
		ok := true
		for _, c := range cs {
			if v.Claimed[cellKey{t.ID, c.Unix()}] {
				ok = false
				break
			}
		}
		free[t.ID] = ok
	}
	tables := append([]availTable(nil), v.Tables...)
	sort.SliceStable(tables, func(i, j int) bool {
		if tables[i].MaxSeats != tables[j].MaxSeats {
			return tables[i].MaxSeats < tables[j].MaxSeats
		}
		return tables[i].ID < tables[j].ID
	})
	var out [][]int64
	for _, t := range tables {
		if free[t.ID] && t.MinSeats <= party && party <= t.MaxSeats {
			out = append(out, []int64{t.ID})
		}
	}
	combos := append([]availCombo(nil), v.Combos...)
	sort.SliceStable(combos, func(i, j int) bool {
		if combos[i].MaxSeats != combos[j].MaxSeats {
			return combos[i].MaxSeats < combos[j].MaxSeats
		}
		return combos[i].ID < combos[j].ID
	})
	for _, c := range combos {
		if len(c.TableIDs) < 2 || c.MinSeats > party || party > c.MaxSeats {
			continue
		}
		ok := true
		for _, id := range c.TableIDs {
			if !free[id] { // offline, in another area or taken
				ok = false
				break
			}
		}
		if ok {
			out = append(out, c.TableIDs)
		}
	}
	return out
}

// serviceTimes is one service's bookable start times of a day.
type serviceTimes struct {
	Service service
	Times   []time.Time
}

// listTimes lists the times a party can book on the day: not past the
// cut-off or the window, inside the covers and pacing caps, and in tables
// mode with a table or combination free for the whole dwell. Services that
// have none are left out.
func listTimes(v dayView, party int, area string, s engineSettings) []serviceTimes {
	var out []serviceTimes
	for _, svc := range v.Services {
		st := serviceTimes{Service: svc}
		for _, at := range seatings(svc, v.Day, s.Loc) {
			if !bookable(at, s) || !v.countsAllow(svc, at, party) {
				continue
			}
			if len(v.candidates(svc, at, party, area)) == 0 {
				continue
			}
			st.Times = append(st.Times, at)
		}
		if len(st.Times) > 0 {
			out = append(out, st)
		}
	}
	return out
}
