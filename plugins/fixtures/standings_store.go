package main

import (
	"strconv"
	"time"
)

// divisionTable is one division's table, ready to print.
type divisionTable struct {
	DivisionID    int64
	CompetitionID int64
	Sides         []standSide
	Title         string // "<competition> <division>"
	Rules         pointsRules
	Rows          []standRow
	Deductions    []string
	Manual        bool   // the rows were typed in, not computed
	Updated       string // YYYY-MM-DD of the manual table; "" for a computed one
}

// divisionObjectSQL is the jsonb document of one division, over the aliases d (fx_divisions) and
// c (fx_competitions): everything one table needs.
const divisionObjectSQL = `jsonb_build_object('title', c.name || ' ' || d.name, 'competition_id', c.id, ` +
	`'rules', jsonb_build_object('win', c.points_win, 'draw', c.points_draw, 'loss', c.points_loss, ` +
	`'forfeit', c.points_forfeit, 'bonus', c.bonus_enabled, 'tie_breakers', to_jsonb(c.tie_breakers)), ` +
	`'sides', (SELECT coalesce(jsonb_agg(jsonb_build_object('id', s.id, 'name', s.name) ORDER BY s.id), '[]'::jsonb) ` +
	`FROM fx_sides s WHERE s.division_id = d.id), ` +
	`'results', (SELECT coalesce(jsonb_agg(jsonb_build_object('home', m.home_side_id, 'away', m.away_side_id, ` +
	`'home_score', r.home_score, 'away_score', r.away_score, 'outcome', r.outcome, 'forfeit', r.forfeit_side, ` +
	`'home_bonus', r.home_bonus, 'away_bonus', r.away_bonus) ORDER BY m.id), '[]'::jsonb) ` +
	`FROM fx_matches m JOIN fx_results r ON r.id = m.result_id ` +
	`WHERE m.division_id = d.id AND m.state = 'played' AND m.sync <> 'delete'), ` +
	`'deductions', (SELECT coalesce(jsonb_agg(jsonb_build_object('side_id', x.side_id, 'points', x.points, ` +
	`'reason', coalesce(x.reason, ''), 'created_at', x.created_at) ORDER BY x.created_at, x.id), '[]'::jsonb) ` +
	`FROM fx_deductions x JOIN fx_sides s ON s.id = x.side_id WHERE x.competition_id = c.id AND s.division_id = d.id), ` +
	`'manual', (SELECT coalesce(jsonb_agg(jsonb_build_object('position', f.position, 'team', f.team, 'played', f.played, ` +
	`'won', f.won, 'drawn', f.drawn, 'lost', f.lost, 'goals_for', f.goals_for, 'goals_against', f.goals_against, ` +
	`'points', f.points) ORDER BY f.position), '[]'::jsonb) FROM fx_manual_rows f WHERE f.division_id = d.id), ` +
	`'updated_on', (SELECT to_char(max(f.updated_on), 'YYYY-MM-DD') FROM fx_manual_rows f WHERE f.division_id = d.id))`

// sqlDivisionData reads one table in one statement.
const sqlDivisionData = `SELECT ` + divisionObjectSQL + ` FROM fx_divisions d JOIN fx_competitions c ON c.id = d.competition_id WHERE d.id = $1::bigint`

// divisionsInSeason is the WHERE of the divisions of a season (of one competition when $2 is set).
// Season 0 means the season that contains today, else the one that started last.
const divisionsInSeason = `c.season_id = coalesce($1::bigint, ` +
	`(SELECT id FROM fx_seasons WHERE starts_on <= current_date AND (ends_on IS NULL OR ends_on >= current_date) ORDER BY starts_on DESC, id DESC LIMIT 1), ` +
	`(SELECT id FROM fx_seasons ORDER BY starts_on DESC NULLS LAST, id DESC LIMIT 1)) ` +
	`AND ($2::bigint IS NULL OR c.id = $2::bigint)`

// sqlTablesData reads one snapshot for the tables page: the cache generation, the number of divisions
// and one page of them with their data. $1 season|null, $2 competition|null, $3 offset, $4 limit.
const sqlTablesData = `WITH l AS (SELECT d.id FROM fx_divisions d JOIN fx_competitions c ON c.id = d.competition_id ` +
	`WHERE ` + divisionsInSeason + `), ` +
	`p AS (SELECT d.id, row_number() OVER (ORDER BY c.id, d.sort, d.id) AS ord FROM fx_divisions d ` +
	`JOIN fx_competitions c ON c.id = d.competition_id WHERE ` + divisionsInSeason + ` ORDER BY ord OFFSET $3::bigint LIMIT $4::bigint) ` +
	`SELECT jsonb_build_object('gen', (SELECT gen FROM fx_cache_gen), 'total', (SELECT count(*) FROM l), ` +
	`'divisions', coalesce((SELECT jsonb_agg(` + divisionObjectSQL + ` || jsonb_build_object('id', d.id) ORDER BY p.ord) ` +
	`FROM p JOIN fx_divisions d ON d.id = p.id JOIN fx_competitions c ON c.id = d.competition_id), '[]'::jsonb))`

