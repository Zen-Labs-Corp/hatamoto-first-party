package main

import (
	"errors"
	"slices"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// Builder sources of timed entries: the next times and the weekly line.
// Results are cached with the page, so places left may be as old as the page
// cache; booking re-checks them (holdSlot).

const (
	nextDays        = 14  // horizon of the next times
	nextAllLimit    = 48  // rows read when the page has no entry
	nextAllEntries  = 8   // entries resolved for a page without an entry
	nextAllBudgetMS = 300 // time to resolve them
)

// nextFrom is the sellable-times filter of the next statements: $1 entry (or
// the entry filter of the caller), $2 the sale window in days.
const nextFrom = ` FROM slots s LEFT JOIN schedules sc ON sc.id = coalesce(s.schedule_id, (SELECT min(x.id) FROM schedules x WHERE x.entity_id = s.entity_id))
 WHERE s.status = 'open' AND s.starts_at > now() + make_interval(hours => coalesce(sc.notice_hours, 0))
 AND s.starts_at <= now() + make_interval(days => $2)`

const nextCols = `SELECT s.entity_id, s.starts_at, greatest(s.capacity - s.taken, 0) AS places_left, coalesce(sc.time_zone, '') AS tz`

// nextRowsSQL lists the times of one entry, $3 the horizon in days, $4 the limit.
const nextRowsSQL = `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY t.starts_at), '[]'::jsonb) FROM (` + nextCols + nextFrom + `
 AND s.entity_id = $1 AND s.starts_at <= now() + make_interval(days => $3) ORDER BY s.starts_at LIMIT $4) t`

// nextLaterSQL is the single next time of one entry after the horizon ($3 days).
const nextLaterSQL = `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY t.starts_at), '[]'::jsonb) FROM (` + nextCols + nextFrom + `
 AND s.entity_id = $1 AND s.starts_at > now() + make_interval(days => $3) ORDER BY s.starts_at LIMIT 1) t`

// nextAllSQL lists the times of every entry inside the horizon: $1 is the empty id (it excludes nothing), $3 the horizon, $4 the limit.
const nextAllSQL = `SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY t.starts_at), '[]'::jsonb) FROM (` + nextCols + nextFrom + `
 AND s.entity_id <> $1 AND s.starts_at <= now() + make_interval(days => $3) ORDER BY s.starts_at LIMIT $4) t`

type nextRow struct {
	EntityID string    `json:"entity_id"`
	Starts   time.Time `json:"starts_at"`
	Left     int       `json:"places_left"`
	TZ       string    `json:"tz"`
}

// nextItems lists the sellable times starting within nextDays; for a page with
// an entry and none in that time, the single next later time. Without an entry
// it lists the next times of every scheduled entry. A page with an entry costs
// one entities.get (for title, url and zone), never one per item.
func nextItems(entityID string, limit int) ([]sdk.BuilderDataItem, error) {
	window := loadSettings().slotWindow()
	if entityID == "" {
		return nextAllItems(window, limit)
	}
	var rows []nextRow
	if err := dbJSON(nextRowsSQL, &rows, entityID, window, nextDays, limit); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		if err := dbJSON(nextLaterSQL, &rows, entityID, window, nextDays); err != nil {
			return nil, err
		}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	e, found, err := readSlotEntry(entityID)
	if err != nil || !found {
		return nil, err
	}
	items := make([]sdk.BuilderDataItem, 0, len(rows))
	for _, r := range rows {
		items = append(items, nextItem(r, e))
	}
	return items, nil
}

func nextAllItems(window, limit int) ([]sdk.BuilderDataItem, error) {
	var rows []nextRow
	if err := dbJSON(nextAllSQL, &rows, "", window, nextDays, min(limit, nextAllLimit)); err != nil {
		return nil, err
	}
	dl := newDeadline(nextAllBudgetMS * time.Millisecond)
	entries := map[string]*slotEntry{}
	var items []sdk.BuilderDataItem
	for _, r := range rows {
		e, seen := entries[r.EntityID]
		if !seen {
			if len(entries) >= nextAllEntries || dl.left() <= 0 {
				continue
			}
			entries[r.EntityID] = nil
			found, err := resolveEntry(r.EntityID)
			if err != nil {
				return nil, err
			}
			entries[r.EntityID] = found
			e = found
		}
		if e != nil {
			items = append(items, nextItem(r, *e))
		}
	}
	return items, nil
}

// resolveEntry is readSlotEntry as a pointer, nil when the entry is not sellable.
func resolveEntry(id string) (*slotEntry, error) {
	e, found, err := readSlotEntry(id)
	if err != nil || !found {
		return nil, err
	}
	return &e, nil
}

func nextItem(r nextRow, e slotEntry) sdk.BuilderDataItem {
	loc := slotZone(slotFacts{TZ: r.TZ}, e)
	at := r.Starts.In(loc)
	full := ""
	if r.Left == 0 {
		full = "1"
	}
	return sdk.BuilderDataItem{Title: capString(e.Name), URL: capString(e.URL), Attrs: map[string]string{
		"starts_at": at.Format(time.RFC3339),
		"date":      at.Format(dateLayout),
		"time":      at.Format("15:04"),
		"left":      itoa(int64(r.Left)),
		"full":      full,
		"entry_id":  capString(r.EntityID),
	}}
}

// weekly is the pattern of one schedule as the weekly line needs it.
type weekly struct {
	Weekdays []int `json:"weekdays"`
	Times    []struct {
		At       string `json:"at"`
		Weekdays []int  `json:"weekdays"`
	} `json:"times"`
}

const schedulesSQL = `SELECT coalesce(jsonb_agg(jsonb_build_object('weekdays', weekdays, 'times', times) ORDER BY id), '[]'::jsonb)
 FROM schedules WHERE entity_id = $1 AND (ends_on IS NULL OR ends_on >= current_date)`

var errNoWeekly = errors.New("weekly times unavailable")

// timesValue is the weekly line of the page's entry; empty without one.
func timesValue(entityID string) (string, error) {
	if entityID == "" {
		return "", nil
	}
	var ws []weekly
	if err := dbJSON(schedulesSQL, &ws, entityID); err != nil {
		return "", errNoWeekly
	}
	return weeklyText(ws), nil
}

var dayNames = [...]string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}

