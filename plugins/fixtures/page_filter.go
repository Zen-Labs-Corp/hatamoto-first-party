package main

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFilter(sdk.RenderPage, pageFilter) }

// listPage is one page the plugin fills: its section type, row mode, the
// heading of a section the page did not have and the empty line.
type listPage struct {
	section, mode, title, empty, emptyFiltered string
}

var listPages = map[string]listPage{
	"/fixtures": {"fixtures_list", modeFixtures, "Fixtures", "No fixtures in the next 14 days.", "No fixtures match this filter."},
	"/results":  {"results_list", modeResults, "Results", "No results in the last 14 days.", "No results match this filter."},
}

const mainBlockID = "fixtures-main"

// pageFilter fills the list section on /fixtures and /results. Every other
// path returns at once; /tables gets the standings table. It never
// fails a render: a panic or a host error leaves the page as it was; these
// pages are never cached, so nothing stale is kept.
func pageFilter(p sdk.PageContext) (out sdk.PageContext, err error) {
	defer func() {
		if recover() != nil {
			out, err = p, nil
		}
	}()
	if p.Path == "/tables" {
		return fillBlocks(p, tablesPage, standingsContent(p.Query)), nil
	}
	if p.Path == pathResults && p.Query["t"] != "" {
		return resultPageFilter(p), nil
	}
	lp, ok := listPages[p.Path]
	if !ok {
		return p, nil
	}
	loc, _ := siteLocation(loadSettings())
	f := pageWindow(parseFilter(p.Query), lp.mode, now(), loc)
	rows, more, err := loadMatches(f)
	if err != nil {
		logWarn("fixtures: page rows: " + hostCode(err))
		return p, nil
	}
	opts, err := loadFilterOptions()
	if err != nil {
		logWarn("fixtures: page filters: " + hostCode(err))
		opts = filterOptions{}
	}
	return fillBlocks(p, lp, listContent(p.Path, lp, f, rows, more, loc, opts)), nil
}

// fillBlocks gives the content to every block of the section type, keeping id
// and title; with none on the page it appends one, so the page works without
// a kit block. p is not changed.
func fillBlocks(p sdk.PageContext, lp listPage, content map[string]any) sdk.PageContext {
	blocks := append([]sdk.Block(nil), p.Blocks...)
	filled := false
	for i, b := range blocks {
		if b.Type == lp.section {
			blocks[i] = sdk.Block{ID: b.ID, Type: b.Type, Title: b.Title, Content: content}
			filled = true
		}
	}
	if !filled {
		c := map[string]any{"title": lp.title}
		for k, v := range content {
			c[k] = v
		}
		blocks = append(blocks, sdk.Block{ID: mainBlockID, Type: lp.section, Content: c})
	}
	p.Blocks = blocks
	return p
}

type namedSlug struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

type filterOptions struct {
	Teams        []namedSlug
	Competitions []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
}

const (
	teamOptionsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('slug', t.slug, 'name', t.name) ORDER BY t.name), '[]'::jsonb) FROM (` +
		`SELECT DISTINCT ON (team_slug) team_slug AS slug, COALESCE(NULLIF(team_name, ''), name) AS name FROM fx_sides ` +
		`WHERE team_slug IS NOT NULL AND team_slug <> '' ORDER BY team_slug, id DESC) t`
	// Competitions of the latest season that is not being deleted.
	competitionOptionsSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', c.id, 'name', c.name) ORDER BY c.name), '[]'::jsonb) FROM fx_competitions c ` +
		`WHERE c.season_id = (SELECT id FROM fx_seasons WHERE NOT deleting ORDER BY COALESCE(starts_on, '0001-01-01'::date) DESC, id DESC LIMIT 1)`
)

func loadFilterOptions() (o filterOptions, err error) {
	if err = dbJSON(teamOptionsSQL, &o.Teams); err != nil {
		return o, err
	}
	err = dbJSON(competitionOptionsSQL, &o.Competitions)
	return o, err
}

