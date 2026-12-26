package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	sideColumns    = []string{"name", "division", "team", "manager_name", "manager_email"}
	fixtureColumns = []string{"date", "time", "home", "away", "competition", "division", "round", "venue"}

	requiredSideColumns    = []string{"name"}
	requiredFixtureColumns = []string{"date", "time", "home", "away"}
)

// importLookup is what the check needs to know about the season. Names are
// keyed lower case; teams and venues by entry slug. An id of 0 in Divisions
// marks a name that two competitions share.
type importLookup struct {
	Sides        map[string]int64
	Divisions    map[string]int64
	Competitions map[string]int64
	Teams        map[string]string // slug -> entry id
	Venues       map[string]string
	TeamNames    map[string]string // slug -> entry name
	VenueNames   map[string]string
	// Competition is the one the request names; a fixture row without a
	// competition column joins it. DivisionComp says which competition owns
	// each division id.
	Competition  int64
	DivisionComp map[int64]int64
}

type sideRow struct {
	Name         string
	DivisionID   int64
	TeamID       string
	TeamSlug     string
	TeamName     string
	ManagerName  string
	ManagerEmail string
	Exists       bool // the season already has a side of this name
}

type fixtureRow struct {
	HomeName      string // as typed, for the slug
	AwayName      string
	Kickoff       time.Time
	HomeID        int64
	AwayID        int64
	CompetitionID int64
	DivisionID    int64
	Round         int
	VenueEntityID string
	VenueSlug     string
	VenueText     string
}

// rowCheck is one data row. Exactly one of Side and Fixture is set when
// Errors is empty.
type rowCheck struct {
	Line    int
	Errors  []string
	Side    *sideRow
	Fixture *fixtureRow
}