// dayList names ISO weekdays: "Daily", "Mon-Fri" for a run of three or more, else "Mon, Wed, Fri".
func dayList(days []int) string {
	var ds []int
	for _, d := range days {
		if d >= 1 && d <= 7 && !slices.Contains(ds, d) {
			ds = append(ds, d)
		}
	}
	slices.Sort(ds)
	if len(ds) == 7 {
		return "Daily"
	}
	var parts []string
	for i := 0; i < len(ds); {
		j := i
		for j+1 < len(ds) && ds[j+1] == ds[j]+1 {
			j++
		}
		if j-i >= 2 {
			parts = append(parts, dayNames[ds[i]-1]+"-"+dayNames[ds[j]-1])
		} else {
			for k := i; k <= j; k++ {
				parts = append(parts, dayNames[ds[k]-1])
			}
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}

// weeklyText says when the schedules run: "Daily 18:00, Sat also 10:00".
func weeklyText(ws []weekly) string {
	var lines []string
	for _, w := range ws {
		var base []string
		extra := map[string][]string{}
		var order []string
		for _, t := range w.Times {
			if len(t.Weekdays) == 0 {
				base = append(base, t.At)
				continue
			}
			k := dayList(t.Weekdays)
			if _, ok := extra[k]; !ok {
				order = append(order, k)
			}
			extra[k] = append(extra[k], t.At)
		}
		var parts []string
		if len(base) > 0 {
			slices.Sort(base)
			parts = append(parts, dayList(w.Weekdays)+" "+strings.Join(base, ", "))
		}
		for _, k := range order {
			slices.Sort(extra[k])
			sep := " "
			if len(base) > 0 {
				sep = " also "
			}
			parts = append(parts, k+sep+strings.Join(extra[k], ", "))
		}
		if len(parts) > 0 {
			lines = append(lines, strings.Join(parts, ", "))
		}
	}
	return capString(strings.Join(lines, "; "))
}
