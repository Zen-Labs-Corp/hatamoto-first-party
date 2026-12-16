package main

import (
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("GET /admin/desk", serveDeskDay)
}

// maxDeskRows is the most bookings, and so opened dietary notes, one answer
// carries; the statement reads one more to tell whether there are more.
const maxDeskRows = 300

// deskDaySQL reads one local day for the desk in ONE statement ($1 the local
// day, $2 and $3 the window of instants, $4 the ISO weekday, $5 the
// walkin_default_pct setting). It reads services, tables and area holds
// itself, not through the booking engine's day view: that view leaves out held
// areas and the services an exclusive space closes, and the desk must show
// them. A sealed dietary note leaves the statement only to be opened in Go; no
// email, token hash or Stripe id leaves it at all.
const deskDaySQL = `WITH sv AS (SELECT s.id, s.name, s.first_seating, s.last_seating, s.pacing_covers, s.mode, s.covers_cap,
    COALESCE(s.walkin_pct, $5::int) AS walkin,
    (SELECT c.reason FROM tb_closures c WHERE c.first_day <= $1::date AND c.last_day >= $1::date
      AND (c.service_id IS NULL OR c.service_id = s.id) ORDER BY c.id LIMIT 1) AS closed_reason,
    EXISTS (SELECT 1 FROM tb_closures c WHERE c.first_day <= $1::date AND c.last_day >= $1::date
      AND (c.service_id IS NULL OR c.service_id = s.id)) AS closed
  FROM tb_services s WHERE $4::int = ANY (s.weekdays)),
hd AS (SELECT h.enquiry_id, COALESCE(h.area_id, 0) AS area_id, h.all_areas, COALESCE(a.name, '') AS area,
    e.space_name, e.party, e.at_time
  FROM tb_area_holds h JOIN tb_enquiries e ON e.id = h.enquiry_id LEFT JOIN tb_areas a ON a.id = h.area_id
  WHERE h.day = $1::date),
tl AS (SELECT t.id, t.label, t.min_seats, t.max_seats, t.area_id, a.name AS area, t.online AND a.online AS online,
    EXISTS (SELECT 1 FROM hd WHERE hd.all_areas OR hd.area_id = t.area_id) AS held
  FROM tb_tables t JOIN tb_areas a ON a.id = t.area_id),
bl AS (SELECT b.id, b.table_id, extract(epoch FROM b.starts_at)::bigint AS starts, extract(epoch FROM b.ends_at)::bigint AS ends, b.reason
  FROM tb_table_blocks b WHERE b.starts_at < $3::timestamptz AND b.ends_at > $2::timestamptz),
bk AS (SELECT b.id, COALESCE(b.ref, '') AS ref, b.service_id, extract(epoch FROM b.starts_at)::bigint AS starts,
    extract(epoch FROM b.ends_at)::bigint AS ends, COALESCE(b.name, '') AS name, COALESCE(b.phone, '') AS phone, b.occasion,
    COALESCE(b.staff_note, '') AS staff_note, b.diet_sealed, b.party, b.status, b.source, b.noshow_fee_cents AS fee_cents,
    COALESCE((SELECT jsonb_agg(t.label ORDER BY t.label) FROM tb_tables t WHERE t.id = ANY (b.table_ids)), '[]'::jsonb) AS tables,
    CASE WHEN b.guest_id IS NULL THEN 0 ELSE (SELECT count(*) FROM tb_bookings v WHERE v.guest_id = b.guest_id
      AND (v.status IN ('seated', 'left') OR (v.status = 'confirmed' AND v.ends_at < now()))) END AS visits,
    CASE WHEN b.guest_id IS NULL THEN 0 ELSE (SELECT count(*) FROM tb_bookings v WHERE v.guest_id = b.guest_id AND v.status = 'no_show') END AS no_shows,
    b.stripe_customer_id IS NOT NULL AND b.stripe_payment_method_id IS NOT NULL AS card_saved,
    (` + chargeableSQL + `
      AND NOT EXISTS (SELECT 1 FROM tb_payments x WHERE x.booking_id = b.id AND x.kind = 'fee' AND x.status NOT IN ('failed', 'expired', 'unsettled'))) AS chargeable
  FROM tb_bookings b WHERE b.status IN ('confirmed', 'seated', 'left', 'no_show') AND b.starts_at >= $2::timestamptz AND b.starts_at < $3::timestamptz
  ORDER BY b.starts_at, b.id LIMIT ` + maxDayRowsPlus + `)
SELECT jsonb_build_object(
  'services', COALESCE((SELECT jsonb_agg(to_jsonb(sv) ORDER BY first_seating, name, id) FROM sv), '[]'::jsonb),
  'tables', COALESCE((SELECT jsonb_agg(to_jsonb(tl) ORDER BY label, id) FROM tl), '[]'::jsonb),
  'blocks', COALESCE((SELECT jsonb_agg(to_jsonb(bl) ORDER BY starts, id) FROM bl), '[]'::jsonb),
  'held', COALESCE((SELECT jsonb_agg(to_jsonb(hd) ORDER BY enquiry_id) FROM hd), '[]'::jsonb),
  'bookings', COALESCE((SELECT jsonb_agg(to_jsonb(bk) ORDER BY starts, id) FROM bk), '[]'::jsonb))`