type divisionData struct {
	Title         string `json:"title"`
	CompetitionID int64  `json:"competition_id"`
	Rules         struct {
		Win         int      `json:"win"`
		Draw        int      `json:"draw"`
		Loss        int      `json:"loss"`
		Forfeit     int      `json:"forfeit"`
		Bonus       bool     `json:"bonus"`
		TieBreakers []string `json:"tie_breakers"`
	} `json:"rules"`
	Sides   []standSide `json:"sides"`
	Results []struct {
		Home      int64  `json:"home"`
		Away      int64  `json:"away"`
		HomeScore *int   `json:"home_score"`
		AwayScore *int   `json:"away_score"`
		Outcome   string `json:"outcome"`
		Forfeit   string `json:"forfeit"`
		HomeBonus int    `json:"home_bonus"`
		AwayBonus int    `json:"away_bonus"`
	} `json:"results"`
	Deductions []struct {
		SideID    int64     `json:"side_id"`
		Points    int       `json:"points"`
		Reason    string    `json:"reason"`
		CreatedAt time.Time `json:"created_at"`
	} `json:"deductions"`
	Manual []struct {
		Position     int    `json:"position"`
		Team         string `json:"team"`
		Played       int    `json:"played"`
		Won          int    `json:"won"`
		Drawn        int    `json:"drawn"`
		Lost         int    `json:"lost"`
		GoalsFor     int    `json:"goals_for"`
		GoalsAgainst int    `json:"goals_against"`
		Points       int    `json:"points"`
	} `json:"manual"`
	UpdatedOn *string `json:"updated_on"`
}

// loadDivisionData returns the table of one division: the typed-in rows when
// there are any, else the table computed from the played matches. errNoRows
// means the division does not exist.
func loadDivisionData(divisionID int64, loc *time.Location) (divisionTable, error) {
	var d divisionData
	if err := dbJSON(sqlDivisionData, &d, divisionID); err != nil {
		return divisionTable{}, err
	}
	return buildDivisionTable(divisionID, d, loc), nil
}

// buildDivisionTable turns what the database sent into the table to print.
func buildDivisionTable(divisionID int64, d divisionData, loc *time.Location) divisionTable {
	t := divisionTable{DivisionID: divisionID, CompetitionID: d.CompetitionID, Sides: d.Sides, Title: d.Title, Rules: pointsRules{
		Win: d.Rules.Win, Draw: d.Rules.Draw, Loss: d.Rules.Loss, Forfeit: d.Rules.Forfeit,
		Bonus: d.Rules.Bonus, TieBreakers: d.Rules.TieBreakers}}
	if len(d.Manual) > 0 {
		t.Manual = true
		if d.UpdatedOn != nil {
			t.Updated = *d.UpdatedOn
		}
		for _, m := range d.Manual {
			t.Rows = append(t.Rows, standRow{Pos: m.Position, Team: m.Team, P: m.Played, W: m.Won, D: m.Drawn, L: m.Lost,
				F: m.GoalsFor, A: m.GoalsAgainst, GD: m.GoalsFor - m.GoalsAgainst, Pts: m.Points})
		}
		return t
	}
	res := make([]standResult, 0, len(d.Results))
	for _, r := range d.Results {
		res = append(res, standResult{Home: r.Home, Away: r.Away, HomeScore: r.HomeScore, AwayScore: r.AwayScore,
			Outcome: r.Outcome, ForfeitSide: r.Forfeit, HomeBonus: r.HomeBonus, AwayBonus: r.AwayBonus})
	}
	ded := make([]standDeduction, 0, len(d.Deductions))
	for _, x := range d.Deductions {
		ded = append(ded, standDeduction{SideID: x.SideID, Points: x.Points, Reason: x.Reason,
			Month: x.CreatedAt.In(loc).Format("Jan")})
	}
	t.Rows = computeTable(t.Rules, d.Sides, res, ded)
	t.Deductions = deductionLines(d.Sides, ded)
	return t
}

// gdLabel prints a goal difference: +14, 0, -3.
func gdLabel(n int) string {
	if n > 0 {
		return "+" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// rowViews are table rows as the admin page and the section read them.
func rowViews(rows []standRow) []map[string]any {
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, map[string]any{"pos": r.Pos, "team": r.Team, "p": r.P, "w": r.W, "d": r.D, "l": r.L,
			"f": r.F, "a": r.A, "gd": gdLabel(r.GD), "pts": r.Pts})
	}
	return out
}

type divisionRef struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// sqlListDivisions lists the divisions of a season, of one competition when $2 is set.
const sqlListDivisions = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', d.id, 'title', c.name || ' ' || d.name) ` +
	`ORDER BY c.id, d.sort, d.id), '[]'::jsonb) ` +
	`FROM fx_divisions d JOIN fx_competitions c ON c.id = d.competition_id ` +
	`WHERE ` + divisionsInSeason

// listDivisions returns the divisions to print, in competition and sort order.
func listDivisions(seasonID, competitionID int64) ([]divisionRef, error) {
	var out []divisionRef
	if err := dbJSON(sqlListDivisions, &out, positiveOrNil(seasonID), positiveOrNil(competitionID)); err != nil {
		return nil, err
	}
	return out, nil
}

// tablesData is one snapshot of the tables page.
type tablesData struct {
	Gen       int64 `json:"gen"`
	Total     int   `json:"total"`
	Divisions []struct {
		ID int64 `json:"id"`
		divisionData
	} `json:"divisions"`
}

// loadTablesData reads the divisions of page (1-based) in one statement.
func loadTablesData(seasonID, competitionID int64, page int) (tablesData, error) {
	var out tablesData
	err := dbJSON(sqlTablesData, &out, positiveOrNil(seasonID), positiveOrNil(competitionID),
		(page-1)*maxSectionDivisions, maxSectionDivisions)
	return out, err
}