// checkImport reads a sides or fixtures file and checks every row against the
// season. It writes nothing. A header problem fails the whole file; row
// problems come back per row. Cells are plain text: a leading = + - @ has no
// meaning here and the value is kept as typed.
func checkImport(kind, text string, lk importLookup, loc *time.Location) ([]rowCheck, error) {
	var known, required []string
	switch kind {
	case "sides":
		known, required = sideColumns, requiredSideColumns
	case "fixtures":
		known, required = fixtureColumns, requiredFixtureColumns
	default:
		return nil, errors.New("Pick sides or fixtures.")
	}
	header, rows, lines, err := parseCSV(text)
	if err != nil {
		return nil, err
	}
	col := map[string]int{}
	for i, h := range header {
		name := normHeader(h)
		switch {
		case name == "":
			continue
		case !slices.Contains(known, name):
			return nil, fmt.Errorf("Unknown column: %s.", cleanCell(h))
		}
		if _, dup := col[name]; dup {
			return nil, fmt.Errorf("Duplicate column: %s.", name)
		}
		col[name] = i
	}
	for _, name := range required {
		if _, ok := col[name]; !ok {
			return nil, fmt.Errorf("Missing column: %s.", name)
		}
	}
	cell := func(row []string, name string) string {
		if i, ok := col[name]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	var out []rowCheck
	seen := map[string]bool{}
	for i, row := range rows {
		if !slices.ContainsFunc(row, func(c string) bool { return strings.TrimSpace(c) != "" }) {
			continue
		}
		rc := rowCheck{Line: lines[i]}
		if len(row) > len(header) {
			rc.Errors = append(rc.Errors, "Too many cells in this row.")
		}
		if kind == "sides" {
			rc.Side = checkSide(&rc, func(n string) string { return cell(row, n) }, lk, seen)
		} else {
			rc.Fixture = checkFixture(&rc, func(n string) string { return cell(row, n) }, lk, loc)
		}
		if len(rc.Errors) > 0 {
			rc.Side, rc.Fixture = nil, nil
		}
		out = append(out, rc)
	}
	return out, nil
}

// cleanCell shortens a cell for an error message.
func cleanCell(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' {
			return ' '
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > 40 {
		return string(r[:40]) + "..."
	}
	return s
}

func checkSide(rc *rowCheck, cell func(string) string, lk importLookup, seen map[string]bool) *sideRow {
	fail := func(format string, a ...any) { rc.Errors = append(rc.Errors, fmt.Sprintf(format, a...)) }
	s := &sideRow{}
	name, ok := cleanText(cell("name"), 80)
	switch {
	case name == "":
		fail("Name is required.")
	case !ok:
		fail("Name must be up to 80 characters.")
	default:
		s.Name = name
		key := strings.ToLower(name)
		if seen[key] {
			fail("Duplicate side name.")
		}
		seen[key] = true
		_, s.Exists = lk.Sides[key]
	}
	if d := cell("division"); d != "" {
		s.DivisionID = lookupDivision(rc, d, lk)
	}
	if t := strings.ToLower(cell("team")); t != "" {
		if id, ok := lk.Teams[t]; ok {
			s.TeamID, s.TeamSlug, s.TeamName = id, t, lk.TeamNames[t]
		} else {
			fail("Unknown team entry: %s.", cleanCell(t))
		}
	}
	if s.ManagerName, ok = cleanText(cell("manager_name"), 120); !ok {
		fail("Manager name must be up to 120 characters.")
	}
	if s.ManagerEmail, ok = cleanText(cell("manager_email"), 254); !ok || !validEmail(s.ManagerEmail) {
		fail("Bad email.")
	}
	return s
}

func lookupDivision(rc *rowCheck, name string, lk importLookup) int64 {
	id, ok := lk.Divisions[strings.ToLower(name)]
	switch {
	case !ok:
		rc.Errors = append(rc.Errors, fmt.Sprintf("Unknown division: %s.", cleanCell(name)))
	case id == 0:
		rc.Errors = append(rc.Errors, fmt.Sprintf("Division name is used twice: %s.", cleanCell(name)))
	}
	return id
}

func checkFixture(rc *rowCheck, cell func(string) string, lk importLookup, loc *time.Location) *fixtureRow {
	fail := func(format string, a ...any) { rc.Errors = append(rc.Errors, fmt.Sprintf(format, a...)) }
	f := &fixtureRow{}
	date, dateErr := parseImportDate(cell("date"), loc)
	if dateErr {
		fail("Bad date: use YYYY-MM-DD.")
	}
	clock, err := time.Parse("15:04", cell("time"))
	if err != nil {
		fail("Bad time: use HH:MM.")
	}
	if !dateErr && err == nil {
		f.Kickoff = time.Date(date.Year(), date.Month(), date.Day(), clock.Hour(), clock.Minute(), 0, 0, loc)
	}
	side := func(column string) int64 {
		name := cell(column)
		id, ok := lk.Sides[strings.ToLower(name)]
		if !ok {
			fail("Unknown side: %s.", cleanCell(name))
		}
		return id
	}
	f.HomeID, f.AwayID = side("home"), side("away")
	f.HomeName, f.AwayName = cell("home"), cell("away")
	if f.HomeID != 0 && f.HomeID == f.AwayID {
		fail("Home and away are the same side.")
	}
	if c := cell("competition"); c != "" {
		var ok bool
		if f.CompetitionID, ok = lk.Competitions[strings.ToLower(c)]; !ok {
			fail("Unknown competition: %s.", cleanCell(c))
		}
	}
	if f.CompetitionID == 0 {
		f.CompetitionID = lk.Competition
	}
	if d := cell("division"); d != "" {
		f.DivisionID = lookupDivision(rc, d, lk)
		if owner, ok := lk.DivisionComp[f.DivisionID]; ok && f.CompetitionID != 0 && owner != f.CompetitionID {
			fail("Division %s is not in that competition.", cleanCell(d))
		}
	}
	if v := cell("round"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 999 {
			fail("Bad round: use a number from 1 to 999.")
		}
		f.Round = n
	}
	if v := cell("venue"); v != "" {
		if id, ok := lk.Venues[strings.ToLower(v)]; ok {
			f.VenueEntityID, f.VenueSlug, f.VenueText = id, strings.ToLower(v), lk.VenueNames[strings.ToLower(v)]
		} else if text, ok := cleanText(v, 200); ok {
			f.VenueText = text
		} else {
			fail("Venue must be up to 200 characters.")
		}
	}
	return f
}

// parseImportDate takes YYYY-MM-DD or DD/MM/YYYY and nothing else.
func parseImportDate(s string, loc *time.Location) (t time.Time, bad bool) {
	for _, layout := range []string{"2006-01-02", "2/1/2006"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, false
		}
	}
	return time.Time{}, true
}
