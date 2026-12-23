package main

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
)

// maxBusyRows caps the busy cells one read returns. Above it the whole window
// counts as full: a slot is never offered from partial data.
const maxBusyRows = 20000

// catalogExpr is the services a client can pick from, in menu order: active
// and bookable online. A service that takes a payment is listed with its mode;
// the pages leave it out while the Stripe keys are not set. At most 30.
const catalogExpr = `COALESCE((SELECT jsonb_agg(jsonb_build_object('id', c.service_id, 'name', c.name, 'minutes', c.duration_minutes, 'payment_mode', c.payment_mode, 'location', c.location, 'price_cents', c.price_from_cents)
   ORDER BY c.sort, c.name, c.service_id) FROM (SELECT * FROM sbk_services WHERE active AND bookable_online
   ORDER BY sort, name, service_id LIMIT 30) c), '[]'::jsonb)`

// catalogSQL reads the catalog alone, for the page that has no service yet.
const catalogSQL = `SELECT jsonb_build_object('catalog', ` + catalogExpr + `)`

// availSQL is the whole availability read in ONE statement: $1 the service ids
// as a text array literal ("{a,b}"), $2 the chosen person (0 = anyone), $3 and
// $4 the window [s, e) in UTC, $5 the booking whose own cells are ignored
// (0 = none). Services come in the order given. People are the active
// bookable team members, in team order, who do every service (a service with
// no staff rows can be done by anyone). Busy is the live cells of those
// people and of the rooms of the services: every cell that is not free by the
// same rule the writers use, so time off, blocks, bookings and live holds all
// show up here.
const availSQL = `WITH ids AS (SELECT id, ord FROM unnest($1::text[]) WITH ORDINALITY AS u(id, ord)),
 svc AS (SELECT s.*, ids.ord FROM ids JOIN sbk_services s ON s.service_id = ids.id OR (s.slug <> '' AND s.slug = ids.id)),
 ppl AS (SELECT p.id, p.name, p.sort, p.entry_id, p.slug, p.video_link IS NOT NULL AS video FROM sbk_staff p
   WHERE p.active AND p.bookable AND ($2::bigint = 0 OR p.id = $2::bigint)
     AND NOT EXISTS (SELECT 1 FROM svc WHERE EXISTS (SELECT 1 FROM sbk_staff_services x WHERE x.service_id = svc.service_id)
       AND NOT EXISTS (SELECT 1 FROM sbk_staff_services x WHERE x.service_id = svc.service_id AND x.staff_id = p.id))),
 rooms AS (SELECT DISTINCT r.id FROM sbk_service_resources sr JOIN svc ON svc.service_id = sr.service_id
   JOIN sbk_resources r ON r.id = sr.resource_id AND r.active),
 own AS (SELECT 'staff'::text AS k, id FROM ppl UNION ALL SELECT 'resource', id FROM rooms),
 busy AS (SELECT c.owner_kind AS k, c.owner_id AS id, (extract(epoch FROM c.cell_start)::bigint / 300) AS c
   FROM sbk_cells c JOIN own ON own.k = c.owner_kind AND own.id = c.owner_id
   WHERE c.cell_start >= $3::timestamptz AND c.cell_start < $4::timestamptz
     AND NOT (c.booking_id IS NULL AND c.block_id IS NULL AND c.time_off_id IS NULL AND COALESCE(c.expires_at <= now(), false))
     AND ($5::bigint = 0 OR c.booking_id IS DISTINCT FROM $5::bigint)
   LIMIT 20001)
SELECT jsonb_build_object(
 'catalog', ` + catalogExpr + `,
 'services', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', s.service_id, 'name', s.name, 'minutes', s.duration_minutes,
     'buffer', s.buffer_after_minutes, 'price_cents', COALESCE(s.price_from_cents, 0), 'payment_mode', s.payment_mode,
     'bookable_online', s.bookable_online, 'active', s.active,
     'location', s.location, 'arrival_windows', s.arrival_windows,
     'requires_service_id', COALESCE(s.requires_service_id, ''), 'requires_lead_hours', s.requires_lead_hours,
     'requires_valid_days', s.requires_valid_days,
     'mode', s.mode, 'intake_form', s.intake_form, 'requires_mode', s.requires_mode,
     'staff', COALESCE((SELECT jsonb_agg(x.staff_id ORDER BY x.staff_id) FROM sbk_staff_services x WHERE x.service_id = s.service_id), '[]'::jsonb),
     'overrides', COALESCE((SELECT jsonb_agg(jsonb_build_object('staff', x.staff_id, 'minutes', COALESCE(x.duration_minutes, 0),
         'price', x.price_cents) ORDER BY x.staff_id) FROM sbk_staff_services x
         WHERE x.service_id = s.service_id AND (x.duration_minutes IS NOT NULL OR x.price_cents IS NOT NULL)), '[]'::jsonb),
     'rooms_total', (SELECT count(*) FROM sbk_service_resources sr WHERE sr.service_id = s.service_id),
     'resources', COALESCE((SELECT jsonb_agg(r.id ORDER BY r.sort, r.name, r.id) FROM sbk_service_resources sr
         JOIN sbk_resources r ON r.id = sr.resource_id AND r.active WHERE sr.service_id = s.service_id), '[]'::jsonb)
   ) ORDER BY s.ord) FROM svc s), '[]'::jsonb),
 'people', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', p.id, 'name', p.name,
     'entry_id', COALESCE(p.entry_id, ''), 'slug', p.slug, 'video', p.video,
     'hours', COALESCE((SELECT jsonb_agg(jsonb_build_object('weekday', h.weekday, 'start', h.start_minute, 'end', h.end_minute)
        ORDER BY h.weekday, h.start_minute) FROM sbk_hours h WHERE h.staff_id = p.id), '[]'::jsonb))
     ORDER BY p.sort, p.name, p.id) FROM ppl p), '[]'::jsonb),
 'busy', COALESCE((SELECT jsonb_agg(jsonb_build_object('k', b.k, 'id', b.id, 'c', b.c)) FROM busy b), '[]'::jsonb))`

