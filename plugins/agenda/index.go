package main

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	listPageSize = 200
	maxTextBytes = 200
	maxURLBytes  = 500

	tableSessions = "idx_sessions"
	tableSpeakers = "idx_speakers"
)

// clock is the elapsed-time source of the call budgets; tests replace it.
var clock = time.Now

// entityDTO is the part of the host's entity JSON this plugin reads.
type entityDTO struct {
	ID         string         `json:"id"`
	SchemaSlug string         `json:"schema_slug"`
	Slug       string         `json:"slug"`
	Name       string         `json:"name"`
	Status     string         `json:"status"`
	URL        string         `json:"url"`
	Locale     string         `json:"locale"`
	Attributes map[string]any `json:"attributes"`
}

// sessionRow mirrors idx_sessions; the json names are the column names.
type sessionRow struct {
	EntryID    string   `json:"entry_id"`
	Slug       string   `json:"slug"`
	Title      string   `json:"title"`
	URL        string   `json:"url"`
	Day        *string  `json:"day"`
	StartMin   *int     `json:"start_min"`
	EndMin     *int     `json:"end_min"`
	Room       string   `json:"room"`
	Track      string   `json:"track"`
	Format     string   `json:"format"`
	Level      string   `json:"level"`
	Kind       string   `json:"kind"`
	SpeakerIDs []string `json:"speaker_ids"`
	Locale     string   `json:"locale"`
	SourceUID  string   `json:"-"`
}

// speakerRow mirrors idx_speakers. SourceUID is only used to link the speaker
// to speakers_map; it is not stored in the index.
type speakerRow struct {
	EntryID   string `json:"entry_id"`
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	SourceUID string `json:"-"`
}

func attrString(a map[string]any, key string) string {
	s, _ := a[key].(string)
	return strings.TrimSpace(s)
}

// attrStrings reads an attribute that is a list of strings or one string.
func attrStrings(a map[string]any, key string) []string {
	out := []string{}
	switch v := a[key].(type) {
	case string:
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	case []any:
		for _, x := range v {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
	}
	return out
}

// clockMinutes reads HH:MM as minutes after midnight.
func clockMinutes(s string) *int {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return nil
	}
	m := t.Hour()*60 + t.Minute()
	return &m
}

// sessionFrom builds the index row of a session entry. A session without a
// valid day and a start before its end is unscheduled: day and times are null.
func sessionFrom(e entityDTO) sessionRow {
	a := e.Attributes
	r := sessionRow{
		EntryID:    e.ID,
		Slug:       capBytes(e.Slug, maxTextBytes),
		Title:      capBytes(strings.TrimSpace(e.Name), maxTextBytes),
		URL:        capBytes(e.URL, maxURLBytes),
		Room:       capBytes(attrString(a, "room"), maxTextBytes),
		Track:      capBytes(attrString(a, "track"), maxTextBytes),
		Format:     capBytes(attrString(a, "format"), maxTextBytes),
		Level:      capBytes(attrString(a, "level"), maxTextBytes),
		Kind:       "session",
		SpeakerIDs: attrStrings(a, "speakers"),
		Locale:     capBytes(strings.TrimSpace(e.Locale), maxTextBytes),
		SourceUID:  attrString(a, "source_uid"),
	}
	if attrString(a, "kind") == "break" {
		r.Kind = "break"
	}
	day := attrString(a, "day")
	start, end := clockMinutes(attrString(a, "start")), clockMinutes(attrString(a, "end"))
	if _, err := time.Parse(time.DateOnly, day); err == nil && start != nil && end != nil && *end > *start {
		r.Day, r.StartMin, r.EndMin = &day, start, end
	}
	return r
}

func speakerFrom(e entityDTO) speakerRow {
	return speakerRow{
		EntryID:   e.ID,
		Slug:      capBytes(e.Slug, maxTextBytes),
		Name:      capBytes(strings.TrimSpace(e.Name), maxTextBytes),
		URL:       capBytes(e.URL, maxURLBytes),
		SourceUID: attrString(e.Attributes, "source_uid"),
	}
}

// dbExec runs one statement that changes rows.
func dbExec(sql string, args ...any) error {
	return callHost(sdk.FnDBExec, map[string]any{"sql": sql, "args": args}, nil)
}

// dbJSON runs a query that returns a single jsonb (or json) cell and decodes
// it into out.
func dbJSON(sql string, out any, args ...any) error {
	var res struct {
		Rows [][]json.RawMessage `json:"rows"`
	}
	if err := callHost(sdk.FnDBQuery, map[string]any{"sql": sql, "args": args}, &res); err != nil {
		return err
	}
	if len(res.Rows) == 0 || len(res.Rows[0]) == 0 {
		return errors.New("query returned no rows")
	}
	cell := res.Rows[0][0]
	// jsonb may arrive as a JSON value or as a JSON string holding JSON.
	var s string
	if json.Unmarshal(cell, &s) == nil && len(s) > 0 && (s[0] == '[' || s[0] == '{') {
		cell = json.RawMessage(s)
	}
	return json.Unmarshal(cell, out)
}

func marshalRows[T any](rows []T) (string, error) {
	if rows == nil {
		rows = []T{}
	}
	b, err := json.Marshal(rows)
	return string(b), err
}