// What deskDaySQL answers.
type deskDoc struct {
	Services []struct {
		ID           int64  `json:"id"`
		Name         string `json:"name"`
		First        string `json:"first_seating"`
		Last         string `json:"last_seating"`
		Pace         int    `json:"pacing_covers"`
		Mode         string `json:"mode"`
		CoversCap    *int   `json:"covers_cap"`
		Walkin       int    `json:"walkin"`
		Closed       bool   `json:"closed"`
		ClosedReason string `json:"closed_reason"`
	} `json:"services"`
	Tables []struct {
		ID     int64  `json:"id"`
		Label  string `json:"label"`
		Max    int    `json:"max_seats"`
		AreaID int64  `json:"area_id"`
		Area   string `json:"area"`
		Online bool   `json:"online"`
		Held   bool   `json:"held"`
	} `json:"tables"`
	Blocks []struct {
		ID      int64  `json:"id"`
		TableID int64  `json:"table_id"`
		Starts  int64  `json:"starts"`
		Ends    int64  `json:"ends"`
		Reason  string `json:"reason"`
	} `json:"blocks"`
	Held []struct {
		EnquiryID int64  `json:"enquiry_id"`
		AreaID    int64  `json:"area_id"`
		All       bool   `json:"all_areas"`
		Area      string `json:"area"`
		SpaceName string `json:"space_name"`
		Party     int    `json:"party"`
		AtTime    string `json:"at_time"`
	} `json:"held"`
	Bookings []struct {
		deskBooking
		ServiceID  int64    `json:"service_id"`
		Starts     int64    `json:"starts"`
		Ends       int64    `json:"ends"`
		DietSealed *string  `json:"diet_sealed"`
		Tables     []string `json:"tables"`
	} `json:"bookings"`
}

// What the desk answers. A booking carries the opened dietary note (Diet) for
// staff and nothing sealed.
type deskDay struct {
	OK          bool          `json:"ok"`
	Date        string        `json:"date"`
	Currency    string        `json:"currency"`
	CurrencyExp int           `json:"currency_exp"`
	Services    []deskService `json:"services"`
	Tables      []deskTable   `json:"tables"`
	Blocks      []deskBlock   `json:"blocks"`
	Held        []deskHeld    `json:"held"`
	Truncated   bool          `json:"truncated"`
}

type deskTable struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
	Seats int    `json:"seats"`
	Area  string `json:"area"`
	Held  bool   `json:"held"` // in an area held for a private-space enquiry: never offered as free
}

type deskBlock struct {
	ID      int64  `json:"id"`
	TableID int64  `json:"table_id"`
	From    string `json:"from"`
	To      string `json:"to"`
	Reason  string `json:"reason"`
}

// deskHeld is an area held for a paid private-space enquiry that day. AreaID 0
// is every area. It carries the space name, the party and the time, never the
// enquirer's contact details or notes.
type deskHeld struct {
	EnquiryID int64  `json:"enquiry_id"`
	AreaID    int64  `json:"area_id"`
	Area      string `json:"area"`
	SpaceName string `json:"space_name"`
	Party     int    `json:"party"`
	AtTime    string `json:"at_time"`
}