type availOverride struct {
	Staff   int64  `json:"staff"`
	Minutes int    `json:"minutes"`
	Price   *int64 `json:"price"`
}

type availService struct {
	ID                string          `json:"id"`
	Name              string          `json:"name"`
	Minutes           int             `json:"minutes"`
	Buffer            int             `json:"buffer"`
	PriceCents        int64           `json:"price_cents"`
	PaymentMode       string          `json:"payment_mode"`
	BookableOnline    bool            `json:"bookable_online"`
	Active            bool            `json:"active"`
	RequiresServiceID string          `json:"requires_service_id"`
	RequiresLeadHours *int64          `json:"requires_lead_hours"`
	RequiresValidDays *int64          `json:"requires_valid_days"`
	Staff             []int64         `json:"staff"`
	Overrides         []availOverride `json:"overrides"`
	RoomsTotal        int             `json:"rooms_total"`
	Resources         []int64         `json:"resources"`
	// Location and Windows are the visit rules: at_business or at_customer,
	// and the stored arrival windows (null = the defaults, see windowsOrDefault).
	Location string          `json:"location"`
	Windows  json.RawMessage `json:"arrival_windows"`
	// Mode is in_person, video or either; IntakeForm the form slug ("" = none);
	// RequiresMode is offer or only_after.
	Mode         string `json:"mode"`
	IntakeForm   string `json:"intake_form"`
	RequiresMode string `json:"requires_mode"`
}

type availSpan struct {
	Weekday int `json:"weekday"`
	Start   int `json:"start"`
	End     int `json:"end"`
}

type availPerson struct {
	ID      int64       `json:"id"`
	Name    string      `json:"name"`
	EntryID string      `json:"entry_id"`
	Slug    string      `json:"slug"`
	Hours   []availSpan `json:"hours"`
	// Video is true when the person has a video link set (the link is never read here).
	Video bool `json:"video"`
}

type busyCell struct {
	Kind string `json:"k"`
	ID   int64  `json:"id"`
	Cell int64  `json:"c"` // unix / 300
}

// catalogEntry is one service of the menu the slots page lists.
type catalogEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Minutes int    `json:"minutes"`
	// PaymentMode is none, deposit or card.
	PaymentMode string `json:"payment_mode"`
	// Location is at_business or at_customer.
	Location string `json:"location"`
	// PriceCents is the service's own price, nil when it has none.
	PriceCents *int64 `json:"price_cents"`
}

// takesPayment reports whether the service asks for a deposit or a card.
func (e catalogEntry) takesPayment() bool { return e.PaymentMode != "" && e.PaymentMode != "none" }

type availability struct {
	Catalog  []catalogEntry `json:"catalog"`
	Services []availService `json:"services"`
	People   []availPerson  `json:"people"`
	Busy     []busyCell     `json:"busy"`
}

