package main

import (
	"encoding/json"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
)

// holdItem is one line of sbk_holds.items: the times, person and room the
// visit was offered with. The booking is written from these lines, never from
// the form.
type holdItem struct {
	Kind       string `json:"kind"` // service or test
	ServiceID  string `json:"service_id"`
	Name       string `json:"name"`
	StaffID    int64  `json:"staff_id"`
	ResourceID int64  `json:"resource_id"` // 0 = none
	StartsAt   string `json:"starts_at"`
	EndsAt     string `json:"ends_at"`
	Minutes    int    `json:"minutes"`
	Buffer     int    `json:"buffer"`
	PriceCents int64  `json:"price_cents"`
	Travel     int    `json:"travel"` // minutes kept free before and after, the person only
	// Mode is video for a video appointment; empty (in person) is left out.
	Mode string `json:"mode,omitempty"`
}

// holdVisitData is sbk_holds.visit: what a visit at the customer's address
// carries from the hold to the booking. The window bounds are RFC3339 UTC.
type holdVisitData struct {
	Postcode    string `json:"postcode"`
	Address     string `json:"address"`
	AccessNotes string `json:"access_notes"`
	WindowStart string `json:"window_start"`
	WindowEnd   string `json:"window_end"`
}

const rfc3339UTC = "2006-01-02T15:04:05Z"

func utcText(t time.Time) string { return t.UTC().Format(rfc3339UTC) }

// itemsOf turns a slot into the hold lines.
func itemsOf(s slots.Slot) []holdItem {
	out := make([]holdItem, 0, len(s.Items))
	for _, it := range s.Items {
		out = append(out, holdItem{Kind: "service", ServiceID: it.ServiceID, Name: it.Name, StaffID: it.StaffID,
			ResourceID: it.ResourceID, StartsAt: utcText(it.Start), EndsAt: utcText(it.End), Minutes: it.Minutes,
			Buffer: it.BufferMin, PriceCents: it.PriceCents, Travel: it.TravelMin})
	}
	return out
}

type holdRange struct {
	Kind  string `json:"k"`
	ID    int64  `json:"id"`
	Start string `json:"s"`
	End   string `json:"e"`
}

// rangesOf is the cells a slot needs: per item the person and the room, from
// its start to its end plus the buffer.
func rangesOf(s slots.Slot) []holdRange {
	var out []holdRange
	for _, r := range s.Owners() {
		out = append(out, holdRange{Kind: r.Owner.Kind, ID: r.Owner.ID, Start: utcText(r.Start), End: utcText(r.End)})
	}
	return out
}

// holdSQL takes the cells of a visit and writes the hold in ONE statement, or
// takes nothing: a cell another statement holds leaves the count short and
// sbk_holds_all_cells refuses the hold row, which rolls the statement back.
// A lapsed cell is taken over. $1 ranges [{k,id,s,e}], $2 the token hash, $3
// the items, $4 the person, $5 the start, $6 the hold minutes, $7 the floor of
// the cap of live holds on the site (the cap is the larger of it and
// holdsPerStaff for each active bookable person), $8 the hash of the form
// token (a second hold with it fails sbk_holds_form_token_key), $10 the visit
// data of a visit at the customer's address (NULL otherwise). The answer is {busy, id, expires_at}: busy when the
// cap is reached (nothing written).
const holdSQL = `WITH r AS (SELECT * FROM jsonb_to_recordset($1::jsonb) AS x(k text, id bigint, s timestamptz, e timestamptz)),
 want AS (SELECT DISTINCT r.k, r.id, g AS c FROM r, generate_series(r.s, r.e - interval '5 minutes', interval '5 minutes') g),
 cap AS (SELECT count(*) < GREATEST($7::int, $9::int * (SELECT count(*) FROM sbk_staff WHERE active AND bookable)) AS ok FROM sbk_holds WHERE expires_at > now()),
 hid AS (SELECT nextval('sbk_holds_id_seq') AS id FROM cap WHERE ok),
 ex AS (SELECT now() + make_interval(mins => $6::int) AS at),
 c AS (INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, hold_id, expires_at)
   SELECT want.k, want.id, want.c, hid.id, ex.at FROM want, hid, ex ORDER BY want.k, want.id, want.c
   ON CONFLICT ON CONSTRAINT sbk_cells_owner_cell DO UPDATE SET hold_id = EXCLUDED.hold_id,
     expires_at = EXCLUDED.expires_at, booking_id = NULL, block_id = NULL, time_off_id = NULL
     WHERE ` + freeCellCond + ` RETURNING 1),
 h AS (INSERT INTO sbk_holds (id, token_hash, items, staff_id, starts_at, expires_at, cells_wanted, cells_taken, form_token_hash, visit)
   SELECT hid.id, $2::text, $3::jsonb, $4::bigint, $5::timestamptz, ex.at, (SELECT count(*) FROM want), (SELECT count(*) FROM c), $8::text, $10::jsonb
   FROM hid, ex RETURNING id, expires_at)
SELECT jsonb_build_object('busy', NOT (SELECT ok FROM cap), 'id', (SELECT id FROM h), 'expires_at', (SELECT expires_at FROM h))`

type holdOut struct {
	Busy      bool    `json:"busy"`
	ID        *int64  `json:"id"`
	ExpiresAt *string `json:"expires_at"`
}

// holdVisit runs holdSQL for one slot. A lost race is the error for which
// isLostRace is true.
func holdVisit(s slots.Slot, secret, formToken string, minutes int64, visit *holdVisitData, mode string) (holdOut, error) {
	ranges, _ := json.Marshal(rangesOf(s))
	lines := itemsOf(s)
	if mode == modeVideo {
		for i := range lines {
			lines[i].Mode = modeVideo
		}
	}
	items, _ := json.Marshal(lines)
	var visitArg any
	if visit != nil {
		raw, _ := json.Marshal(visit)
		visitArg = string(raw)
	}
	var out holdOut
	err := dbJSON(holdSQL, &out, string(ranges), hashSecret(secret), string(items), s.StaffID, utcText(s.Start), minutes, maxLiveHolds, hashSecret(formToken), holdsPerStaff, visitArg)
	return out, err
}