type deskService struct {
	ID           int64         `json:"id"`
	Name         string        `json:"name"`
	First        string        `json:"first"`
	Last         string        `json:"last"`
	Closed       bool          `json:"closed"`
	ClosedReason string        `json:"closed_reason"`
	Covers       int           `json:"covers"`       // booked, not cancelled or no-show
	Bookings     int           `json:"bookings"`     // the same, in bookings
	WalkinSeats  int           `json:"walkin_seats"` // capacity x walk-in share
	Notes        int           `json:"notes"`        // bookings with a dietary or staff note or an occasion
	SpacesHeld   int           `json:"spaces_held"`  // area holds of the day
	Pace         int           `json:"pace"`         // covers arriving per cell, 0 = no limit
	Cells        []deskCell    `json:"cells"`        // one per seating time
	Rows         []deskRow     `json:"rows"`         // the timeline
	List         []deskBooking `json:"list"`
}

type deskCell struct {
	Time     string `json:"time"`
	Arrivals int    `json:"arrivals"`
	Covers   int    `json:"covers"` // present in the cell
}

// deskRow is one table, or one combination (labels joined with +), on the
// timeline of a sitting.
type deskRow struct {
	Label    string      `json:"label"`
	Seats    int         `json:"seats"`
	Held     bool        `json:"held"`
	Free     bool        `json:"free"` // nothing booked and not held
	Bookings []deskSlot  `json:"bookings"`
	Blocks   []deskBlock `json:"blocks"`
}

type deskSlot struct {
	ID     int64    `json:"id"`
	From   string   `json:"from"`
	To     string   `json:"to"`
	Name   string   `json:"name"`
	Party  int      `json:"party"`
	Status string   `json:"status"`
	Flags  []string `json:"flags"` // diet, note, occasion
}

type deskBooking struct {
	ID         int64    `json:"id"`
	Ref        string   `json:"ref"`
	Time       string   `json:"time"`
	Name       string   `json:"name"`
	Phone      string   `json:"phone"`
	Occasion   string   `json:"occasion"`
	StaffNote  string   `json:"staff_note"`
	Diet       string   `json:"diet"`
	DietError  bool     `json:"diet_error"`
	Party      int      `json:"party"`
	Tables     []string `json:"tables"`
	Status     string   `json:"status"`
	Source     string   `json:"source"`
	Visits     int      `json:"visits"`
	NoShows    int      `json:"no_shows"`
	CardSaved  bool     `json:"card_saved"`
	Chargeable bool     `json:"chargeable"`
	FeeCents   int64    `json:"fee_cents"`
}

// serveDeskDay is GET /admin/desk?date=YYYY-MM-DD: the evening at a glance
// for the local day (today by default). Dietary notes are opened here, for
// staff only, never more than maxDeskRows per call; one that cannot be opened
// shows diet_error and no text.
func serveDeskDay(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := readEngineSettings()
	if err != nil {
		logStep("desk_day", err)
		return unavailable()
	}
	day := today(s.Loc)
	if raw := dateParam(r); raw != "" {
		d, ok := parseDate(raw)
		if !ok {
			return badRequest()
		}
		day = d
	}
	from := time.Date(day.Y, day.M, day.D, 0, 0, 0, 0, s.Loc)
	next := day.addDays(1)
	to := time.Date(next.Y, next.M, next.D, 0, 0, 0, 0, s.Loc)
	var doc deskDoc
	if err := dbJSON(deskDaySQL, &doc, day.String(), from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339),
		day.isoWeekday(), s.WalkinPct); err != nil {
		logStep("desk_day", err)
		return unavailable()
	}
	return jsonReply(http.StatusOK, buildDeskDay(doc, day, s))
}

