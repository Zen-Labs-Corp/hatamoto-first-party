package main

import (
	"encoding/json"
	"encoding/json/jsontext"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() {
	guest.OnFunc("next_match", nextMatchFunc)
	guest.OnFunc("last_result", lastResultFunc)
	guest.OnFunc("upcoming", upcomingFunc)
	guest.OnFunc("form", formFunc)
	guest.OnFunc("match", matchFunc)
}

// Every func returns plain text (the host escapes it). A bad argument or a
// panic gives "" and no error; a host or database failure is logged by code
// and returned with "", so the host does not cache the page with the answer
// missing.

const formLength = 5

// stringArg reads a JSON string.
func stringArg(v jsontext.Value) (string, bool) {
	var s string
	return s, json.Unmarshal(v, &s) == nil
}

// indexArg reads 1..maxFuncIndex from a JSON number or numeric string.
func indexArg(v jsontext.Value) (int, bool) {
	var n int
	if json.Unmarshal(v, &n) != nil {
		s, ok := stringArg(v)
		if !ok {
			return 0, false
		}
		var err error
		if n, err = strconv.Atoi(s); err != nil {
			return 0, false
		}
	}
	return n, n >= 1 && n <= maxFuncIndex
}

// teamArg reads a team slug; "" is allowed only when blank is true.
func teamArg(v jsontext.Value, blank bool) (string, bool) {
	s, ok := stringArg(v)
	if !ok || (s == "" && !blank) || (s != "" && !teamSlugRe.MatchString(s)) {
		return "", false
	}
	return s, true
}

// safeFunc is the shared frame of the funcs: recover, count the arguments.
func safeFunc(args []jsontext.Value, n int, body func() (string, error)) (out string, err error) {
	defer func() {
		if recover() != nil {
			out, err = "", nil
		}
	}()
	if len(args) != n {
		return "", nil
	}
	return body()
}

// failed logs a func's host error and passes it on.
func failed(step string, err error) (string, error) {
	logWarn("fixtures: " + step + ": " + hostCode(err))
	return "", err
}

// funcMemo keeps what one page render asks for again and again (next_match prints up to 7 fields, a
// results strip 4 fields of 3 rows): the settings and row sets, per instance, for 2 seconds. Only the
// template funcs use it; pages and the admin read fresh.
const (
	funcMemoTTL = 2 * time.Second
	funcMemoMax = 32
)

var funcMemo struct {
	at   time.Time
	s    *settings
	rows map[string][]pubMatch
}

// memoFresh empties the memo when it is older than the TTL or full.
func memoFresh() {
	if funcMemo.rows == nil || !now().Before(funcMemo.at.Add(funcMemoTTL)) || len(funcMemo.rows) >= funcMemoMax {
		funcMemo.at, funcMemo.s, funcMemo.rows = now(), nil, map[string][]pubMatch{}
	}
}

// memoSettings is loadSettings, read once per memo window.
func memoSettings() settings {
	memoFresh()
	if funcMemo.s == nil {
		s := loadSettings()
		funcMemo.s = &s
	}
	return *funcMemo.s
}

// memoRows returns the rows stored under key, else loads them. An error is not kept.
func memoRows(key string, load func() ([]pubMatch, error)) ([]pubMatch, error) {
	memoFresh()
	if rows, ok := funcMemo.rows[key]; ok {
		return rows, nil
	}
	rows, err := load()
	if err != nil {
		return nil, err
	}
	funcMemo.rows[key] = rows
	return rows, nil
}

// resetFuncMemo empties the memo (tests).
func resetFuncMemo() { funcMemo.at, funcMemo.s, funcMemo.rows = time.Time{}, nil, nil }

// nth reads the n-th row (1-based) of a view of one team, or of every team of
// the club when team is "". The first maxFuncIndex rows are read once and
// shared by the calls of one render.
func nth(team string, n int, mode string) (pubMatch, bool, error) {
	rows, err := memoRows(team+"|"+mode, func() ([]pubMatch, error) {
		f := matchFilter{Team: team, Mode: mode, Limit: maxFuncIndex, Ours: true}
		if mode == modeResults {
			f.Desc = true
			f.To = now().Add(time.Minute)
		} else {
			f.From = now()
		}
		rows, _, err := loadMatches(f)
		return rows, err
	})
	if err != nil || n < 1 || n > len(rows) {
		return pubMatch{}, false, err
	}
	return rows[n-1], true, nil
}

// matchField is one field of a row as text, from the point of view of team
// ("" picks the club's own side).
func matchField(r pubMatch, team, field string, loc *time.Location) string {
	k := r.Kickoff.In(loc)
	us := perspective(r, team)
	switch field {
	case "date":
		return k.Format("Mon 2 Jan")
	case "time":
		return k.Format("15:04")
	case "opponent":
		switch us {
		case "home":
			return r.Away.Name
		case "away":
			return r.Home.Name
		}
		return r.Home.Name + " v " + r.Away.Name
	case "venue":
		return firstNonEmpty(r.VenueText, r.VenueName)
	case "home_away":
		switch us {
		case "home":
			return "Home"
		case "away":
			return "Away"
		}
	case "competition":
		return r.Competition
	case "url":
		return "/matches/" + r.Slug
	case "score":
		return scoreText(r)
	case "outcome":
		return outcome(r, us)
	}
	return ""
}

// rowFunc is the body of next_match, last_result and upcoming: a team, an
// optional position, a field.
func rowFunc(args []jsontext.Value, indexed, blankTeam bool, mode string) (string, error) {
	argc := 2
	if indexed {
		argc = 3
	}
	return safeFunc(args, argc, func() (string, error) {
		team, ok := teamArg(args[0], blankTeam)
		if !ok {
			return "", nil
		}
		pos, field := 1, args[len(args)-1]
		if indexed {
			if pos, ok = indexArg(args[1]); !ok {
				return "", nil
			}
		}
		fld, ok := stringArg(field)
		if !ok {
			return "", nil
		}
		loc, _ := siteLocation(memoSettings())
		r, found, err := nth(team, pos, mode)
		if err != nil {
			return failed("func rows", err)
		}
		if !found {
			return "", nil
		}
		return matchField(r, team, fld, loc), nil
	})
}

// nextMatchFunc is `plugin_fixtures_next_match <team slug or ""> <field>`.
func nextMatchFunc(args []jsontext.Value) (string, error) {
	return rowFunc(args, false, true, modeScheduled)
}

// lastResultFunc is `plugin_fixtures_last_result <team slug> <n> <field>`.
func lastResultFunc(args []jsontext.Value) (string, error) {
	return rowFunc(args, true, false, modeResults)
}

// upcomingFunc is `plugin_fixtures_upcoming <team slug> <n> <field>`.
func upcomingFunc(args []jsontext.Value) (string, error) {
	return rowFunc(args, true, false, modeScheduled)
}

// formFunc is `plugin_fixtures_form <team slug>`: the last five outcomes,
// oldest first, such as "W W D L W". Results without an outcome are skipped.
func formFunc(args []jsontext.Value) (string, error) {
	return safeFunc(args, 1, func() (string, error) {
		team, ok := teamArg(args[0], false)
		if !ok {
			return "", nil
		}
		rows, _, err := loadMatches(matchFilter{Team: team, Mode: modeResults, Desc: true, To: now().Add(time.Minute), Limit: formLength})
		if err != nil {
			return failed("func form", err)
		}
		var out []string
		for i := len(rows) - 1; i >= 0; i-- {
			if o := outcome(rows[i], perspective(rows[i], team)); o != "" {
				out = append(out, o)
			}
		}
		return strings.Join(out, " "), nil
	})
}

// venueEntry is the part of a venue entry the match func needs.
type venueEntry struct {
	Name       string `json:"name"`
	Attributes struct {
		MapURL string `json:"map_url"`
	} `json:"attributes"`
}

// loadVenue reads a venue entry. A venue that is gone gives an empty entry.
func loadVenue(id string) (venueEntry, error) {
	var v venueEntry
	if id == "" || len(id) > 64 {
		return v, nil
	}
	err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &v)
	if err != nil && (hostCodeOf(err) == sdk.ErrNotFound || hostCodeOf(err) == sdk.ErrInvalidArgument) {
		return venueEntry{}, nil
	}
	return v, err
}

