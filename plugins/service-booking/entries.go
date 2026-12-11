package main

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const (
	serviceSchema = "service"
	staffSchema   = "team-member"
	listLimit     = 200
	maxListPages  = 20
	maxPriceCents = 10_000_000
)

func init() {
	guest.OnAction(sdk.EntityCreated, onEntryUpdated)   // API or admin create
	guest.OnAction(sdk.EntityPublished, onEntryUpdated) // a draft going live fires only this
	guest.OnAction(sdk.EntityUpdated, onEntryUpdated)
	guest.OnAction(sdk.EntityDeleted, onEntryDeleted)
}

// entry is the part of a service or team-member entity this plugin reads. The
// display name is the entry title.
type entry struct {
	ID     string `json:"id"`
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Path   string `json:"path"`
	// PublishedAt is read for the menu order; the sync ignores it.
	PublishedAt string         `json:"published_at"`
	Attributes  map[string]any `json:"attributes"`
}

// listEntries reads every entry of a schema, page by page. A page that is
// short but carries a cursor is not the last one.
func listEntries(schema string) ([]entry, error) {
	var all []entry
	cursor := ""
	for range maxListPages {
		args := map[string]any{"schema_slug": schema, "limit": listLimit}
		if cursor != "" {
			args["cursor"] = cursor
		}
		var res struct {
			Items      []entry `json:"items"`
			NextCursor *string `json:"next_cursor"`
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

// attrFloat reads a number the host may send as a float or a string.
func attrFloat(v any) (float64, bool) {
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
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// attrInt reads a whole number and clamps it to lo..hi. ok is false when it
// is missing or not a number.
func attrInt(v any, lo, hi int) (n int, ok bool) {
	f, ok := attrFloat(v)
	if !ok {
		return 0, false
	}
	return int(max(float64(lo), min(float64(hi), math.Trunc(f)))), true
}

// attrCents reads a price in whole currency units (a number or "68.00") and
// returns minor units of cur (x100 for EUR, x1 for JPY, x1000 for KWD), the
// scale money.go prints. ok is false when it is missing, negative or absurd.
func attrCents(v any, cur string) (int64, bool) {
	f, ok := attrFloat(v)
	if !ok || f < 0 {
		return 0, false
	}
	c := math.Round(f * math.Pow10(currencyExp(cur)))
	if c > maxPriceCents {
		return 0, false
	}
	return int64(c), true
}

var serviceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// clip cuts s to n runes.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// serviceRow maps an entry to the entry-derived columns of sbk_services. The
// duration is rounded up to a multiple of 5 (the contract's cell size).
func serviceRow(e entry, cur string) map[string]any {
	minutes, ok := attrInt(e.Attributes["duration_minutes"], 5, 600)
	if !ok {
		minutes = 60
	}
	minutes = (minutes + 4) / 5 * 5
	var price any
	if c, ok := attrCents(e.Attributes["price_from"], cur); ok {
		price = c
	}
	order, _ := attrInt(e.Attributes["order"], 0, 100000)
	return map[string]any{
		"service_id": e.ID, "slug": e.Slug, "name": e.Name,
		"duration_minutes": minutes, "price_from_cents": price,
		"sort": order, "active": e.Status == "published",
	}
}

// staffRow maps an entry to the entry-derived columns of sbk_staff.
func staffRow(e entry) map[string]any {
	name := strings.TrimSpace(e.Name)
	if name == "" {
		name = e.Slug
	}
	if name == "" {
		name = "Team member"
	}
	order, _ := attrInt(e.Attributes["order"], 0, 100000)
	role, _ := e.Attributes["role"].(string)
	return map[string]any{
		"entry_id": e.ID, "slug": e.Slug, "name": clip(name, 120),
		"role": clip(strings.TrimSpace(role), 80), "sort": order,
		"active": e.Status == "published",
	}
}

// upsertServices writes the rows in one statement and touches only the
// entry-derived columns, never the owner's rules. With markMissing, services
// that are not in rows become inactive; none is ever deleted.
func upsertServices(rows []map[string]any, markMissing bool) error {
	if rows == nil {
		rows = []map[string]any{}
	}
	b, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return dbExec(`WITH r AS (SELECT * FROM jsonb_to_recordset($1::jsonb)
    AS x(service_id text, slug text, name text, duration_minutes int, price_from_cents bigint, sort int, active boolean)),
 up AS (INSERT INTO sbk_services (service_id, slug, name, duration_minutes, price_from_cents, sort, active, updated_at)
    SELECT service_id, slug, name, duration_minutes, price_from_cents, sort, active, now() FROM r
    ON CONFLICT (service_id) DO UPDATE SET slug = EXCLUDED.slug, name = EXCLUDED.name,
      duration_minutes = EXCLUDED.duration_minutes, price_from_cents = EXCLUDED.price_from_cents,
      sort = EXCLUDED.sort, active = EXCLUDED.active, updated_at = now()
    RETURNING service_id)
UPDATE sbk_services SET active = false, updated_at = now()
 WHERE $2::boolean AND active AND service_id NOT IN (SELECT service_id FROM r)`, string(b), markMissing)
}

// upsertStaff writes the rows in one statement and touches only the
// entry-derived columns, never email or bookable. With markMissing, people
// with a page that is no longer listed become inactive; people without a page
// are never touched.
func upsertStaff(rows []map[string]any, markMissing bool) error {
	if rows == nil {
		rows = []map[string]any{}
	}
	b, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return dbExec(`WITH r AS (SELECT * FROM jsonb_to_recordset($1::jsonb)
    AS x(entry_id text, slug text, name text, role text, sort int, active boolean)),
 up AS (INSERT INTO sbk_staff (entry_id, slug, name, role, sort, active, updated_at)
    SELECT entry_id, slug, name, role, sort, active, now() FROM r
    ON CONFLICT (entry_id) DO UPDATE SET slug = EXCLUDED.slug, name = EXCLUDED.name, role = EXCLUDED.role,
      sort = EXCLUDED.sort, active = EXCLUDED.active, updated_at = now()
    RETURNING id)
UPDATE sbk_staff SET active = false, updated_at = now()
 WHERE $2::boolean AND active AND entry_id IS NOT NULL AND entry_id NOT IN (SELECT entry_id FROM r)`, string(b), markMissing)
}

// syncServices mirrors every service entry into sbk_services.
func syncServices() error {
	entries, err := listEntries(serviceSchema)
	if err != nil {
		return err
	}
	set, err := loadSettingsStrict()
	if err != nil {
		return err
	}
	cur := set.Currency
	rows := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		if serviceIDPattern.MatchString(e.ID) {
			rows = append(rows, serviceRow(e, cur))
		}
	}
	return upsertServices(rows, true)
}

// syncStaff mirrors every team-member entry into sbk_staff.
func syncStaff() error {
	entries, err := listEntries(staffSchema)
	if err != nil {
		return err
	}
	rows := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		if e.ID != "" {
			rows = append(rows, staffRow(e))
		}
	}
	return upsertStaff(rows, true)
}

// syncEntries mirrors both schemas. One failing does not skip the other; the
// first error is returned.
func syncEntries() error {
	err := syncServices()
	if err2 := syncStaff(); err == nil {
		err = err2
	}
	return err
}

// claimEntriesSyncSQL takes the sync window: true for the one caller that
// moved the stamp. One statement, so instances do not race.
const claimEntriesSyncSQL = `WITH c AS (INSERT INTO sbk_meta (key, value) VALUES ('entries_synced_at', now()::text)
  ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value
  WHERE sbk_meta.value::timestamptz < now() - interval '1 minute'
  RETURNING 1)
SELECT to_jsonb(EXISTS (SELECT 1 FROM c))`

// syncEntriesIfDue is the next-request sync for entries the CLI or a kit
// created (no plugin events there). It never fails the caller.
func syncEntriesIfDue() {
	var due bool
	if dbJSON(claimEntriesSyncSQL, &due) != nil || !due {
		return
	}
	if err := syncEntries(); err != nil {
		logEntry("entry sync failed", "")
	}
}

// logEntry writes one line to the host log; entry ids only, never content.
func logEntry(msg, id string) {
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": strings.TrimSpace(msg + " " + id)}, nil)
}

// The hooks never return an error: a failing mirror must not fail the save
// that triggered them. The hourly job repairs what they missed.

// onEntryUpdated mirrors one service or team-member entry. Entity hooks fire
// for every content type, so other schemas return before any host call.
func onEntryUpdated(ev sdk.EntityEvent) error {
	if (ev.SchemaSlug != serviceSchema && ev.SchemaSlug != staffSchema) || ev.ID == "" {
		return nil
	}
	invalidateCatalog()
	var e entry
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": ev.ID}, &e); err != nil {
		logEntry("entry sync: read failed", ev.ID)
		return nil
	}
	if e.ID == "" {
		e.ID = ev.ID
	}
	var err error
	switch ev.SchemaSlug {
	case serviceSchema:
		if !serviceIDPattern.MatchString(e.ID) {
			return nil
		}
		set, serr := loadSettingsStrict()
		if serr != nil {
			// Without the currency the price scale is unknown; the hourly job writes it.
			logEntry("entry sync: settings read failed", ev.ID)
			return nil
		}
		err = upsertServices([]map[string]any{serviceRow(e, set.Currency)}, false)
	case staffSchema:
		err = upsertStaff([]map[string]any{staffRow(e)}, false)
	}
	if err != nil {
		logEntry("entry sync: write failed", ev.ID)
	}
	return nil
}

// onEntryDeleted deactivates the row of a deleted entry; the entry is gone,
// so there is nothing to read, and the history stays.
func onEntryDeleted(ev sdk.EntityEvent) error {
	if ev.ID == "" {
		return nil
	}
	if ev.SchemaSlug == serviceSchema || ev.SchemaSlug == staffSchema {
		invalidateCatalog()
	}
	var err error
	switch ev.SchemaSlug {
	case serviceSchema:
		err = dbExec(`UPDATE sbk_services SET active = false, updated_at = now() WHERE service_id = $1`, ev.ID)
	case staffSchema:
		err = dbExec(`UPDATE sbk_staff SET active = false, updated_at = now() WHERE entry_id = $1`, ev.ID)
	default:
		return nil
	}
	if err != nil {
		logEntry("entry sync: deactivate failed", ev.ID)
	}
	return nil
}
