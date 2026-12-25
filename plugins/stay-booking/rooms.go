package main

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	roomSchema   = "room"
	listLimit    = 200
	maxListPages = 20
)

func init() {
	guest.OnAction(sdk.EntityCreated, onRoomUpdated)   // API or admin create
	guest.OnAction(sdk.EntityPublished, onRoomUpdated) // a draft going live fires only this
	guest.OnAction(sdk.EntityUpdated, onRoomUpdated)
	guest.OnAction(sdk.EntityDeleted, onRoomDeleted)
}

// roomEntry is the part of a room entity this plugin reads.
type roomEntry struct {
	ID         string         `json:"id"`
	Slug       string         `json:"slug"`
	Name       string         `json:"name"`
	Status     string         `json:"status"`
	Attributes map[string]any `json:"attributes"`
}

// listRooms reads every room entry, page by page. A page that is short but
// carries a cursor is not the last one.
func listRooms() ([]roomEntry, error) {
	var all []roomEntry
	cursor := ""
	for range maxListPages {
		args := map[string]any{"schema_slug": roomSchema, "limit": listLimit}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items      []roomEntry `json:"items"`
			NextCursor *string     `json:"next_cursor"`
		}
		if err := callHost(sdk.FnEntitiesList, args, &res); err != nil {
			return nil, err
		}
		all = append(all, res.Items...)
		if res.NextCursor == nil || *res.NextCursor == "" {
			return all, nil
		}
		cursor = *res.NextCursor
	}
	return nil, errors.New("entities.list: too many pages")
}

// attrInt reads a number the host may send as a float or a string and clamps
// it to lo..hi. ok is false when it is missing or not a number.
func attrInt(v any, lo, hi int) (n int, ok bool) {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case string:
		p, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return 0, false
		}
		f = p
	default:
		return 0, false
	}
	if math.IsNaN(f) {
		return 0, false
	}
	return int(max(float64(lo), min(float64(hi), math.Trunc(f)))), true
}

const (
	kindRoom = "room"
	kindHome = "entire_place"
)

// stayKind is the entry's stay_kind: entire_place, else room (missing, empty or unknown).
func stayKind(attrs map[string]any) string {
	if v, _ := attrs["stay_kind"].(string); v == kindHome {
		return kindHome
	}
	return kindRoom
}

// roomRow maps an entry to a stay_room_types row. The room schema allows
// size_m2 0, the table does not: 0 or missing is NULL.
func roomRow(e roomEntry) map[string]any {
	adults, ok := attrInt(e.Attributes["max_adults"], 1, 20)
	if !ok {
		adults = 2
	}
	children, _ := attrInt(e.Attributes["max_children"], 0, 20)
	var size any
	if n, ok := attrInt(e.Attributes["size_m2"], 0, 10000); ok && n > 0 {
		size = n
	}
	return map[string]any{
		"id": e.ID, "slug": e.Slug, "name": e.Name,
		"max_adults": adults, "max_children": children, "size_m2": size,
		"active": e.Status == "published", "stay_kind": stayKind(e.Attributes),
	}
}

// upsertRooms writes the rows in one statement. With markMissing, room types
// that are not in rows become inactive; none is ever deleted, holds and
// bookings point at them.
func upsertRooms(rows []map[string]any, markMissing bool) error {
	b, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return dbExec(`WITH r AS (SELECT * FROM jsonb_to_recordset($1::jsonb)
    AS x(id text, slug text, name text, max_adults int, max_children int, size_m2 int, active boolean, stay_kind text)),
 up AS (INSERT INTO stay_room_types (id, slug, name, max_adults, max_children, size_m2, active, stay_kind, updated_at)
    SELECT id, slug, name, max_adults, max_children, size_m2, active, COALESCE(stay_kind, 'room'), now() FROM r
    ON CONFLICT (id) DO UPDATE SET slug = EXCLUDED.slug, name = EXCLUDED.name, max_adults = EXCLUDED.max_adults,
      max_children = EXCLUDED.max_children, size_m2 = EXCLUDED.size_m2, active = EXCLUDED.active, stay_kind = EXCLUDED.stay_kind, updated_at = now()
    RETURNING id)
UPDATE stay_room_types SET active = false, updated_at = now()
 WHERE $2::boolean AND active AND id NOT IN (SELECT id FROM r)`, string(b), markMissing)
}

