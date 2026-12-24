package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const sourceSessions = "ext.agenda.sessions"

func init() { guest.OnFilter(sdk.BuilderData, answerBuilder) }

// answerBuilder answers the sessions source and leaves other requests alone.
// A failure yields an empty list, never an error string.
func answerBuilder(r sdk.BuilderDataRequest) (sdk.BuilderDataRequest, error) {
	var s settings
	loaded := false
	for _, q := range r.Requests {
		if q.Source != sourceSessions {
			continue
		}
		if !loaded {
			loaded = true
			s = loadSettings()
		}
		res := sdk.BuilderDataResult{ID: q.ID}
		rows, err := builderRows(q, s)
		if err == nil {
			for _, row := range pickLocale(rows, r.Language) {
				res.Items = append(res.Items, sessionItem(row))
			}
		}
		r.Results = append(r.Results, res)
	}
	return r, nil
}

// builderRows runs the one query of a request; every input goes in as an argument.
func builderRows(q sdk.BuilderDataQuery, s settings) ([]publicRow, error) {
	where := ` AND s.kind = 'session'`
	var args []any
	if day, _ := q.Params["day"].(string); day != "" {
		if _, err := time.Parse(time.DateOnly, day); err == nil {
			args = append(args, day)
			where += fmt.Sprintf(` AND s.day = $%d::date`, len(args))
		}
	}
	if name, _ := q.Params["track"].(string); strings.TrimSpace(name) != "" {
		canonical, _, _ := s.trackIndex(name)
		args = append(args, canonical)
		where += fmt.Sprintf(` AND lower(s.track) = lower($%d)`, len(args))
	}
	args = append(args, builderLimit(q))
	order := fmt.Sprintf(` ORDER BY s.day, s.start_min, s.entry_id LIMIT $%d`, len(args))
	var rows []publicRow
	err := dbJSON(scheduleQuery(where, order), &rows, args...)
	return rows, err
}

// builderLimit is the request's limit (or the limit param) clamped to 1..48.
func builderLimit(q sdk.BuilderDataQuery) int {
	limit := q.Limit
	if limit == 0 {
		switch v := q.Params["limit"].(type) {
		case float64:
			limit = int(v)
		case string:
			limit, _ = strconv.Atoi(strings.TrimSpace(v))
		}
	}
	if limit <= 0 || limit > sdk.MaxBuilderDataItems {
		return sdk.MaxBuilderDataItems
	}
	return limit
}

func sessionItem(r publicRow) sdk.BuilderDataItem {
	var names []string
	for _, sp := range r.Speakers {
		if sp.Name != "" {
			names = append(names, sp.Name)
		}
	}
	attrs := map[string]string{}
	for k, v := range map[string]string{
		"when":     whenText(r),
		"day":      r.Day,
		"start":    hhmm(r.StartMin),
		"end":      hhmm(r.EndMin),
		"room":     r.Room,
		"track":    r.Track,
		"format":   r.Format,
		"speakers": strings.Join(names, ", "),
	} {
		if v != "" {
			attrs[k] = capString(v)
		}
	}
	return sdk.BuilderDataItem{Title: capString(r.Title), URL: r.URL, Attrs: attrs}
}

// capString shortens s to at most sdk.MaxBuilderDataString bytes on a rune
// boundary, replacing invalid UTF-8.
func capString(s string) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= sdk.MaxBuilderDataString {
		return s
	}
	s = s[:sdk.MaxBuilderDataString]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