// ourTeam is the team slug a calendar link belongs to: the home side's when it
// is ours, else the away side's.
func ourTeam(r pubMatch) string { return firstNonEmpty(r.Home.TeamSlug, r.Away.TeamSlug) }

// matchFunc is `plugin_fixtures_match <match slug> <field>`.
func matchFunc(args []jsontext.Value) (string, error) {
	return safeFunc(args, 2, func() (string, error) {
		slug, ok := stringArg(args[0])
		field, ok2 := stringArg(args[1])
		if !ok || !ok2 || !matchSlugRe.MatchString(slug) {
			return "", nil
		}
		rows, err := memoRows("slug|"+slug, func() ([]pubMatch, error) {
			rows, _, err := loadMatches(matchFilter{Slug: slug, Mode: modeAny, Limit: 1})
			return rows, err
		})
		if err != nil {
			return failed("func match", err)
		}
		if len(rows) == 0 {
			return "", nil
		}
		r := rows[0]
		switch field {
		case "state":
			return stateLabel(r.State), nil
		case "calendar_url":
			if t := ourTeam(r); t != "" {
				return "/p/fixtures/calendar/" + t + ".ics", nil
			}
			return "", nil
		case "venue", "directions_url":
			v, err := loadVenue(r.VenueEntityID)
			if err != nil {
				return failed("func venue", err)
			}
			if field == "directions_url" {
				if isHTTPURL(v.Attributes.MapURL) {
					return v.Attributes.MapURL, nil
				}
				return "", nil
			}
			return firstNonEmpty(v.Name, r.VenueText, r.VenueName), nil
		case "last_meeting":
			return lastMeeting(r)
		case "score_pending":
			if r.Pending {
				return scoreText(r), nil
			}
		}
		return "", nil
	})
}

// lastMeeting is the previous played match between the same two sides, as
// "Away Town 1-2 Home FC (Sep 2026)"; "" for a first meeting.
func lastMeeting(r pubMatch) (string, error) {
	rows, _, err := loadMatches(matchFilter{Mode: modeResults, Desc: true, To: r.Kickoff, Limit: 1, Pair: [2]string{r.Home.Name, r.Away.Name}})
	if err != nil {
		return failed("func last meeting", err)
	}
	if len(rows) == 0 {
		return "", nil
	}
	p := rows[0]
	loc, _ := siteLocation(memoSettings())
	mid := scoreText(p)
	if mid == "" {
		mid = "v"
	}
	return p.Home.Name + " " + mid + " " + p.Away.Name + " (" + p.Kickoff.In(loc).Format("Jan 2006") + ")", nil
}

// isHTTPURL reports an absolute http or https URL without spaces.
func isHTTPURL(s string) bool {
	rest, ok := strings.CutPrefix(s, "https://")
	if !ok {
		rest, ok = strings.CutPrefix(s, "http://")
	}
	return ok && rest != "" && rest[0] != '/' && !strings.ContainsAny(s, " \t\r\n")
}