// keepHomeUnitsSQL ($1: jsonb array of room type ids) keeps one active unit for
// each active whole home among them: it creates a unit when there is none,
// activates the lowest-id unit when none is active, and deactivates extra
// active units unless they have a night from today on (those are counted in
// kept_busy and left alone). A unit created in c is not visible to fu and
// extra in the same statement and needs no activation. The label is the slug
// (20 characters at most), or a shorter slug plus an id hash when taken.
const keepHomeUnitsSQL = `WITH h AS (SELECT r.id, r.slug FROM stay_room_types r
    WHERE r.id IN (SELECT jsonb_array_elements_text($1::jsonb)) AND r.active AND r.stay_kind = 'entire_place'),
 c AS (INSERT INTO stay_units (room_type_id, label)
    SELECT h.id, CASE WHEN EXISTS (SELECT 1 FROM stay_units x WHERE x.label = left(COALESCE(NULLIF(h.slug, ''), h.id), 20))
                      THEN left(COALESCE(NULLIF(h.slug, ''), h.id), 11) || '-' || left(md5(h.id), 8)
                      ELSE left(COALESCE(NULLIF(h.slug, ''), h.id), 20) END
    FROM h WHERE NOT EXISTS (SELECT 1 FROM stay_units su WHERE su.room_type_id = h.id)
    ON CONFLICT (label) DO NOTHING RETURNING id),
 fu AS (SELECT DISTINCT ON (su.room_type_id) su.id, su.room_type_id, su.active FROM stay_units su JOIN h ON h.id = su.room_type_id
    ORDER BY su.room_type_id, su.active DESC, su.id),
 a AS (UPDATE stay_units SET active = true WHERE id IN (SELECT id FROM fu WHERE NOT active) RETURNING id),
 extra AS (SELECT su.id, EXISTS (SELECT 1 FROM stay_nights n WHERE n.unit_id = su.id AND n.night >= current_date) AS busy
    FROM stay_units su JOIN h ON h.id = su.room_type_id WHERE su.active AND su.id NOT IN (SELECT id FROM fu)),
 d AS (UPDATE stay_units SET active = false WHERE id IN (SELECT id FROM extra WHERE NOT busy) RETURNING id)
SELECT jsonb_build_object('created', (SELECT count(*) FROM c), 'activated', (SELECT count(*) FROM a),
  'deactivated', (SELECT count(*) FROM d), 'kept_busy', (SELECT count(*) FROM extra WHERE busy))`

// keepHomeUnits runs keepHomeUnitsSQL for the whole homes among rows; a batch
// without one makes no database call.
func keepHomeUnits(rows []map[string]any) error {
	var ids []string
	for _, r := range rows {
		if id, _ := r["id"].(string); id != "" && r["stay_kind"] == kindHome {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	b, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	var res struct {
		KeptBusy int `json:"kept_busy"`
	}
	if err := dbJSON(keepHomeUnitsSQL, &res, string(b)); err != nil {
		return err
	}
	if res.KeptBusy > 0 {
		logRoom("room sync: more than one unit has future nights, kept", strings.Join(ids, ","))
	}
	return nil
}

// syncRooms mirrors every room entry into stay_room_types.
func syncRooms() error {
	entries, err := listRooms()
	if err != nil {
		return err
	}
	rows := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		if e.ID != "" {
			rows = append(rows, roomRow(e))
		}
	}
	if err := upsertRooms(rows, true); err != nil {
		return err
	}
	if err := keepHomeUnits(rows); err != nil {
		logRoom("room sync: units failed", "")
	}
	return nil
}

// claimRoomSyncSQL takes the sync window: true for the one caller that moved
// the stamp. One statement, so instances do not race.
const claimRoomSyncSQL = `WITH c AS (INSERT INTO stay_meta (key, value) VALUES ('rooms_synced_at', now()::text)
  ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value
  WHERE stay_meta.value::timestamptz < now() - CASE WHEN EXISTS (SELECT 1 FROM stay_room_types)
    THEN interval '10 minutes' ELSE interval '1 minute' END
  RETURNING 1)
SELECT to_jsonb(EXISTS (SELECT 1 FROM c))`

// syncRoomsIfDue is the next-request sync for rooms the CLI or a kit created
// (no plugin events there). It never fails the page.
func syncRoomsIfDue(path string) {
	if path != pathBook && path != pathDetails && path != pathConfirmed {
		return
	}
	var due bool
	if dbJSON(claimRoomSyncSQL, &due) != nil || !due {
		return
	}
	if err := syncRooms(); err != nil {
		logRoom("room sync failed", "")
	}
}

// logRoom writes one line to the host log; entry ids only, never content.
func logRoom(msg, id string) {
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": msg + " " + id}, nil)
}

// The hooks never return an error: a failing mirror must not fail the save
// that triggered them. The hourly job repairs what they missed.

// onRoomUpdated mirrors one room entry. Entity hooks fire for every content
// type, so other schemas return before any host call.
func onRoomUpdated(ev sdk.EntityEvent) error {
	if ev.SchemaSlug != roomSchema || ev.ID == "" {
		return nil
	}
	var e roomEntry
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": ev.ID}, &e); err != nil {
		logRoom("room sync: read failed", ev.ID)
		return nil
	}
	if e.ID == "" {
		e.ID = ev.ID
	}
	rows := []map[string]any{roomRow(e)}
	if err := upsertRooms(rows, false); err != nil {
		logRoom("room sync: write failed", ev.ID)
		return nil
	}
	if err := keepHomeUnits(rows); err != nil {
		logRoom("room sync: units failed", ev.ID)
	}
	return nil
}

// onRoomDeleted deactivates the room type of a deleted entry; the entry is
// gone, so there is nothing to read.
func onRoomDeleted(ev sdk.EntityEvent) error {
	if ev.SchemaSlug != roomSchema || ev.ID == "" {
		return nil
	}
	if err := dbExec(`UPDATE stay_room_types SET active = false, updated_at = now() WHERE id = $1`, ev.ID); err != nil {
		logRoom("room sync: deactivate failed", ev.ID)
	}
	return nil
}
