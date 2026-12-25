package main

import (
	"regexp"
	"time"
)

// speakerRef is the only speaker data that leaves the plugin: name and link.
type speakerRef struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// publicRow is one scheduled index row with its speakers, as the public
// agenda shows it.
type publicRow struct {
	EntryID   string       `json:"entry_id"`
	Slug      string       `json:"slug"`
	Title     string       `json:"title"`
	URL       string       `json:"url"`
	Day       string       `json:"day"`
	StartMin  int          `json:"start_min"`
	EndMin    int          `json:"end_min"`
	Room      string       `json:"room"`
	Track     string       `json:"track"`
	Format    string       `json:"format"`
	Kind      string       `json:"kind"`
	Locale    string       `json:"locale"`
	UpdatedAt string       `json:"updated_at"`
	Speakers  []speakerRef `json:"speakers"`
}

const maxPublicSessions = 2000

// scheduleSelect reads the scheduled rows with their speakers (name and link
// only, in the order of the session's speaker list).
const scheduleSelect = `SELECT s.entry_id, s.slug, s.title, s.url, s.day, s.start_min, s.end_min, s.room, s.track, s.format, s.kind, s.locale, s.updated_at,
 (SELECT COALESCE(jsonb_agg(jsonb_build_object('name', p.name, 'url', p.url) ORDER BY array_position(s.speaker_ids, p.entry_id)), '[]'::jsonb)
  FROM idx_speakers p WHERE p.entry_id = ANY(s.speaker_ids)) AS speakers
 FROM idx_sessions s WHERE s.day IS NOT NULL AND s.start_min IS NOT NULL AND s.end_min IS NOT NULL AND s.end_min > s.start_min`

// entryIDRe guards the entry id a func or hook passes to a query.
var entryIDRe = regexp.MustCompile(`^[0-9a-fA-F-]{32,36}$`)

func scheduleQuery(where, order string) string {
	return `SELECT COALESCE(jsonb_agg(to_jsonb(t)), '[]'::jsonb) FROM (` + scheduleSelect + where + order + `) t`
}

// loadSchedule returns every scheduled row, breaks included, from the cache
// when the index is unchanged. The rows are shared: callers must not modify
// them. At most maxPublicSessions rows come back; capped says there were more.
func loadSchedule() (rows []publicRow, capped bool, err error) {
	rows, capped, _, err = loadScheduleV()
	return rows, capped, err
}

// loadScheduleRows reads every scheduled row, breaks included, in ONE query.
func loadScheduleRows() (rows []publicRow, capped bool, err error) {
	err = dbJSON(scheduleQuery("", ` ORDER BY s.day, s.start_min, s.entry_id LIMIT 2001`), &rows)
	if err != nil {
		return nil, false, err
	}
	if len(rows) > maxPublicSessions {
		rows, capped = rows[:maxPublicSessions], true
	}
	return rows, capped, nil
}

// loadSession reads the scheduled row of one entry.
func loadSession(id string) (publicRow, bool, error) {
	var rows []publicRow
	if err := dbJSON(scheduleQuery(` AND s.entry_id = $1`, ` LIMIT 1`), &rows, id); err != nil {
		return publicRow{}, false, err
	}
	if len(rows) == 0 {
		return publicRow{}, false, nil
	}
	return rows[0], true, nil
}

// loadSpeakerSessions reads the scheduled sessions of one speaker by day and start.
func loadSpeakerSessions(id string, limit int) ([]publicRow, error) {
	var rows []publicRow
	err := dbJSON(scheduleQuery(` AND $1 = ANY(s.speaker_ids)`, ` ORDER BY s.day, s.start_min, s.entry_id LIMIT $2`), &rows, id, limit)
	return rows, err
}

// pickLocale keeps the rows of one locale, so a session that exists in several
// languages shows once: the page's locale when any row has it, else the
// locale with the most rows (the smaller name on a tie). Rows without a
// locale always stay.
func pickLocale(rows []publicRow, locale string) []publicRow {
	count := map[string]int{}
	for _, r := range rows {
		if r.Locale != "" {
			count[r.Locale]++
		}
	}
	best := ""
	if count[locale] > 0 {
		best = locale
	} else {
		if len(count) < 2 {
			return rows
		}
		for l, n := range count {
			if best == "" || n > count[best] || (n == count[best] && l < best) {
				best = l
			}
		}
	}
	out := rows[:0:0]
	for _, r := range rows {
		if r.Locale == "" || r.Locale == best {
			out = append(out, r)
		}
	}
	return out
}

// localTime is the instant of min minutes after midnight of day in loc.
func localTime(day string, min int, loc *time.Location) (time.Time, bool) {
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(d.Year(), d.Month(), d.Day(), 0, min, 0, 0, loc), true
}

// longDayLabel is a label like "Thu 3 June"; the day itself when it is not a date.
func longDayLabel(day string) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return t.Format("Mon 2 January")
}

// whenText is "Thu 3 June, 10:30-11:00".
func whenText(r publicRow) string {
	return longDayLabel(r.Day) + ", " + hhmm(r.StartMin) + "-" + hhmm(r.EndMin)
}