func buildDeskDay(doc deskDoc, day civilDate, s engineSettings) deskDay {
	hhmm := func(unix int64) string { return time.Unix(unix, 0).In(s.Loc).Format("15:04") }
	out := deskDay{OK: true, Date: day.String(), Currency: s.Currency, CurrencyExp: currencyExp(s.Currency),
		Services: []deskService{}, Tables: []deskTable{}, Blocks: []deskBlock{}, Held: []deskHeld{}}
	label := map[int64]string{}
	for _, t := range doc.Tables {
		label[t.ID] = t.Label
		out.Tables = append(out.Tables, deskTable{ID: t.ID, Label: t.Label, Seats: t.Max, Area: t.Area, Held: t.Held})
	}
	for _, b := range doc.Blocks {
		out.Blocks = append(out.Blocks, deskBlock{ID: b.ID, TableID: b.TableID, From: hhmm(b.Starts), To: hhmm(b.Ends), Reason: b.Reason})
	}
	for _, h := range doc.Held {
		out.Held = append(out.Held, deskHeld{EnquiryID: h.EnquiryID, AreaID: h.AreaID, Area: h.Area, SpaceName: h.SpaceName, Party: h.Party, AtTime: h.AtTime})
	}
	if len(doc.Bookings) > maxDeskRows {
		out.Truncated = true
		doc.Bookings = doc.Bookings[:maxDeskRows]
	}
	// Open the dietary notes of the shown bookings.
	list := map[int64][]deskBooking{} // by service
	for _, b := range doc.Bookings {
		row := b.deskBooking
		row.Time, row.Tables = hhmm(b.Starts), b.Tables
		if row.Tables == nil {
			row.Tables = []string{}
		}
		if b.DietSealed != nil {
			if plain, ok := open(*b.DietSealed, "diet:"+strconv.FormatInt(b.ID, 10)); ok {
				row.Diet = plain
			} else {
				row.DietError = true
				logStep("desk_diet", nil)
			}
		}
		list[b.ServiceID] = append(list[b.ServiceID], row)
	}
	held := len(doc.Held)
	for _, sv := range doc.Services {
		svc := deskService{ID: sv.ID, Name: sv.Name, First: sv.First, Last: sv.Last, Closed: sv.Closed, ClosedReason: sv.ClosedReason,
			Pace: sv.Pace, SpacesHeld: held, Cells: []deskCell{}, Rows: []deskRow{}, List: list[sv.ID]}
		if svc.List == nil {
			svc.List = []deskBooking{}
		}
		arrivals, present := map[int64]int{}, map[int64]int{}
		rows := map[string]*deskRow{}
		var order []string
		row := func(key string, seats int, held bool) *deskRow {
			if rows[key] == nil {
				rows[key] = &deskRow{Label: key, Seats: seats, Held: held, Bookings: []deskSlot{}, Blocks: []deskBlock{}}
				order = append(order, key)
			}
			return rows[key]
		}
		capacity := 0
		if sv.Mode != "covers" {
			for _, t := range doc.Tables {
				if t.Online && !t.Held {
					capacity += t.Max
				}
				if !sv.Closed {
					row(t.Label, t.Max, t.Held)
				}
			}
		} else if sv.CoversCap != nil {
			capacity = *sv.CoversCap
		}
		svc.WalkinSeats = capacity * sv.Walkin / 100
		seats := map[string]int{}
		for _, t := range doc.Tables {
			seats[t.Label] = t.Max
		}
		for _, b := range doc.Bookings {
			if b.ServiceID != sv.ID {
				continue
			}
			live := b.Status != "no_show"
			if live {
				svc.Covers += b.Party
				svc.Bookings++
			}
			if b.DietSealed != nil || b.StaffNote != "" || b.Occasion != "" {
				svc.Notes++
			}
			cell := b.Starts - b.Starts%900
			arrivals[cell] += b.Party
			for c := cell; c < b.Ends; c += 900 {
				present[c] += b.Party
			}
			if sv.Mode == "covers" || len(b.Tables) == 0 {
				continue
			}
			names := slices.Clone(b.Tables)
			sort.Strings(names)
			total := 0
			for _, n := range names {
				total += seats[n]
			}
			var flags []string
			if b.DietSealed != nil {
				flags = append(flags, "diet")
			}
			if b.StaffNote != "" {
				flags = append(flags, "note")
			}
			if b.Occasion != "" {
				flags = append(flags, "occasion")
			}
			if flags == nil {
				flags = []string{}
			}
			r := row(strings.Join(names, "+"), total, false)
			r.Bookings = append(r.Bookings, deskSlot{ID: b.ID, From: hhmm(b.Starts), To: hhmm(b.Ends), Name: b.Name, Party: b.Party, Status: b.Status, Flags: flags})
		}
		for _, bl := range out.Blocks {
			if r := rows[label[bl.TableID]]; r != nil {
				r.Blocks = append(r.Blocks, bl)
			}
		}
		for _, key := range order {
			r := rows[key]
			r.Free = !r.Held && len(r.Bookings) == 0 && len(r.Blocks) == 0
			svc.Rows = append(svc.Rows, *r)
		}
		for _, at := range seatings(service{First: sv.First, Last: sv.Last}, day, s.Loc) {
			c := at.Unix() - at.Unix()%900
			svc.Cells = append(svc.Cells, deskCell{Time: at.In(s.Loc).Format("15:04"), Arrivals: arrivals[c], Covers: present[c]})
		}
		out.Services = append(out.Services, svc)
	}
	return out
}