// filterHref is the page path with the filter's own fields as a query, never a
// raw request value. A zero field is left out; the page number is only kept
// when above 1.
func filterHref(path string, f matchFilter) string {
	q := url.Values{}
	if f.Team != "" {
		q.Set("team", f.Team)
	}
	if f.Competition != 0 {
		q.Set("competition", strconv.FormatInt(f.Competition, 10))
	}
	if f.Season != 0 {
		q.Set("season", strconv.FormatInt(f.Season, 10))
	}
	if f.Venue != "" {
		q.Set("venue", f.Venue)
	}
	if f.Page > 1 {
		q.Set("page", strconv.Itoa(f.Page))
	}
	if len(q) == 0 {
		return path
	}
	return path + "?" + q.Encode()
}

// filterLinks lists the filters: each link changes one choice and keeps the
// others; the page number always restarts.
func filterLinks(path string, f matchFilter, o filterOptions) []map[string]any {
	f.Page = 0
	link := func(label string, g matchFilter, current bool) map[string]any {
		g.Page = 0
		return map[string]any{"label": label, "href": filterHref(path, g), "current": current}
	}
	var out []map[string]any
	out = append(out, link("All", matchFilter{}, !f.narrowed()))
	for _, t := range o.Teams {
		g := f
		g.Team = t.Slug
		out = append(out, link(t.Name, g, f.Team == t.Slug))
	}
	for _, v := range []string{"home", "away"} {
		g := f
		g.Venue = v
		out = append(out, link(strings.ToUpper(v[:1])+v[1:], g, f.Venue == v))
	}
	for _, c := range o.Competitions {
		g := f
		g.Competition = c.ID
		out = append(out, link(c.Name, g, f.Competition == c.ID))
	}
	return out
}

// rowContent is one table row: only text and links the plugin built itself.
func rowContent(r pubMatch, team string, loc *time.Location) map[string]any {
	k := r.Kickoff.In(loc)
	us := perspective(r, team)
	cls := "fx-row"
	venueLabel := ""
	switch us {
	case "home":
		cls += " is-home"
		venueLabel = "H"
	case "away":
		cls += " is-away"
		venueLabel = "A"
	}
	if stateOff(r.State) {
		cls += " is-off"
	}
	res := outcome(r, us)
	outcomeCls := ""
	switch res {
	case "W":
		outcomeCls = "is-win"
	case "D":
		outcomeCls = "is-draw"
	case "L":
		outcomeCls = "is-loss"
	}
	if outcomeCls != "" {
		cls += " " + outcomeCls
	}
	var where []string
	if v := firstNonEmpty(r.VenueText, r.VenueName); v != "" {
		where = append(where, v)
	}
	if r.Competition != "" {
		where = append(where, r.Competition)
	}
	return map[string]any{
		"date":        k.Format("Mon 2 Jan"),
		"day":         strings.ToUpper(k.Format("Mon")),
		"time":        k.Format("15:04"),
		"datetime":    k.Format(time.RFC3339),
		"home":        r.Home.Name,
		"away":        r.Away.Name,
		"url":         "/matches/" + r.Slug,
		"where":       strings.Join(where, " · "),
		"venue_label": venueLabel,
		"cls":         cls,
		"state":       stateLabel(r.State),
		"score":       scoreText(r),
		"outcome":     res,
		"outcome_cls": outcomeCls,
	}
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// stateLabel is the text of a match that is off; "" for any other state.
func stateLabel(state string) string {
	switch state {
	case "postponed":
		return "Postponed"
	case "cancelled":
		return "Cancelled"
	case "abandoned":
		return "Abandoned"
	}
	return ""
}

// listContent is the content map of a list section.
func listContent(path string, lp listPage, f matchFilter, rows []pubMatch, more bool, loc *time.Location, o filterOptions) map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, rowContent(r, f.Team, loc))
	}
	empty := lp.empty
	if f.narrowed() {
		empty = lp.emptyFiltered
	}
	c := map[string]any{"rows": out, "filters": filterLinks(path, f, o), "empty": empty}
	cur := max(f.Page, 1)
	if cur > 1 {
		g := f
		g.Page = cur - 1
		c["prev_href"] = filterHref(path, g)
	}
	if more {
		g := f
		g.Page = cur + 1
		c["next_href"] = filterHref(path, g)
	}
	return c
}