// textArray is a Postgres text array literal of ids already checked against
// serviceIDPattern. Each element is double-quoted so an id spelled null is a
// string, not SQL NULL (the pattern excludes " and \).
func textArray(ids []string) (string, error) {
	lit := "{"
	for i, id := range ids {
		if !serviceIDPattern.MatchString(id) {
			return "", errors.New("bad service id")
		}
		if i > 0 {
			lit += ","
		}
		lit += `"` + id + `"`
	}
	return lit + "}", nil
}

// readAvailability reads services, people and busy cells for the window
// [s, e) in one statement. The window must reach past the last start by the
// visit's length, since the cells of a visit run beyond its start. exclude is
// a booking whose own cells do not count (a move); 0 for none.
func readAvailability(serviceIDs []string, staffID int64, s, e time.Time, exclude int64) (availability, error) {
	lit, err := textArray(serviceIDs)
	if err != nil {
		return availability{}, err
	}
	var a availability
	err = dbJSON(availSQL, &a, lit, staffID, s.UTC().Format(time.RFC3339), e.UTC().Format(time.RFC3339), exclude)
	return a, err
}

// complete reports that every requested service exists.
func (a availability) complete(n int) bool { return len(a.Services) == n }

// offersVideo reports whether the team member with this entry id takes video
// appointments. An empty or unavailable team snapshot answers true, so the
// link alone decides. Tests replace it.
var offersVideo = func(entryID string) bool {
	team := currentTeam()
	if len(team) == 0 {
		return true
	}
	for _, it := range team {
		if it.ID == entryID {
			return it.Video
		}
	}
	return false
}

// input builds the slot engine input. Too many busy rows, or a service whose
// rooms are all inactive, leave no people: nothing is offered. For a video
// booking no room is needed and only people with a video link who offer video
// are kept; any other mode is the in-person input.
func (a availability) input(set settings, staffID int64, mode string) slots.Input {
	in := slots.Input{
		Loc: set.Loc, Now: now(), StepMin: int(set.SlotStepMinutes), NoticeMin: int(set.MinNoticeMinutes),
		HorizonDays: int(set.HorizonDays), StaffID: staffID, Busy: map[slots.Owner]map[int64]bool{},
	}
	blocked := len(a.Busy) > maxBusyRows
	for _, s := range a.Services {
		sv := slots.Service{ID: s.ID, Name: s.Name, Minutes: s.Minutes, BufferMin: s.Buffer, PriceCents: s.PriceCents,
			Staff: s.Staff, Resources: s.Resources, Overrides: map[int64]slots.Override{}}
		for _, o := range s.Overrides {
			ov := slots.Override{Minutes: o.Minutes}
			if o.Price != nil {
				ov.PriceCents, ov.Has = *o.Price, true
			}
			sv.Overrides[o.Staff] = ov
		}
		if s.Location == locCustomer {
			sv.TravelMin = int(set.TravelMinutes)
		}
		if mode == modeVideo {
			sv.Resources = nil
		} else if s.RoomsTotal > 0 && len(s.Resources) == 0 {
			blocked = true
		}
		in.Services = append(in.Services, sv)
	}
	if blocked {
		return in
	}
	for _, p := range a.People {
		if mode == modeVideo && !(p.Video && offersVideo(p.EntryID)) {
			continue
		}
		hours := map[int][]slots.Span{}
		for _, h := range p.Hours {
			hours[h.Weekday] = append(hours[h.Weekday], slots.Span{Start: h.Start, End: h.End})
		}
		in.People = append(in.People, slots.Person{ID: p.ID, Hours: hours})
	}
	for _, b := range a.Busy {
		o := slots.Owner{Kind: b.Kind, ID: b.ID}
		if in.Busy[o] == nil {
			in.Busy[o] = map[int64]bool{}
		}
		in.Busy[o][b.Cell] = true
	}
	return in
}

const resolveStaffSQL = `SELECT jsonb_build_object('id', (SELECT id FROM sbk_staff
  WHERE active AND bookable AND $1::text <> '' AND (entry_id = $1::text OR slug = $1::text OR id::text = $1::text)
  ORDER BY (entry_id = $1::text) DESC, (slug = $1::text) DESC, id LIMIT 1))`

// resolveStaff maps the staff value of a link (entry id, slug or the integer
// id) to sbk_staff.id. It is false for an unknown, inactive or not bookable
// person, and for a host error.
func resolveStaff(v string) (int64, bool) {
	var out struct {
		ID *int64 `json:"id"`
	}
	if len(v) > 100 || dbJSON(resolveStaffSQL, &out, v) != nil || out.ID == nil {
		return 0, false
	}
	return *out.ID, true
}