// upsertSessions writes the rows with one statement.
func upsertSessions(rows []sessionRow) error {
	if len(rows) == 0 {
		return nil
	}
	doc, err := marshalRows(rows)
	if err != nil {
		return err
	}
	return dbExec(`INSERT INTO idx_sessions (entry_id, slug, title, url, day, start_min, end_min, room, track, format, level, kind, speaker_ids, locale)
SELECT entry_id, slug, title, url, day, start_min, end_min, room, track, format, level, kind,
       ARRAY(SELECT jsonb_array_elements_text(speaker_ids)), locale
FROM jsonb_to_recordset($1::jsonb) AS r(entry_id text, slug text, title text, url text, day date, start_min integer, end_min integer,
     room text, track text, format text, level text, kind text, speaker_ids jsonb, locale text)
ON CONFLICT (entry_id) DO UPDATE SET slug = EXCLUDED.slug, title = EXCLUDED.title, url = EXCLUDED.url, day = EXCLUDED.day,
 start_min = EXCLUDED.start_min, end_min = EXCLUDED.end_min, room = EXCLUDED.room, track = EXCLUDED.track,
 format = EXCLUDED.format, level = EXCLUDED.level, kind = EXCLUDED.kind, speaker_ids = EXCLUDED.speaker_ids, locale = EXCLUDED.locale, updated_at = now()`, doc)
}

// upsertSpeakers writes the rows with one statement.
func upsertSpeakers(rows []speakerRow) error {
	if len(rows) == 0 {
		return nil
	}
	doc, err := marshalRows(rows)
	if err != nil {
		return err
	}
	return dbExec(`INSERT INTO idx_speakers (entry_id, slug, name, url)
SELECT entry_id, slug, name, url
FROM jsonb_to_recordset($1::jsonb) AS r(entry_id text, slug text, name text, url text)
ON CONFLICT (entry_id) DO UPDATE SET slug = EXCLUDED.slug, name = EXCLUDED.name, url = EXCLUDED.url, updated_at = now()`, doc)
}

// deleteIndexed removes one entry from an index table. The table is one of
// the two constants, never a value from input.
func deleteIndexed(table, id string) error {
	switch table {
	case tableSessions:
		return dbExec(`DELETE FROM idx_sessions WHERE entry_id = $1`, id)
	case tableSpeakers:
		if err := dbExec(`UPDATE speakers_map SET entry_id = NULL WHERE entry_id = $1`, id); err != nil {
			return err
		}
		return dbExec(`DELETE FROM idx_speakers WHERE entry_id = $1`, id)
	}
	return errors.New("unknown index table")
}

// indexedIDs maps the entry id of every indexed row to its updated_at.
func indexedIDs(table string) (map[string]string, error) {
	var q string
	switch table {
	case tableSessions:
		q = `SELECT COALESCE(jsonb_object_agg(entry_id, updated_at), '{}'::jsonb) FROM idx_sessions`
	case tableSpeakers:
		q = `SELECT COALESCE(jsonb_object_agg(entry_id, updated_at), '{}'::jsonb) FROM idx_speakers`
	default:
		return nil, errors.New("unknown index table")
	}
	var m map[string]string
	err := dbJSON(q, &m)
	return m, err
}

var speakerUIDRe = regexp.MustCompile(`^speaker-([0-9]{1,18})$`)

// linkSpeaker records the entry id of a speaker staged from a proposal: the
// entry's source_uid is speaker-<speakers_map.id>.
func linkSpeaker(r speakerRow) error {
	m := speakerUIDRe.FindStringSubmatch(r.SourceUID)
	if m == nil {
		return nil
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return nil
	}
	// The first live entry keeps the link: a copy of the page with the same
	// source_uid does not take it over. A link to an entry that is gone is replaced.
	return dbExec(`UPDATE speakers_map SET entry_id = $1 WHERE id = $2 AND entry_id IS DISTINCT FROM $1
 AND (entry_id IS NULL OR NOT EXISTS (SELECT 1 FROM idx_speakers s WHERE s.entry_id = speakers_map.entry_id))`, r.EntryID, id)
}

var sessionUIDRe = regexp.MustCompile(`^session-([0-9]{1,18})$`)

// linkSession records the entry id of a session staged from a proposal: the
// entry's source_uid is session-<proposals.id>. A proposal keeps its first link.
func linkSession(entryID, sourceUID string) error {
	m := sessionUIDRe.FindStringSubmatch(sourceUID)
	if m == nil || entryID == "" {
		return nil
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return nil
	}
	return dbExec(`UPDATE proposals SET session_entry_id = $1 WHERE id = $2 AND session_entry_id IS NULL`, entryID, id)
}

// indexEmpty reports that neither index table has a row.
func indexEmpty() (bool, error) {
	var empty bool
	err := dbJSON(`SELECT to_jsonb(NOT EXISTS (SELECT 1 FROM idx_sessions) AND NOT EXISTS (SELECT 1 FROM idx_speakers))`, &empty)
	return empty, err
}

// isNotFound reports a host not_found error.
func isNotFound(err error) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && he.Code == sdk.ErrNotFound
}
